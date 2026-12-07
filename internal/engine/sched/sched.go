// Package sched owns the slot pools node-runs must hold to run (engine.md
// §5). A request names every pool it needs and is granted all of them at
// once or none: there are no partial holds, so no lock ordering and no
// deadlock between pools.
package sched

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Pool is one slot pool a request needs. A fixed pool (one given to New) is
// named without a size. Any other pool is created by the first request that
// names it, with that request's Size, and dropped again when it is idle: a
// per-node pool lives only as long as the node has node-runs.
type Pool struct {
	Name string
	Size int
}

// Request asks for one slot in each of its pools. Among waiting requests a
// lower Order (the node's topological index) is served first, then the
// earlier arrival.
type Request struct {
	Order int
	Pools []Pool
}

// Scheduler grants slots. The zero value is not usable; call New.
//
// Waiters are kept in one queue per pool list (a group), each sorted by
// (Order, arrival). Waiters that name the same pools fit at the same time,
// so only a group's head needs checking: a grant looks at one waiter per
// group, not at every waiter.
type Scheduler struct {
	mu     sync.Mutex
	pools  map[string]*pool
	groups map[string]*group
	nwait  int
	seq    uint64
	held   int
}

type pool struct {
	size, used int
	fixed      bool
}

type waiter struct {
	req   Request
	seq   uint64
	sig   string
	ready chan struct{} // closed when the request is granted
}

// group is the waiters that name the same pools, in service order. It is
// never empty: it is dropped with its last waiter.
type group struct {
	q []*waiter
}

// before reports whether a is served before b.
func before(a, b *waiter) bool {
	if a.req.Order != b.req.Order {
		return a.req.Order < b.req.Order
	}
	return a.seq < b.seq
}

func signature(r Request) string {
	names := make([]string, len(r.Pools))
	for i, p := range r.Pools {
		names[i] = p.Name
	}
	return strings.Join(names, "\x00")
}

// New returns a Scheduler with the given fixed pools (name → size).
func New(fixed map[string]int) *Scheduler {
	s := &Scheduler{pools: make(map[string]*pool, len(fixed)), groups: map[string]*group{}}
	for name, size := range fixed {
		s.pools[name] = &pool{size: max(size, 1), fixed: true}
	}
	return s
}

// Acquire blocks until r can take one slot in every pool it names, or ctx
// ends. On success the caller must call release exactly when the work is
// over; calling it again does nothing. On a ctx error nothing is held.
func (s *Scheduler) Acquire(ctx context.Context, r Request) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	for _, p := range r.Pools {
		if _, ok := s.pools[p.Name]; !ok {
			s.pools[p.Name] = &pool{size: max(p.Size, 1)}
		}
	}
	w := &waiter{req: r, seq: s.seq, sig: signature(r), ready: make(chan struct{})}
	s.seq++
	s.enqueueLocked(w)
	s.grantLocked()
	s.mu.Unlock()

	select {
	case <-w.ready:
		return s.releaser(r), nil
	case <-ctx.Done():
		s.mu.Lock()
		granted := s.removeLocked(w)
		s.mu.Unlock()
		if granted { // the grant and the cancel raced: give the slots back
			s.releaser(r)()
		} else {
			s.mu.Lock()
			s.dropIdleLocked(r)
			s.mu.Unlock()
		}
		return nil, ctx.Err()
	}
}

// enqueueLocked puts w in its group, after every waiter that is served
// before it.
func (s *Scheduler) enqueueLocked(w *waiter) {
	g := s.groups[w.sig]
	if g == nil {
		g = &group{}
		s.groups[w.sig] = g
	}
	i := sort.Search(len(g.q), func(i int) bool { return before(w, g.q[i]) })
	g.q = append(g.q, nil)
	copy(g.q[i+1:], g.q[i:])
	g.q[i] = w
	s.nwait++
}

// removeLocked takes w off its queue. It reports true when w is not queued
// any more because it was granted.
func (s *Scheduler) removeLocked(w *waiter) (granted bool) {
	g := s.groups[w.sig]
	if g == nil {
		return true
	}
	i := sort.Search(len(g.q), func(i int) bool { return !before(g.q[i], w) })
	if i == len(g.q) || g.q[i] != w {
		return true
	}
	g.q = append(g.q[:i], g.q[i+1:]...)
	s.nwait--
	if len(g.q) == 0 {
		delete(s.groups, w.sig)
	}
	return false
}

// grantLocked serves, again and again, the first waiter in (Order, arrival)
// order that fits, until none does. A waiter that does not fit is passed
// over, so a wide request never blocks narrower ones behind it.
func (s *Scheduler) grantLocked() {
	for {
		var best *waiter
		for _, g := range s.groups {
			if h := g.q[0]; (best == nil || before(h, best)) && s.fitsLocked(h.req) {
				best = h
			}
		}
		if best == nil {
			return
		}
		g := s.groups[best.sig]
		g.q[0] = nil
		g.q = g.q[1:]
		s.nwait--
		if len(g.q) == 0 {
			delete(s.groups, best.sig)
		}
		for _, p := range best.req.Pools {
			s.pools[p.Name].used++
		}
		s.held++
		close(best.ready)
	}
}

func (s *Scheduler) fitsLocked(r Request) bool {
	// A request naming a pool twice needs two of its slots.
	for i, p := range r.Pools {
		need, first := 1, true
		for j, q := range r.Pools {
			if q.Name != p.Name || j == i {
				continue
			}
			if j < i {
				first = false
				break
			}
			need++
		}
		if !first {
			continue
		}
		if pl := s.pools[p.Name]; pl.used+need > pl.size {
			return false
		}
	}
	return true
}

// dropIdleLocked deletes the non-fixed pools of r that nobody holds or
// waits for.
func (s *Scheduler) dropIdleLocked(r Request) {
	for _, p := range r.Pools {
		pl, ok := s.pools[p.Name]
		if !ok || pl.fixed || pl.used != 0 {
			continue
		}
		wanted := false
		for _, g := range s.groups {
			// Every waiter of a group names the same pools.
			for _, wp := range g.q[0].req.Pools {
				if wp.Name == p.Name {
					wanted = true
				}
			}
		}
		if !wanted {
			delete(s.pools, p.Name)
		}
	}
}

// Pools returns how many pools exist, fixed and live.
func (s *Scheduler) Pools() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pools)
}

func (s *Scheduler) releaser(r Request) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			for _, p := range r.Pools {
				s.pools[p.Name].used--
			}
			s.held--
			s.grantLocked()
			s.dropIdleLocked(r)
			s.mu.Unlock()
		})
	}
}

// InUse returns how many slots of the named pool are taken.
func (s *Scheduler) InUse(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pools[name]; ok {
		return p.used
	}
	return 0
}

// Waiting returns how many requests are queued.
func (s *Scheduler) Waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nwait
}

// AssertDrained returns an error naming what is still held or waiting. Every
// engine test calls it when the run is over (invariant 7).
func (s *Scheduler) AssertDrained() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var busy []string
	for name, p := range s.pools {
		if p.used != 0 {
			busy = append(busy, fmt.Sprintf("%s %d/%d", name, p.used, p.size))
		}
	}
	if s.held == 0 && s.nwait == 0 && len(busy) == 0 {
		return nil
	}
	sort.Strings(busy)
	return fmt.Errorf("sched: not drained: %d grants held, %d waiting, pools in use: %s",
		s.held, s.nwait, strings.Join(busy, ", "))
}

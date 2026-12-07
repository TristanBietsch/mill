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
type Scheduler struct {
	mu      sync.Mutex
	pools   map[string]*pool
	waiters []*waiter
	seq     uint64
	held    int
}

type pool struct {
	size, used int
	fixed      bool
}

type waiter struct {
	req   Request
	seq   uint64
	ready chan struct{} // closed when the request is granted
}

// New returns a Scheduler with the given fixed pools (name → size).
func New(fixed map[string]int) *Scheduler {
	s := &Scheduler{pools: make(map[string]*pool, len(fixed))}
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
	w := &waiter{req: r, seq: s.seq, ready: make(chan struct{})}
	s.seq++
	s.waiters = append(s.waiters, w)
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

// removeLocked takes w off the wait list. It reports true when w is not on
// the list any more because it was granted.
func (s *Scheduler) removeLocked(w *waiter) (granted bool) {
	for i, x := range s.waiters {
		if x == w {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			return false
		}
	}
	return true
}

// grantLocked serves every waiter that fits, in (Order, arrival) order. A
// waiter that does not fit is passed over, so a wide request never blocks
// narrower ones behind it.
func (s *Scheduler) grantLocked() {
	sort.SliceStable(s.waiters, func(i, j int) bool {
		a, b := s.waiters[i], s.waiters[j]
		if a.req.Order != b.req.Order {
			return a.req.Order < b.req.Order
		}
		return a.seq < b.seq
	})
	rest := s.waiters[:0]
	for _, w := range s.waiters {
		if !s.fitsLocked(w.req) {
			rest = append(rest, w)
			continue
		}
		for _, p := range w.req.Pools {
			s.pools[p.Name].used++
		}
		s.held++
		close(w.ready)
	}
	for i := len(rest); i < len(s.waiters); i++ {
		s.waiters[i] = nil
	}
	s.waiters = rest
}

func (s *Scheduler) fitsLocked(r Request) bool {
	// A request naming a pool twice needs two of its slots.
	need := make(map[string]int, len(r.Pools))
	for _, p := range r.Pools {
		need[p.Name]++
	}
	for name, n := range need {
		if p := s.pools[name]; p.used+n > p.size {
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
		for _, w := range s.waiters {
			for _, wp := range w.req.Pools {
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
	return len(s.waiters)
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
	if s.held == 0 && len(s.waiters) == 0 && len(busy) == 0 {
		return nil
	}
	sort.Strings(busy)
	return fmt.Errorf("sched: not drained: %d grants held, %d waiting, pools in use: %s",
		s.held, len(s.waiters), strings.Join(busy, ", "))
}

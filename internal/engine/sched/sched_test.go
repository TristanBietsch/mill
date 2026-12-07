package sched_test

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TristanBietsch/mill/internal/engine/sched"
)

var (
	nodes  = sched.Pool{Name: "nodes"}
	agents = sched.Pool{Name: "agents"}
)

func newSched() *sched.Scheduler { return sched.New(map[string]int{"nodes": 2, "agents": 1}) }

func acquire(t *testing.T, s *sched.Scheduler, r sched.Request) func() {
	t.Helper()
	rel, err := s.Acquire(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// tryAcquire starts an Acquire and returns a channel that gets its release
// function once it is granted.
func tryAcquire(ctx context.Context, s *sched.Scheduler, r sched.Request) <-chan func() {
	ch := make(chan func(), 1)
	go func() {
		rel, err := s.Acquire(ctx, r)
		if err != nil {
			close(ch)
			return
		}
		ch <- rel
	}()
	return ch
}

func drained(t *testing.T, s *sched.Scheduler) {
	t.Helper()
	if err := s.AssertDrained(); err != nil {
		t.Error(err)
	}
}

func TestAcquire_AllOrNothing(t *testing.T) {
	s := newSched()
	relAgent := acquire(t, s, sched.Request{Pools: []sched.Pool{nodes, agents}})
	// A second agent request must not sit on a nodes slot while it waits.
	waiting := tryAcquire(context.Background(), s, sched.Request{Pools: []sched.Pool{nodes, agents}})
	waitWaiting(t, s, 1)
	relPlain := acquire(t, s, sched.Request{Pools: []sched.Pool{nodes}})
	if got := s.InUse("nodes"); got != 2 {
		t.Fatalf("nodes in use = %d, want 2 (the waiter holds nothing)", got)
	}
	if s.InUse("agents") != 1 {
		t.Fatalf("agents in use = %d", s.InUse("agents"))
	}
	relAgent()
	rel := <-waiting
	if s.InUse("agents") != 1 || s.InUse("nodes") != 2 {
		t.Errorf("after hand-over: agents %d nodes %d", s.InUse("agents"), s.InUse("nodes"))
	}
	rel()
	relPlain()
	drained(t, s)
}

func TestAcquire_OrderedWaiters(t *testing.T) {
	s := newSched()
	one := sched.Pool{Name: "one", Size: 1}
	hold := acquire(t, s, sched.Request{Pools: []sched.Pool{one}})

	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	// Arrive as 5, 3, 4: they must be served 3, 4, 5.
	for i, n := range []int{5, 3, 4} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := s.Acquire(context.Background(), sched.Request{Order: n, Pools: []sched.Pool{one}})
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			rel()
		}()
		waitWaiting(t, s, i+1)
	}
	hold()
	wg.Wait()
	if len(order) != 3 || order[0] != 3 || order[1] != 4 || order[2] != 5 {
		t.Errorf("served in order %v, want [3 4 5]", order)
	}
	drained(t, s)
}

// waitWaiting blocks until n requests are queued.
func waitWaiting(t *testing.T, s *sched.Scheduler, n int) {
	t.Helper()
	for i := 0; i < 10_000_000; i++ {
		if s.Waiting() >= n {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("only %d of %d requests queued", s.Waiting(), n)
}

func TestAcquire_NarrowPassesWide(t *testing.T) {
	s := newSched()
	relAgent := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
	wide := tryAcquire(context.Background(), s, sched.Request{Order: 0, Pools: []sched.Pool{nodes, agents}})
	waitWaiting(t, s, 1)
	// The wide request is first in line and cannot run; a later narrow one can.
	relNarrow := acquire(t, s, sched.Request{Order: 9, Pools: []sched.Pool{nodes}})
	relNarrow()
	relAgent()
	(<-wide)()
	drained(t, s)
}

func TestAcquire_CancelWhileWaiting(t *testing.T) {
	s := newSched()
	hold := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := s.Acquire(ctx, sched.Request{Pools: []sched.Pool{agents}})
		errc <- err
	}()
	waitWaiting(t, s, 1)
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	hold()
	drained(t, s)

	// An already-cancelled context never queues.
	if _, err := s.Acquire(ctx, sched.Request{Pools: []sched.Pool{agents}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	drained(t, s)
}

func TestRelease_Idempotent(t *testing.T) {
	s := newSched()
	rel := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
	rel()
	rel()
	if s.InUse("agents") != 0 {
		t.Fatalf("agents in use = %d after a double release", s.InUse("agents"))
	}
	drained(t, s)
}

func TestAssertDrained(t *testing.T) {
	s := newSched()
	drained(t, s)
	rel := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
	if err := s.AssertDrained(); err == nil {
		t.Fatal("no error with a grant held")
	}
	rel()
	drained(t, s)
}

func TestNoPools(t *testing.T) {
	s := newSched()
	acquire(t, s, sched.Request{})()
	drained(t, s)
}

// Many goroutines over three pools: no pool is ever over its size.
func TestRace_PoolsNeverOverSize(t *testing.T) {
	s := sched.New(map[string]int{"a": 3, "b": 2})
	sizes := map[string]int{"a": 3, "b": 2, "c": 1}
	a, b, c := sched.Pool{Name: "a"}, sched.Pool{Name: "b"}, sched.Pool{Name: "c", Size: 1}
	sets := [][]sched.Pool{{a}, {a, b}, {a, b, c}, {b, c}, {c}}
	var live [3]atomic.Int32
	var over atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pools := sets[i%len(sets)]
			rel, err := s.Acquire(context.Background(), sched.Request{Order: i % 7, Pools: pools})
			if err != nil {
				t.Error(err)
				return
			}
			for _, p := range pools {
				idx := int(p.Name[0] - 'a')
				if int(live[idx].Add(1)) > sizes[p.Name] {
					over.Add(1)
				}
			}
			for _, p := range pools {
				live[int(p.Name[0]-'a')].Add(-1)
			}
			rel()
		}()
	}
	wg.Wait()
	if over.Load() != 0 {
		t.Errorf("a pool went over its size %d times", over.Load())
	}
	drained(t, s)
}

// A pool made by a request goes away when it is idle; fixed pools stay.
func TestDynamicPoolsAreDropped(t *testing.T) {
	s := newSched()
	node := sched.Pool{Name: "node:run1/label", Size: 1}
	rel := acquire(t, s, sched.Request{Pools: []sched.Pool{nodes, node}})
	waiting := tryAcquire(context.Background(), s, sched.Request{Pools: []sched.Pool{nodes, node}})
	waitWaiting(t, s, 1)
	if s.Pools() != 3 || s.InUse(node.Name) != 1 {
		t.Fatalf("pools %d, node pool in use %d", s.Pools(), s.InUse(node.Name))
	}
	rel()
	(<-waiting)()
	if s.Pools() != 2 {
		t.Errorf("pools = %d after the node finished, want the 2 fixed ones", s.Pools())
	}
	// A waiter that gives up does not leave its pool behind either.
	hold := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
	ctx, cancel := context.WithCancel(context.Background())
	gone := tryAcquire(ctx, s, sched.Request{Pools: []sched.Pool{agents, {Name: "node:run1/other", Size: 2}}})
	waitWaiting(t, s, 1)
	cancel()
	<-gone
	hold()
	if s.Pools() != 2 {
		t.Errorf("pools = %d after a cancelled waiter", s.Pools())
	}
	drained(t, s)
}

// A cancel that arrives as the grant does must not leak the slots.
func TestAcquire_CancelRacesGrant(t *testing.T) {
	s := newSched()
	for i := 0; i < 500; i++ {
		hold := acquire(t, s, sched.Request{Pools: []sched.Pool{agents}})
		ctx, cancel := context.WithCancel(context.Background())
		got := tryAcquire(ctx, s, sched.Request{Pools: []sched.Pool{agents}})
		waitWaiting(t, s, 1)
		go hold()
		cancel()
		if rel, ok := <-got; ok {
			rel()
		}
		// Whoever won, the pool must come back to empty.
		for n := 0; s.InUse("agents") != 0; n++ {
			if n > 10_000_000 {
				t.Fatalf("round %d: agents slot leaked", i)
			}
			runtime.Gosched()
		}
	}
	drained(t, s)
}

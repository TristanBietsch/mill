package sched_test

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/TristanBietsch/mill/internal/engine/sched"
)

// Many waiters on one pool are served in (Order, arrival) order, and a
// waiter on another pool is not blocked by them.
func TestAcquire_ManyWaitersServedInOrder(t *testing.T) {
	const n = 300
	s := sched.New(map[string]int{"one": 1, "two": 1})
	one, two := sched.Pool{Name: "one"}, sched.Pool{Name: "two"}
	holdOne := acquire(t, s, sched.Request{Pools: []sched.Pool{one}})

	type grant struct{ order, arrival int }
	var mu sync.Mutex
	var got []grant
	var wg sync.WaitGroup
	for i := range n {
		o := i * 7 % 20 // scrambled, with many ties: arrival breaks them
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := s.Acquire(context.Background(), sched.Request{Order: o, Pools: []sched.Pool{one}})
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			got = append(got, grant{o, i})
			mu.Unlock()
			rel()
		}()
		waitWaiting(t, s, i+1) // arrival i is queued before i+1 starts
	}
	// A waiter on another pool, queued behind all of them, goes at once.
	relTwo := acquire(t, s, sched.Request{Order: 99, Pools: []sched.Pool{two}})
	relTwo()
	holdOne()
	wg.Wait()

	if len(got) != n {
		t.Fatalf("served %d of %d", len(got), n)
	}
	for i := 1; i < n; i++ {
		a, b := got[i-1], got[i]
		if a.order > b.order || a.order == b.order && a.arrival > b.arrival {
			t.Fatalf("grant %d (%+v) came after %+v", i, b, a)
		}
	}
	drained(t, s)
}

// A request that names a pool twice needs two slots; one that names other
// pools in another order still waits for all of them.
func TestAcquire_PoolNamedTwice(t *testing.T) {
	s := sched.New(map[string]int{"a": 2, "b": 1})
	a, b := sched.Pool{Name: "a"}, sched.Pool{Name: "b"}
	relB := acquire(t, s, sched.Request{Pools: []sched.Pool{b}})
	waiting := tryAcquire(context.Background(), s, sched.Request{Pools: []sched.Pool{a, b, a}})
	waitWaiting(t, s, 1)
	if s.InUse("a") != 0 {
		t.Fatalf("a waiter holds %d slots of a", s.InUse("a"))
	}
	relB()
	rel := <-waiting
	if s.InUse("a") != 2 || s.InUse("b") != 1 {
		t.Errorf("in use: a %d, b %d, want 2 and 1", s.InUse("a"), s.InUse("b"))
	}
	rel()
	drained(t, s)
}

// BenchmarkAcquire_Waiters queues N requests behind a held slot, then
// serves them all. Each arrival and each grant used to sort and scan every
// waiter: O(N^2).
func BenchmarkAcquire_Waiters(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			for b.Loop() {
				s := sched.New(map[string]int{"nodes": 1}) // held below, so every waiter queues
				pool := []sched.Pool{{Name: "nodes"}, {Name: "node:work", Size: 8}}
				hold, err := s.Acquire(context.Background(), sched.Request{Pools: []sched.Pool{{Name: "nodes"}}})
				if err != nil {
					b.Fatal(err)
				}
				var wg sync.WaitGroup
				for i := range n {
					wg.Add(1)
					go func() {
						defer wg.Done()
						rel, err := s.Acquire(context.Background(), sched.Request{Order: i % 3, Pools: pool})
						if err == nil {
							rel()
						}
					}()
				}
				for s.Waiting() < n {
					runtime.Gosched()
				}
				hold()
				wg.Wait()
			}
		})
	}
}

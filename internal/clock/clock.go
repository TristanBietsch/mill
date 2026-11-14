// Package clock is the only place mill reads the time; everything else takes a Clock.
package clock

import (
	"sync"
	"time"
)

// Clock is the injected time source.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
	// AfterFunc runs fn in its own goroutine once d has passed. stop cancels
	// it and reports whether it stopped the call before fn started, as
	// time.Timer.Stop does; calling stop again is safe.
	AfterFunc(d time.Duration, fn func()) (stop func() bool)
}

// Real is the wall clock.
type Real struct{}

// Now returns the current wall time.
func (Real) Now() time.Time { return time.Now() }

// After waits for d then delivers the current time.
func (Real) After(d time.Duration) <-chan time.Time { return time.After(d) }

// AfterFunc is time.AfterFunc.
func (Real) AfterFunc(d time.Duration, fn func()) func() bool {
	return time.AfterFunc(d, fn).Stop
}

// Fake is a manually advanced clock for tests. Safe for concurrent use.
type Fake struct {
	mu      sync.Mutex
	changed *sync.Cond // broadcast when a timer is added
	now     time.Time
	nextID  int
	waiters []waiter
}

type waiter struct {
	id       int
	deadline time.Time
	ch       chan time.Time // buffered (1): delivery never blocks; nil for an AfterFunc
	fn       func()
}

// NewFake returns a Fake whose Now is t.
func NewFake(t time.Time) *Fake {
	f := &Fake{now: t}
	f.changed = sync.NewCond(&f.mu)
	return f
}

// Now returns the fake's current time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// After returns a channel that receives the fake's time once it has advanced
// d past the current time. A non-positive d fires immediately.
func (f *Fake) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.now
		return ch
	}
	f.add(waiter{deadline: f.now.Add(d), ch: ch})
	return ch
}

// AfterFunc runs fn in a new goroutine once the fake has advanced d past the
// current time; a non-positive d runs it at once. fn never runs under the
// fake's lock.
func (f *Fake) AfterFunc(d time.Duration, fn func()) func() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d <= 0 {
		go fn()
		return func() bool { return false }
	}
	id := f.add(waiter{deadline: f.now.Add(d), fn: fn})
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for i, w := range f.waiters {
			if w.id == id {
				f.waiters = append(f.waiters[:i:i], f.waiters[i+1:]...)
				return true
			}
		}
		return false
	}
}

// add registers w and wakes BlockUntil callers. The caller holds f.mu.
func (f *Fake) add(w waiter) int {
	f.nextID++
	w.id = f.nextID
	f.waiters = append(f.waiters, w)
	f.changed.Broadcast()
	return w.id
}

// Pending returns the number of After waiters and AfterFunc calls that have
// not fired or been stopped.
func (f *Fake) Pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waiters)
}

// BlockUntil returns once at least n timers are pending. Tests use it to wait
// until the code under test is really waiting on the clock before Advance.
func (f *Fake) BlockUntil(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.waiters) < n {
		f.changed.Wait()
	}
}

// Advance moves the fake forward by d and fires every pending timer whose
// deadline has been reached.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	var due []func()
	pending := make([]waiter, 0, len(f.waiters))
	for _, w := range f.waiters {
		if w.deadline.After(f.now) {
			pending = append(pending, w)
			continue
		}
		if w.fn != nil {
			due = append(due, w.fn)
			continue
		}
		w.ch <- f.now // buffered and single-use: never blocks
	}
	f.waiters = pending
	f.mu.Unlock()
	for _, fn := range due {
		go fn()
	}
}

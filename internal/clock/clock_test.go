package clock_test

import (
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
)

var _ clock.Clock = clock.Real{}
var _ clock.Clock = (*clock.Fake)(nil)

func TestFakeClock(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f := clock.NewFake(t0)
	if !f.Now().Equal(t0) {
		t.Fatalf("Now = %v, want %v", f.Now(), t0)
	}
	f.Advance(2 * time.Second)
	if want := t0.Add(2 * time.Second); !f.Now().Equal(want) {
		t.Fatalf("Now = %v, want %v", f.Now(), want)
	}
}

func TestFakeAfter(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f := clock.NewFake(t0)
	ch := f.After(2 * time.Second)

	f.Advance(time.Second)
	select {
	case <-ch:
		t.Fatal("fired after 1s, want not yet")
	default:
	}

	f.Advance(time.Second)
	select {
	case got := <-ch:
		if want := t0.Add(2 * time.Second); !got.Equal(want) {
			t.Fatalf("delivered %v, want %v", got, want)
		}
	default:
		t.Fatal("did not fire after 2s")
	}
}

func TestFakeAfterNonPositive(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	select {
	case <-f.After(0):
	default:
		t.Fatal("After(0) should fire immediately")
	}
}

func TestFakeAfterConcurrent(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	ch := f.After(5 * time.Second)
	done := make(chan struct{})
	go func() {
		<-ch
		close(done)
	}()
	f.Advance(5 * time.Second)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("waiter not released")
	}
}

func TestRealClock(t *testing.T) {
	var c clock.Clock = clock.Real{}
	if c.Now().IsZero() {
		t.Fatal("zero Now")
	}
	select {
	case <-c.After(time.Millisecond):
	case <-time.After(5 * time.Second):
		t.Fatal("real After did not fire")
	}
}

func TestFakeAfterFunc(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	fired := make(chan struct{}, 4)
	f.AfterFunc(2*time.Second, func() { fired <- struct{}{} })
	if f.Pending() != 1 {
		t.Fatalf("Pending = %d, want 1", f.Pending())
	}
	f.Advance(time.Second)
	select {
	case <-fired:
		t.Fatal("fired early")
	default:
	}
	f.Advance(time.Second)
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("did not fire at the deadline")
	}
	if f.Pending() != 0 {
		t.Fatalf("Pending = %d, want 0", f.Pending())
	}
}

func TestFakeAfterFuncImmediate(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	fired := make(chan struct{}, 1)
	f.AfterFunc(0, func() { fired <- struct{}{} })
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("non-positive d did not fire at once")
	}
}

func TestFakeAfterFuncStop(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	fired := make(chan struct{}, 1)
	stop := f.AfterFunc(time.Second, func() { fired <- struct{}{} })
	if !stop() {
		t.Fatal("first stop = false, want true")
	}
	if stop() {
		t.Fatal("second stop = true, want false")
	}
	if f.Pending() != 0 {
		t.Fatalf("Pending = %d, want 0", f.Pending())
	}
	f.Advance(time.Hour)
	select {
	case <-fired:
		t.Fatal("stopped func fired")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestFakeAfterFuncStopAfterFire(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	done := make(chan struct{})
	stop := f.AfterFunc(time.Second, func() { close(done) })
	f.Advance(time.Second)
	<-done
	if stop() {
		t.Fatal("stop after fire = true, want false")
	}
}

func TestFakeAfterFuncRunsOutsideLock(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	done := make(chan struct{})
	f.AfterFunc(time.Second, func() {
		f.Now()
		f.Pending()
		f.AfterFunc(time.Second, func() {})
		close(done)
	})
	f.Advance(time.Second)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("callback deadlocked on the fake")
	}
}

func TestFakeBlockUntil(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	f.BlockUntil(0)
	returned := make(chan struct{})
	go func() {
		f.BlockUntil(2)
		close(returned)
	}()
	f.After(time.Second)
	select {
	case <-returned:
		t.Fatal("returned with one timer pending")
	case <-time.After(20 * time.Millisecond):
	}
	f.AfterFunc(time.Second, func() {})
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("BlockUntil(2) did not return with two pending")
	}
	if f.Pending() != 2 {
		t.Fatalf("Pending = %d, want 2", f.Pending())
	}
}

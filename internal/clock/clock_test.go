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

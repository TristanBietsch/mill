//go:build unix

package cli

import (
	"syscall"
	"testing"
	"time"
)

// onResize calls back on SIGWINCH and stops cleanly.
func TestOnResize(t *testing.T) {
	got := make(chan struct{}, 1)
	stop := onResize(func() {
		select {
		case got <- struct{}{}:
		default:
		}
	})
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(5 * time.Second): //nolint:forbidigo // test timeout
		t.Fatal("no callback after SIGWINCH")
	}
	stop()
}

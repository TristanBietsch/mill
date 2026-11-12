//go:build unix

package proc_test

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/proc"
)

func TestStepEnv(t *testing.T) {
	t.Setenv("SECRET_X", "1")
	t.Setenv("HOME", "/h")
	env := proc.StepEnv("rid", "n1", map[string]string{"A": "b", "MILL_NODE_ID": "evil"})
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, want := range []string{"\nHOME=/h\n", "\nA=b\n", "\nMILL_RUN_ID=rid\n", "\nMILL_NODE_ID=n1\n"} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q: %v", want, env)
		}
	}
	if strings.Contains(joined, "SECRET_X") || strings.Contains(joined, "evil") {
		t.Errorf("env leaked: %v", env)
	}
}

func TestStartNormalExit(t *testing.T) {
	if err := proc.Start(context.Background(), proc.Command("/bin/sh", "-c", "exit 0"), clock.Real{}); err != nil {
		t.Fatal(err)
	}
	if err := proc.Start(context.Background(), proc.Command("/bin/sh", "-c", "exit 4"), clock.Real{}); err == nil {
		t.Fatal("want error for exit 4")
	}
}

func TestStartTermOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := proc.Command("/bin/sh", "-c", "sleep 306 & sleep 306")
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	start := time.Now()
	err := proc.Start(ctx, cmd, clock.Real{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("took %v, want prompt exit on SIGTERM", d)
	}
}

// A group that ignores SIGTERM is only killed once the grace elapses on clk.
func TestStartKillAfterGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := proc.Command("/bin/sh", "-c", "trap '' TERM; while :; do sleep 0.1; done")
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	fake := clock.NewFake(time.Unix(0, 0))
	done := make(chan error, 1)
	go func() { done <- proc.Start(ctx, cmd, fake) }()

	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
		t.Fatal("exited before the grace elapsed")
	case <-time.After(500 * time.Millisecond):
	}
	deadline := time.After(10 * time.Second)
	for {
		fake.Advance(5 * time.Second)
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			return
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatal("SIGKILL never sent")
		}
	}
}

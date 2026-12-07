//go:build unix

package proc_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// A descendant that escapes the process group (setsid) and keeps the stdout
// pipe open must not keep Start blocked after cancel (WaitDelay).
func TestStartEscapedChildHoldingPipe(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not installed")
	}
	t.Cleanup(func() { _ = proc.Command("pkill", "-f", "sleep 309").Run() })
	ready := filepath.Join(t.TempDir(), "ready")
	script := `use POSIX; if (fork() == 0) { setsid(); open(F, ">", $ARGV[0]); close(F); exec("sleep", "309"); }`
	cmd := proc.Command("/bin/sh", "-c", "perl -e '"+script+"' '"+ready+"'; sleep 309")
	var out bytes.Buffer
	cmd.Stdout = &out // a non-file writer makes exec create a pipe
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	done := make(chan error, 1)
	go func() { done <- proc.Start(ctx, cmd, clock.Real{}) }()

	for i := 0; ; i++ {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if i > 500 {
			t.Fatal("escaped grandchild never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if d := time.Since(start); d > 4*time.Second {
			t.Fatalf("took %v, want return within WaitDelay of the kill", d)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("Start still blocked on the escaped child's pipe")
	}
}

// A background child the step leaves behind is killed when the step exits,
// and its open stdout does not turn a clean exit into an error.
func TestStartSweepsGroupOnNormalExit(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Cleanup(func() { _ = proc.Command("pkill", "-KILL", "-f", "sleep 321").Run() })
	cmd := proc.Command("/bin/sh", "-c", `(sleep 321 & echo $! > "$0"); echo '{"ok":1}'`, pidFile)
	var out bytes.Buffer
	cmd.Stdout = &out // a non-file writer makes exec create a pipe the child keeps open
	if err := proc.Start(context.Background(), cmd, clock.Real{}); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if out.String() != "{\"ok\":1}\n" {
		t.Fatalf("stdout = %q", out.String())
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Sscan(string(b), &pid); err != nil {
		t.Fatal(err)
	}
	for i := 0; syscall.Kill(pid, 0) == nil; i++ { // reaped by init once killed
		if i > 200 {
			t.Fatalf("background child %d still alive after Start returned", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

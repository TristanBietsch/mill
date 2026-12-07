//go:build unix

package proc

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
)

// killGrace is how long a process group gets after SIGTERM before SIGKILL.
const killGrace = 5 * time.Second

// waitDelay bounds how long Wait lingers on the stdio pipes after the process
// exits, so a descendant that escaped the group and holds a pipe cannot block
// Start forever.
const waitDelay = 2 * time.Second

// Start runs cmd in its own process group and waits for it to exit, then
// kills whatever is left in the group (a background child). When ctx
// is done it sends SIGTERM to the whole group, waits killGrace on clk (or for
// the process to exit), then sends SIGKILL to the group. It returns after the
// process is reaped: the command's Wait error normally, ctx.Err() if ctx
// ended the run.
func Start(ctx context.Context, cmd *exec.Cmd, clk clock.Clock) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		return err
	}
	pgid := cmd.Process.Pid

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		// The step is over: kill what it left behind in its group.
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		// A leftover child that held stdout made Wait give up on the pipes
		// (WaitDelay); the step itself exited 0, so that is a success.
		if errors.Is(err, exec.ErrWaitDelay) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	select {
	case <-done:
	case <-clk.After(killGrace):
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-done
	}
	// The leader is gone; sweep any member that ignored SIGTERM.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	return ctx.Err()
}

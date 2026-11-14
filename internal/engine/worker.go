package engine

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/proc"
)

// errNodeTimeout is the cause the timeout timer gives a node-run's context,
// so a timeout can be told from a cancel of the run.
var errNodeTimeout = errors.New("node timed out")

// worker runs one node-run: wait out the retry delay if it is a retry, take
// slots, ask the actor to start, evaluate `with`, drive the part under the
// node's timeout, report. It always sends exactly one outcome, and
// sends it without watching any context: the actor reads its inbox until
// every worker has reported (the one exception to concurrency.md §2 rule 3;
// a report dropped on cancel would leave the actor waiting forever).
func (a *actor) worker(ctx context.Context, ns *nodeState, run *runState, delay time.Duration) {
	defer a.workers.Done()
	var out outcome
	defer func() { a.inbox <- report{ns: ns, run: run, out: out} }()
	// A panic in a part must not take the run down with it: it fails this
	// node-run. Slots and the session are released by the deferred calls in
	// work, which have run by the time this recover does.
	defer func() {
		if r := recover(); r != nil {
			out = outcome{err: errs.Internal(fmt.Errorf("node %q: part %s panicked: %v\n%s", ns.n.ID, ns.n.Uses, r, debug.Stack()))}
		}
	}()
	out = a.work1(ctx, ns, run, delay)
}

// backoff waits delay on the injected clock. It returns false when the run
// stops first. No slot is held and no timer is left behind either way.
func (a *actor) backoff(ctx context.Context, delay time.Duration) bool {
	fired := make(chan struct{})
	stop := a.clk.AfterFunc(delay, func() { close(fired) })
	defer stop()
	select {
	case <-fired:
		return true
	case <-ctx.Done():
		return false
	}
}

func (a *actor) work1(ctx context.Context, ns *nodeState, run *runState, delay time.Duration) outcome {
	if delay > 0 && !a.backoff(ctx, delay) {
		return outcome{notStarted: true}
	}
	release, err := a.sched.Acquire(ctx, ns.req)
	if err != nil {
		return outcome{notStarted: true}
	}
	defer release()

	ack := make(chan bool, 1)
	a.inbox <- report{ns: ns, run: run, granted: true, ack: ack}
	if !<-ack {
		return outcome{notStarted: true}
	}

	// The deadline covers the part's run only: not the wait for slots, not
	// the backoff. A timer on the injected clock cancels the node-run's
	// context with errNodeTimeout as the cause.
	n := ns.n
	nodeCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopTimer := a.clk.AfterFunc(n.Timeout, func() { cancel(errNodeTimeout) })
	defer stopTimer()

	t0 := a.clk.Now()
	with, err := evalWith(n, run.vars)
	if err != nil {
		return outcome{err: err}
	}
	logOut, logErr, err := a.rd.Logs(run.nr)
	if err != nil {
		return outcome{err: err}
	}
	defer func() { _ = logOut.Close(); _ = logErr.Close() }()

	got := &collector{}
	err = drive(nodeCtx, ns.part, partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: a.id, Node: n.ID, NodeRun: run.nr, Attempt: run.attempt},
		With:    with, IO: n.IO,
		Env:    proc.StepEnv(string(a.id), n.ID, nil),
		Stdout: logOut, Stderr: logErr,
		Host: partproto.HostServices{Expr: &nodeEval{n: n, vars: run.vars}, Out: a.opt.Out},
	}, run.in, got)

	got.mu.Lock()
	defer got.mu.Unlock()
	// A Done wins over a timer that fired a moment later, and so does a
	// failure of the part's own (anything but the "cancelled" it answers a
	// cancel with): only a part the timer actually stopped timed out. A
	// timeout beats a cancel of the run only when it came first (the cause
	// says so).
	own := got.done != nil || got.fail != nil && got.fail.Class != errs.ClassCancelled
	timedOut := !own && errors.Is(context.Cause(nodeCtx), errNodeTimeout)
	return outcome{
		// decided by the context, not by what the part said
		cancelled: ctx.Err() != nil && !timedOut,
		timedOut:  timedOut,
		items:     got.items, done: got.done, fail: got.fail, err: err, usage: got.usage,
		dur: a.clk.Now().Sub(t0),
	}
}

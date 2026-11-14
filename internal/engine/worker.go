package engine

import (
	"fmt"
	"runtime/debug"

	"github.com/TristanBietsch/mill/internal/engine/sched"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/proc"
)

// worker runs one node-run: take slots, ask the actor to start, evaluate
// `with`, drive the part, report. It always sends exactly one outcome, and
// sends it without watching any context: the actor reads its inbox until
// every worker has reported (the one exception to concurrency.md §2 rule 3;
// a report dropped on cancel would leave the actor waiting forever).
func (a *actor) worker(ns *nodeState, run *runState, part partproto.Part, req sched.Request, vars expr.Vars) {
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
	out = a.work1(ns, run, part, req, vars)
}

func (a *actor) work1(ns *nodeState, run *runState, part partproto.Part, req sched.Request, vars expr.Vars) outcome {
	release, err := a.sched.Acquire(a.work, req)
	if err != nil {
		return outcome{notStarted: true}
	}
	defer release()

	ack := make(chan bool, 1)
	a.inbox <- report{ns: ns, run: run, granted: true, ack: ack}
	if !<-ack {
		return outcome{notStarted: true}
	}

	n := ns.n
	t0 := a.clk.Now()
	with, err := evalWith(n, vars)
	if err != nil {
		return outcome{err: err}
	}
	logOut, logErr, err := a.rd.Logs(run.nr)
	if err != nil {
		return outcome{err: err}
	}
	defer func() { _ = logOut.Close(); _ = logErr.Close() }()

	got := &collector{}
	err = drive(a.work, part, partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: a.id, Node: n.ID, NodeRun: run.nr, Attempt: 1},
		With:    with, IO: n.IO,
		Env:    proc.StepEnv(string(a.id), n.ID, nil),
		Stdout: logOut, Stderr: logErr,
		Host: partproto.HostServices{Expr: &nodeEval{n: n, vars: vars}, Out: a.opt.Out},
	}, run.in, got)

	got.mu.Lock()
	defer got.mu.Unlock()
	return outcome{
		cancelled: a.work.Err() != nil, // decided by the context, not by what the part said
		items:     got.items, done: got.done, fail: got.fail, err: err,
		dur: a.clk.Now().Sub(t0),
	}
}

package engine

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/core/fold"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/engine/sched"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
	"github.com/TristanBietsch/mill/internal/store"
)

// Skip reasons (engine.md §4), the reasons a node-run is cancelled and the
// reasons a run stops (stop).
const (
	reasonBranchNotTaken  = "branch_not_taken"
	reasonUpstreamSkipped = "upstream_skipped"
	reasonUpstreamFailed  = "upstream_failed"
	reasonWhenFalse       = "when_false"
	reasonCancelled       = "cancelled"
	reasonFailFast        = "fail_fast"
	reasonBudget          = "budget"
	reasonInternal        = "internal"
)

// nodeStatus is where a node stands for the nodes that wait on it.
type nodeStatus int

const (
	nodePending  nodeStatus = iota // not decided yet
	nodeRunning                    // has live node-runs
	nodeFinished                   // done, or failed under on_error: continue: its readers go on
	nodeFailed                     // failed under on_error: fail: its readers never start
	nodeSkipped
	nodeCancelled
)

func (s nodeStatus) settled() bool { return s != nodePending && s != nodeRunning }

// nodeState is the actor's view of one node.
type nodeState struct {
	n       *pipeline.Node
	order   int // topological index
	status  nodeStatus
	runs    []*runState // in input order
	live    int
	started time.Time
	part    partproto.Part         // what every attempt runs
	req     sched.Request          // the slots every attempt takes
	ports   map[string][]core.Item // every finished node has all its ports here
	all     []core.Item            // its items in emit order, node-run by node-run
}

// runState is one node-run.
type runState struct {
	nr      string
	attempt int // 1 for the first try; a retry replaces the node-run with the next
	index   int // input item index for each, -1 for batch
	in      []core.Item
	vars    expr.Vars // what `with` sees; a retry keeps the first attempt's
	state   core.State
	items   []core.Item // stored items, in emit order
	exit    int
	err     error
}

// input returns the items ref selects from a finished node: one port, or
// for the default the "out" port when the node has it and every item when
// it does not.
func (ns *nodeState) input(ref pipeline.InRef) []core.Item {
	port := ref.Port
	if port == "" {
		if _, ok := ns.ports[partproto.PortOut]; !ok {
			return ns.all
		}
		port = partproto.PortOut
	}
	return ns.ports[port]
}

// branching reports whether the node's part has ports besides "out".
func (ns *nodeState) branching() bool {
	return len(ns.n.Ports) != 1 || ns.n.Ports[0] != partproto.PortOut
}

// report is what a worker sends the actor.
type report struct {
	run *runState
	ns  *nodeState
	// granted is set when the worker has its slots and asks to start. The
	// actor answers on ack: false means the run is stopping.
	granted bool
	ack     chan bool
	// The rest is the node-run's outcome (granted is false).
	out outcome
}

// outcome is how a node-run ended.
type outcome struct {
	notStarted bool // never got slots, or was told not to start
	cancelled  bool // the work context ended while it ran
	items      []emitted
	done       *partproto.DoneInfo
	fail       *partproto.Failure
	err        error // could not run the session at all
	timedOut   bool  // the node's timeout fired before the part finished
	usage      core.Usage
	dur        time.Duration
}

// actor owns one run. Everything in it is touched only by the goroutine
// that called Run; workers reach it through inbox.
type actor struct {
	g      *pipeline.Graph
	opt    Options
	clk    clock.Clock
	prog   io.Writer
	id     core.RunID
	rd     *store.RunDir
	sched  *sched.Scheduler
	inputs map[string]any

	ctx      context.Context // the caller's: its end means cancelled
	work     context.Context // ends on cancel and on the first failure
	stopWork context.CancelFunc

	state      fold.Run // the fold of every event appended
	nodes      map[string]*nodeState
	vars       map[string]expr.NodeVars
	byID       map[string]core.Item // every stored item by id, for lineage
	anc        map[string]*ancestry // item id -> what the items of its node-run share
	inbox      chan report
	live       int
	stopReason string // why the run is stopping, "" while it is not (stop)
	failure    error  // the error that goes with stopReason
	limits     budget.Limits

	workers sync.WaitGroup
}

// Run executes g. Independent nodes run at the same time; an each node runs
// once per input item. The first failure of a node with on_error: fail
// cancels what is live and fails the run. The run directory (events, items,
// logs, run.json) is always completed, also on failure and cancel, and Run
// does not return before every worker has stopped.
func Run(ctx context.Context, g *pipeline.Graph, opt Options) Result {
	a := &actor{
		g: g, opt: opt, clk: opt.Clock, prog: opt.Progress, sched: opt.Sched, ctx: ctx,
		nodes: make(map[string]*nodeState, len(g.Nodes)), vars: map[string]expr.NodeVars{},
		byID: map[string]core.Item{}, anc: map[string]*ancestry{}, inbox: make(chan report, 64),
	}
	if a.prog == nil {
		a.prog = io.Discard
	}
	if a.opt.Out == nil {
		a.opt.Out = io.Discard
	}
	a.opt.Out = &lockedWriter{w: a.opt.Out}
	if a.sched == nil {
		a.sched = NewScheduler()
	}
	for i, n := range g.Nodes {
		a.nodes[n.ID] = &nodeState{n: n, order: i}
	}

	inputs, err := resolveInputs(g, opt.Inputs)
	if err != nil {
		return Result{State: core.StateFailed, Err: err}
	}
	a.inputs = inputs

	a.id = core.NewRunID()
	rd, err := store.Create(opt.StoreRoot, a.id, a.clk)
	if err != nil {
		return Result{State: core.StateFailed, Err: err}
	}
	defer func() { _ = rd.Close() }()
	a.rd = rd
	a.limits = g.Budget
	if opt.BudgetTokens > 0 {
		a.limits.MaxTokens = opt.BudgetTokens
	}
	a.work, a.stopWork = context.WithCancel(ctx)
	defer a.stopWork()

	started := a.clk.Now()
	a.loop()
	a.workers.Wait()
	return a.finish(started)
}

// loop runs the run: start what is ready, take reports, repeat until
// nothing is live. It never leaves while a worker is out, whatever failed,
// so no report is ever sent to nobody.
func (a *actor) loop() {
	if err := a.rd.WriteJSON("inputs.json", a.inputs); err != nil {
		a.stop(reasonInternal, err)
	}
	if len(a.opt.Freeze) > 0 {
		if err := a.rd.Freeze(a.opt.Freeze); err != nil {
			a.stop(reasonInternal, err)
		}
	}
	a.append("", event.RunCreated{
		LogV: event.LogV, Run: a.id, Pipeline: a.g.Name, BundleHash: a.g.BundleHash, Local: true,
	})
	fmt.Fprintf(a.prog, "≋ %s %s\n", a.g.Name, shortID(a.id))

	a.schedule()
	for a.live > 0 {
		m := <-a.inbox
		if m.granted {
			m.ack <- a.start(m)
			continue
		}
		a.finished(m)
		a.schedule()
	}
}

// stopping reports whether the run has been cancelled or has been stopped:
// nothing new starts.
func (a *actor) stopping() bool { return a.stopReason != "" || a.ctx.Err() != nil }

// stop ends the run early and cancels everything live. reason is
// reasonFailFast (a node failed with on_error: fail; the run ends failed),
// reasonBudget (the run ends cancelled) or reasonInternal (the log could not
// be written; the run ends failed). The first call wins, for the reason and
// the error both. The caller's cancel is not a stop: it is seen in a.ctx and
// wins over any reason.
func (a *actor) stop(reason string, err error) {
	if a.stopReason == "" {
		a.stopReason, a.failure = reason, err
	}
	a.stopWork()
}

// cancelReason is the reason a node-run that was cancelled carries.
func (a *actor) cancelReason() string {
	if a.ctx.Err() != nil {
		return reasonCancelled
	}
	return a.stopReason
}

// append writes one event and folds it into the run's state. A failure to
// write or an event the reducer refuses fails the run.
func (a *actor) append(nr string, p event.Payload) {
	e, err := a.rd.Append(nr, p)
	if err != nil {
		a.stop(reasonInternal, err)
		return
	}
	if err := fold.ApplyInPlace(&a.state, e); err != nil {
		a.stop(reasonInternal, errs.Internal(err))
		return
	}
	a.notify(e)
}

// notify hands e to Options.OnEvent. The observer is a display: a panic in
// it is dropped, never the run's failure.
func (a *actor) notify(e event.Event) {
	if a.opt.OnEvent == nil {
		return
	}
	defer func() { _ = recover() }()
	a.opt.OnEvent(e)
}

// schedule decides every pending node whose upstream is settled, in
// topological order: skip it, fail it, or expand it into node-runs and
// start their workers (engine.md §4).
func (a *actor) schedule() {
	for _, n := range a.g.Nodes {
		ns := a.nodes[n.ID]
		if ns.status != nodePending || a.stopping() || !a.ready(n) {
			continue
		}
		if a.upstream(n, func(up *nodeState) bool { return up.status == nodeFailed || up.status == nodeCancelled }) {
			continue // decided when the run ends: skipped(upstream_failed)
		}
		if reason := a.skipReason(n); reason != "" {
			a.skip(ns, reason)
			continue
		}
		in := a.gather(n)
		items, err := decodeAll(in)
		if err != nil { // the guard checked every item
			a.failNode(ns, errs.Internal(fmt.Errorf("node %q: input item is not valid JSON: %w", n.ID, err)))
			continue
		}
		vars := expr.Vars{Inputs: a.inputs, Items: items, Nodes: a.vars, Now: a.clk.Now()}
		if n.When != nil {
			ok, err := evalWhen(n, vars)
			if err != nil {
				a.failNode(ns, err)
				continue
			}
			if !ok {
				a.skip(ns, reasonWhenFalse)
				continue
			}
		}
		a.expand(ns, in, items)
	}
}

// ready reports whether every node n waits for is settled.
func (a *actor) ready(n *pipeline.Node) bool {
	return !a.upstream(n, func(up *nodeState) bool { return !up.status.settled() })
}

// upstream reports whether f holds for any node n waits for or reads from.
func (a *actor) upstream(n *pipeline.Node, f func(*nodeState) bool) bool {
	for _, id := range n.After {
		if f(a.nodes[id]) {
			return true
		}
	}
	for _, ref := range n.In {
		if f(a.nodes[ref.Node]) {
			return true
		}
	}
	return false
}

// skipReason says why n does not run, or "" when it does. A node is skipped
// when every input it reads is closed to it: the upstream node was skipped,
// or the input is a port of a branching part that got no items. A plain
// part that emitted nothing does not skip its readers. A source with other
// inputs (a start's successor that also has edges in) is skipped the same
// way: the start adds the run's items, it never keeps a node alive (§7.4).
func (a *actor) skipReason(n *pipeline.Node) string {
	if len(n.In) == 0 {
		return ""
	}
	reason := reasonUpstreamSkipped
	for _, ref := range n.In {
		up := a.nodes[ref.Node]
		switch {
		case up.status == nodeSkipped:
		case up.branching() && len(up.input(ref)) == 0:
			reason = reasonBranchNotTaken
		default:
			return ""
		}
	}
	return reason
}

// gather collects n's input items: the run's stdin items when n is a
// source, then its inputs (a diagram's start node can feed several nodes,
// and a node that has more edges in).
func (a *actor) gather(n *pipeline.Node) []core.Item {
	var in []core.Item
	if n.Source {
		for _, raw := range a.opt.Stdin {
			in = append(in, core.Item{Data: raw})
		}
	}
	for _, ref := range n.In {
		in = append(in, a.nodes[ref.Node].input(ref)...)
	}
	return in
}

// evalWhen evaluates n's `when`, which must be true or false.
func evalWhen(n *pipeline.Node, v expr.Vars) (bool, error) {
	val, err := n.When.Eval(v)
	if err != nil {
		return false, withContext(err, fmt.Sprintf("node %q, when", n.ID))
	}
	b, ok := val.(bool)
	if !ok {
		return false, errs.New(codeExpr, "node %q: `when` must be true or false, got %T", n.ID, val).InNode(n.ID).
			WithHelp("compare it: when: ${{ size(items) > 0 }}")
	}
	return b, nil
}

// skip records a node that does not run. Its readers see a node with no
// items.
func (a *actor) skip(ns *nodeState, reason string) {
	a.append(ns.n.ID+"@1", event.NodeRunSkipped{Node: ns.n.ID, Part: ns.n.Uses, Reason: reason})
	fmt.Fprintf(a.prog, "  – %s skipped (%s)\n", ns.n.ID, strings.ReplaceAll(reason, "_", " "))
	a.settle(ns, nodeSkipped, core.StateSkipped, 0)
}

// failNode fails a node before any of its node-runs started (a bad `when`,
// a part that is not registered): one node-run is recorded so the log shows
// which node broke the run.
func (a *actor) failNode(ns *nodeState, err error) {
	run := &runState{nr: ns.n.ID + "@1", index: -1, state: core.StateFailed, err: err}
	ns.runs, ns.started = []*runState{run}, a.clk.Now()
	a.append("", event.NodeExpanded{Node: ns.n.ID, Count: 1})
	a.append(run.nr, event.NodeRunCreated{Node: ns.n.ID, Attempt: 1, Mode: ns.n.Mode, Part: ns.n.Uses})
	a.append(run.nr, event.NodeRunFinished{State: core.StateFailed, ItemsOut: map[string]int{}, Error: errObject(err)})
	a.complete(ns)
}

// expand turns a node into its node-runs and starts a worker for each: one
// for a batch node, one per input item for an each node.
func (a *actor) expand(ns *nodeState, in []core.Item, items []any) {
	n := ns.n
	part, ok := a.opt.Parts.Lookup(n.Uses)
	if !ok {
		a.failNode(ns, errs.New(codeUnknownPart, "node %q uses unknown part %q", n.ID, n.Uses).InNode(n.ID))
		return
	}
	ns.status, ns.started, ns.part = nodeRunning, a.clk.Now(), part
	if n.Mode == pipeline.ModeEach {
		for i := range in {
			ns.runs = append(ns.runs, &runState{nr: nrID(n.ID, i, 1), attempt: 1, index: i, in: in[i : i+1]})
		}
	} else {
		ns.runs = []*runState{{nr: nrID(n.ID, -1, 1), attempt: 1, index: -1, in: in}}
	}
	a.append("", event.NodeExpanded{Node: n.ID, Count: len(ns.runs)})
	if len(ns.runs) == 0 { // an each node with no items is done at once
		a.complete(ns)
		return
	}

	ns.req = sched.Request{Order: ns.order}
	if !n.Light {
		ns.req.Pools = append(ns.req.Pools, sched.Pool{Name: PoolNodes})
	}
	if n.Agent {
		ns.req.Pools = append(ns.req.Pools, sched.Pool{Name: PoolAgents})
	}
	if n.Mode == pipeline.ModeEach {
		ns.req.Pools = append(ns.req.Pools, sched.Pool{Name: "node:" + string(a.id) + "/" + n.ID, Size: n.Concurrency})
	}
	base := expr.Vars{Inputs: a.inputs, Items: items, Nodes: maps.Clone(a.vars), Now: ns.started}
	for _, run := range ns.runs {
		run.vars = base
		switch {
		case run.index >= 0:
			run.vars.Item = items[run.index]
			run.vars.Nodes = a.lineage(base.Nodes, run.in[0])
		case len(items) > 0:
			run.vars.Item = items[0]
		}
		a.create(ns, run)
		a.launch(ns, run, 0)
	}
}

// nrID is the id of a node-run: "build@1", or "build[2]@1" for item 2 of an
// each node. The number after @ is the attempt.
func nrID(node string, index, attempt int) string {
	if index < 0 {
		return fmt.Sprintf("%s@%d", node, attempt)
	}
	return fmt.Sprintf("%s[%d]@%d", node, index, attempt)
}

// create appends NodeRunCreated for run.
func (a *actor) create(ns *nodeState, run *runState) {
	var item *int
	if run.index >= 0 {
		item = &run.index
	}
	a.append(run.nr, event.NodeRunCreated{Node: ns.n.ID, Attempt: run.attempt, Item: item, Mode: ns.n.Mode, Part: ns.n.Uses})
}

// launch starts run's worker. It counts as live from now on, also while it
// waits out a retry delay.
func (a *actor) launch(ns *nodeState, run *runState, delay time.Duration) {
	ns.live++
	a.live++
	a.workers.Add(1)
	go a.worker(a.work, ns, run, delay)
}

// lineage returns nodes with, for every node the item descends from, that
// node's `item` set to the ancestor (spec §8): inside an each node-run,
// nodes.x.item is the item of x this one came from, not x's first.
//
// The items of one node-run share their parents, so the breadth-first walk
// above the parents runs once per node-run (ancestry.walk), not once per
// item: a batch node's N items used to cost N walks of N parents.
func (a *actor) lineage(nodes map[string]expr.NodeVars, it core.Item) map[string]expr.NodeVars {
	if it.Meta.ID == "" {
		return nodes
	}
	out := maps.Clone(nodes)
	self, ok := a.byID[it.Meta.ID]
	if !ok {
		return out
	}
	own := self.Meta.Node // the item itself is first in the walk, so it wins its node
	if an := a.anc[it.Meta.ID]; an != nil {
		for node, v := range an.walk(a.byID) {
			if node != own {
				nv := out[node]
				nv.Item = v
				out[node] = nv
			}
		}
	}
	if decoded, err := decodeAll([]core.Item{self}); err == nil {
		nv := out[own]
		nv.Item = decoded[0]
		out[own] = nv
	}
	return out
}

// lineageWalkMax bounds the ids visited per lineage walk, the item itself
// included.
const lineageWalkMax = 10_000

// ancestry is what the items of one node-run share: their parents and, once
// asked for, the first ancestor found for each node above them.
type ancestry struct {
	parents []string
	found   map[string]any // node -> decoded ancestor item
	walked  bool
}

// walk returns the first ancestor of each node above a.parents in breadth
// first order, decoded. It walks once and keeps the answer.
func (an *ancestry) walk(byID map[string]core.Item) map[string]any {
	if an.walked {
		return an.found
	}
	an.walked, an.found = true, map[string]any{}
	seen := map[string]bool{}
	queue := slices.Clone(an.parents)
	for n := 1; len(queue) > 0 && n < lineageWalkMax; n++ { // n starts at 1: the item was visit 0
		id := queue[0]
		queue = queue[1:]
		anc, ok := byID[id]
		if !ok {
			continue
		}
		if node := anc.Meta.Node; !seen[node] {
			seen[node] = true
			if decoded, err := decodeAll([]core.Item{anc}); err == nil {
				an.found[node] = decoded[0]
			}
		}
		queue = append(queue, anc.Meta.Parents...)
	}
	return an.found
}

// start answers a worker that has its slots: true and a NodeRunStarted
// event, or false when the run is stopping.
func (a *actor) start(m report) bool {
	if a.stopping() {
		return false
	}
	a.append(m.run.nr, event.NodeRunStarted{})
	return !a.stopping() // the append itself may have failed the run
}

// finished takes a node-run's outcome: it stores its items, records its
// usage and the event, checks the token budget, schedules a retry when the
// policy wants one, and completes the node when this was its last node-run.
func (a *actor) finished(m report) {
	ns, run, o := m.ns, m.run, m.out
	a.live--
	ns.live--

	run.state = core.StateDone
	reason := ""
	switch {
	case o.notStarted || o.cancelled:
		run.state, reason = core.StateCancelled, a.cancelReason()
	case o.timedOut:
		run.state, run.exit = core.StateFailed, 0
		run.err = errs.New(codeNodeTimeout, "node %q timed out after %s", ns.n.ID, ns.n.Timeout).InNode(ns.n.ID).
			WithHelp("raise it with `timeout` in the node's spec")
		if o.fail != nil {
			run.exit = o.fail.ExitCode
		}
	case o.err != nil:
		run.state, run.err = core.StateFailed, o.err
	case o.fail != nil:
		run.state, run.err, run.exit = core.StateFailed, o.fail.Err(ns.n.ID), o.fail.ExitCode
	case o.done != nil:
		run.exit = o.done.ExitCode
	default:
		run.state, run.err = core.StateFailed, errs.Internal(fmt.Errorf("node %q: part %s ended without Done or Fail", ns.n.ID, ns.n.Uses))
	}

	counts := map[string]int{}
	if run.state == core.StateDone {
		items, err := a.storeItems(ns.n, run, o.items)
		if err != nil {
			run.state, run.err = core.StateFailed, err
		} else {
			run.items = items
			for _, it := range items {
				counts[it.Meta.Port]++
			}
			for _, p := range ns.n.Ports {
				counts[p] += 0
			}
		}
	}
	// Usage goes in before the node-run ends: fold refuses it afterwards.
	spent := o.usage.TokensIn + o.usage.TokensOut
	if spent > 0 {
		a.append(run.nr, event.Usage{TokensIn: o.usage.TokensIn, TokensOut: o.usage.TokensOut, Model: o.usage.Model})
	}
	a.append(run.nr, event.NodeRunFinished{
		State: run.state, Reason: reason, ExitCode: run.exit,
		DurationMS: o.dur.Milliseconds(), ItemsOut: counts, Error: errObject(run.err),
	})
	if spent > 0 {
		a.checkBudget()
	}

	// A failure the policy retries is not the node's result: the node-run is
	// replaced by its next attempt and the run goes on.
	retried := run.state == core.StateFailed && !a.stopping() && a.retry(ns, run)
	// Fail fast: the first failure of an on_error: fail node cancels what is
	// live at once, before the rest of its node-runs report.
	if run.state == core.StateFailed && !retried && ns.n.OnError == pipeline.OnErrorFail {
		a.stop(reasonFailFast, run.err)
	}
	if ns.live == 0 {
		a.complete(ns)
	}
}

// checkBudget stops the run, once, when the tokens its node-runs reported
// are over the limit. The error is the run's: the node-run that crossed the
// limit keeps its own state.
func (a *actor) checkBudget() {
	if a.stopping() {
		return
	}
	total := core.Usage{TokensIn: a.state.TokensIn, TokensOut: a.state.TokensOut}
	hit, over := budget.New(a.limits).AddUsage(total).Exceeded(0)
	if !over {
		return
	}
	a.append("", event.BudgetExceeded{Limit: hit.Limit, Used: hit.Used, Max: hit.Max})
	a.stop(reasonBudget, errs.New(codeBudgetTokens, "token budget %d reached (%d used)", hit.Max, hit.Used).
		WithHelp("raise it: mill run … --budget-tokens <n>, or pipeline.budget.max_tokens in the spec file"))
}

// retry replaces the failed node-run with its next attempt when the node's
// policy asks for one, and reports whether it did. The attempt is created
// and scheduled here; its worker waits out the delay, so no slot is held.
func (a *actor) retry(ns *nodeState, run *runState) bool {
	n := ns.n
	f := retry.Failure{ExitCode: run.exit, Class: errs.ClassOf(run.err)}
	if e, ok := errs.As(run.err); ok {
		f.Code, f.Retryable, f.RetryAfter = e.Code, e.Retryable, e.RetryAfter
	}
	next := &runState{
		nr: nrID(n.ID, run.index, run.attempt+1), attempt: run.attempt + 1,
		index: run.index, in: run.in, vars: run.vars,
	}
	delay, ok := n.Retry.Next(f, n.Idempotent, run.attempt, string(a.id)+"/"+next.nr)
	if !ok {
		return false
	}
	matched, _ := n.Retry.Matched(f, n.Idempotent)
	i := slices.Index(ns.runs, run)
	ns.runs[i] = next
	of := n.Retry.Max + 1
	a.create(ns, next)
	a.append(next.nr, event.RetryScheduled{
		Attempt: next.attempt, Of: of, RetryAt: a.clk.Now().Add(delay).UTC(),
		DelayMS: delay.Milliseconds(), Reason: matched.String(),
	})
	fmt.Fprintf(a.prog, "  ↻ %s retry %d/%d in %s (%s)\n", next.nr, next.attempt, of, fmtDur(delay), matched)
	a.launch(ns, next, delay)
	return true
}

// complete settles a node whose node-runs have all ended.
func (a *actor) complete(ns *nodeState) {
	var firstErr error
	var cancelled bool
	exit := 0
	for _, run := range ns.runs {
		if run.state == core.StateFailed && firstErr == nil {
			firstErr = run.err
		}
		if run.state == core.StateCancelled {
			cancelled = true
		}
		if run.index < 0 {
			exit = run.exit
		}
	}
	dur := a.clk.Now().Sub(ns.started)
	switch {
	case firstErr != nil && ns.n.OnError == pipeline.OnErrorFail:
		a.stop(reasonFailFast, firstErr)
		fmt.Fprintf(a.prog, "  ✗ %s %s\n", ns.n.ID, failLabel(core.StateFailed, firstErr))
		a.settle(ns, nodeFailed, core.StateFailed, exit)
	case cancelled:
		fmt.Fprintf(a.prog, "  ✗ %s cancelled\n", ns.n.ID)
		a.settle(ns, nodeCancelled, core.StateCancelled, exit)
	case firstErr != nil: // on_error: continue
		fmt.Fprintf(a.prog, "  ! %s %s (continuing) %s\n", ns.n.ID, failLabel(core.StateFailed, firstErr), a.itemsLabel(ns))
		a.settle(ns, nodeFinished, core.StateFailed, exit)
	default:
		a.settle(ns, nodeFinished, core.StateDone, exit)
		fmt.Fprintf(a.prog, "  ✓ %s %s %s\n", ns.n.ID, a.itemsLabel(ns), fmtDur(dur))
	}
}

// settle gives a node its final status and publishes what its readers and
// expressions see: its items per port, concatenated node-run by node-run in
// input order, and nodes.<id>.
func (a *actor) settle(ns *nodeState, status nodeStatus, state core.State, exit int) {
	ns.status = status
	ns.ports = make(map[string][]core.Item, len(ns.n.Ports))
	for _, p := range ns.n.Ports {
		ns.ports[p] = nil
	}
	ns.all = nil
	for _, run := range ns.runs {
		for _, it := range run.items {
			ns.ports[it.Meta.Port] = append(ns.ports[it.Meta.Port], it)
			ns.all = append(ns.all, it)
		}
	}
	nv := expr.NodeVars{State: string(state), ExitCode: exit}
	if decoded, err := decodeAll(ns.all); err == nil { // the guard checked every item
		nv.Items = decoded
		if len(decoded) > 0 {
			nv.Item = decoded[0]
		}
	}
	a.vars[ns.n.ID] = nv
}

// itemsLabel is the progress text for a finished node: "3 items", for a
// part with named ports "true 1 · false 2", with "×N" for an each node.
func (a *actor) itemsLabel(ns *nodeState) string {
	var b strings.Builder
	if ns.n.Mode == pipeline.ModeEach {
		fmt.Fprintf(&b, "×%d ", len(ns.runs))
	}
	if !ns.branching() {
		fmt.Fprintf(&b, "%d items", a.count(ns, partproto.PortOut))
		return b.String()
	}
	for i, p := range ns.n.Ports {
		if i > 0 {
			b.WriteString(" · ")
		}
		fmt.Fprintf(&b, "%s %d", p, a.count(ns, p))
	}
	return b.String()
}

// count is how many items the node's finished node-runs put on port.
func (a *actor) count(ns *nodeState, port string) int {
	n := 0
	for _, run := range ns.runs {
		for _, it := range run.items {
			if it.Meta.Port == port {
				n++
			}
		}
	}
	return n
}

// storeItems gives a node-run's emitted items their meta and writes them to
// the run directory, one file per port. An item's parents are the node-run's
// inputs; an item with no workspace of its own inherits the one all its
// parents share.
func (a *actor) storeItems(n *pipeline.Node, run *runState, out []emitted) ([]core.Item, error) {
	var parents []string
	var ws *core.WorkspaceRef
	for i, it := range run.in {
		if it.Meta.ID != "" {
			parents = append(parents, it.Meta.ID)
		}
		switch {
		case i == 0:
			ws = it.WS
		case ws != nil && (it.WS == nil || it.WS.ID != ws.ID):
			ws = nil
		}
	}
	ts := a.clk.Now()
	byPort := make(map[string][]core.Item, len(n.Ports))
	for _, p := range n.Ports {
		byPort[p] = nil
	}
	items := make([]core.Item, 0, len(out))
	for _, e := range out {
		it := e.item
		idx := len(byPort[e.port])
		it.Meta = core.ItemMeta{
			ID:  fmt.Sprintf("%s/%s/%d", run.nr, e.port, idx),
			Run: a.id, Node: n.ID, Port: e.port, Index: idx, Parents: parents, TS: ts,
		}
		if it.WS == nil {
			it.WS = ws
		}
		byPort[e.port] = append(byPort[e.port], it)
		items = append(items, it)
	}
	for port, its := range byPort {
		if err := a.rd.WriteItems(run.nr, port, its); err != nil {
			return nil, err
		}
	}
	shared := &ancestry{parents: parents}
	for _, it := range items {
		a.byID[it.Meta.ID] = it
		a.anc[it.Meta.ID] = shared
	}
	return items, nil
}

// finish ends the run: it marks what a failure kept from running, evaluates
// the outputs, and writes RunFinished and run.json, whatever the outcome.
func (a *actor) finish(started time.Time) Result {
	state := core.StateDone
	// A budget stop that was already recorded stays a budget stop when the
	// caller cancels while the run winds down: the log says BudgetExceeded,
	// and the exit code must say so too.
	budgetStop := a.stopReason == reasonBudget
	switch {
	case budgetStop, a.ctx.Err() != nil && !a.settled():
		state = core.StateCancelled
	case a.failure != nil:
		state = core.StateFailed
		a.skipDownstreamOfFailures()
	}

	outputs, err := a.evalOutputs(state == core.StateDone)
	if err != nil && state == core.StateDone {
		state, a.failure = core.StateFailed, err
	}

	ended := a.clk.Now()
	res := Result{RunID: a.id, State: state, Outputs: outputs, Dir: a.rd.Path}
	fin := event.RunFinished{State: state, DurationMS: ended.Sub(started).Milliseconds()}
	switch {
	case state == core.StateCancelled && budgetStop:
		res.Err, fin.Reason, fin.Error = a.failure, reasonBudget, errObject(a.failure)
	case state == core.StateCancelled:
		res.Err, fin.Reason = a.ctx.Err(), reasonCancelled
	case state == core.StateFailed:
		res.Err, fin.Error = a.failure, errObject(a.failure)
	}
	res.Reason = fin.Reason
	if e, err := a.rd.Append("", fin); err != nil {
		if res.Err == nil {
			res.State, res.Err = core.StateFailed, err
		}
	} else if ferr := fold.ApplyInPlace(&a.state, e); ferr != nil && res.Err == nil {
		res.State, res.Err = core.StateFailed, errs.Internal(ferr)
	} else {
		a.notify(e)
	}
	rec := map[string]any{
		"run": string(a.id), "pipeline": a.g.Name, "state": string(res.State), "outputs": outputs,
		"started_at":  started.UTC().Format(time.RFC3339Nano),
		"finished_at": ended.UTC().Format(time.RFC3339Nano),
	}
	if err := a.rd.WriteJSON("run.json", rec); err != nil && res.Err == nil {
		res.State, res.Err = core.StateFailed, err
	}
	res.state = a.state
	return res
}

// settled reports whether every node ended (finished, failed or skipped)
// and none was cancelled: a cancel that came after that changes nothing.
func (a *actor) settled() bool {
	for _, ns := range a.nodes {
		switch ns.status {
		case nodeFinished, nodeFailed, nodeSkipped:
		default:
			return false
		}
	}
	return true
}

// skipDownstreamOfFailures records, for a failed run, the nodes that never
// started because a node they depend on failed. Nodes that were merely not
// reached stay pending (they have no event).
func (a *actor) skipDownstreamOfFailures() {
	blocked := map[string]bool{}
	for _, n := range a.g.Nodes { // topological order: one pass is enough
		ns := a.nodes[n.ID]
		if ns.status == nodeFailed {
			blocked[n.ID] = true
			continue
		}
		if ns.status != nodePending {
			continue
		}
		if a.upstream(n, func(up *nodeState) bool { return blocked[up.n.ID] }) {
			blocked[n.ID] = true
			a.append(n.ID+"@1", event.NodeRunSkipped{Node: n.ID, Part: n.Uses, Reason: reasonUpstreamFailed})
			fmt.Fprintf(a.prog, "  – %s skipped (upstream failed)\n", n.ID)
			ns.status = nodeSkipped
		}
	}
}

// evalOutputs evaluates the pipeline's outputs. An output whose failure can
// only come from the nodes it reads, all of which have no items (skipped,
// failed, never started), is null rather than an error; one that also reads a
// node with items keeps its error. With strict unset, any other error also gives null: outputs of a
// run that did not finish are best effort.
func (a *actor) evalOutputs(strict bool) (map[string]any, error) {
	outs := make(map[string]any, len(a.g.Outputs))
	v := expr.Vars{Inputs: a.inputs, Nodes: a.vars, Now: a.clk.Now()}
	for _, o := range a.g.Outputs {
		val, err := o.Expr.Eval(v)
		if err != nil {
			ids := o.Expr.Refs().Nodes
			empty := len(ids) > 0
			for _, id := range ids {
				if len(a.vars[id].Items) != 0 {
					empty = false
				}
			}
			if strict && !empty {
				return outs, withContext(err, fmt.Sprintf("output %q", o.Name))
			}
			val = nil
		}
		outs[o.Name] = val
	}
	return outs, nil
}

// errObject is err as a §29.3 object for an event, nil for no error.
func errObject(err error) *errs.Object {
	if err == nil {
		return nil
	}
	e, ok := errs.As(err)
	if !ok {
		e = errs.Internal(err)
	}
	return errs.ToObject(e)
}

// lockedWriter serializes writes from node-runs that share mill's stdout.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

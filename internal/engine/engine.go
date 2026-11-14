// Package engine runs a compiled pipeline graph sequentially in-process: it
// feeds items from node to node, writes the run directory and returns the
// outputs (L4). It never imports parthost or the built-in parts; the
// composition root supplies them through PartSource.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
	"github.com/TristanBietsch/mill/internal/proc"
	"github.com/TristanBietsch/mill/internal/store"
)

const (
	codeInputRequired = "M1309"
	codeExpr          = "M3101"
	codeUnknownPart   = "M5101"
)

// PartSource finds a part by id. parthost.Registry implements it.
type PartSource interface {
	Lookup(id string) (partproto.Part, bool)
}

// Options is everything Run needs besides the graph.
type Options struct {
	Parts     PartSource
	Clock     clock.Clock
	StoreRoot string
	Inputs    map[string]any
	Stdin     []json.RawMessage // items for the first source node only
	Out       io.Writer         // mill's results stream (the stdout part writes here)
	Progress  io.Writer         // human progress lines (stderr)
}

// Result is the outcome of a run. Err is nil for a done run; for a cancelled
// run it is the context error. RunID and Dir are empty when the run failed
// before a run directory was created.
type Result struct {
	RunID   core.RunID
	State   core.State
	Outputs map[string]any
	Dir     string
	Err     error
}

// nodeDone is what downstream nodes see of a finished node: its items per
// port and, in all, every item in the order the part emitted them.
type nodeDone struct {
	ports   map[string][]core.Item
	all     []core.Item
	skipped bool
}

// input returns the items ref selects: one port, or for the default port
// "out" when the node has it and every item when it does not.
func (d *nodeDone) input(ref pipeline.InRef) []core.Item {
	port := ref.Port
	if port == "" {
		if _, ok := d.ports[partproto.PortOut]; !ok {
			return d.all
		}
		port = partproto.PortOut
	}
	return d.ports[port]
}

type runner struct {
	g      *pipeline.Graph
	opt    Options
	clk    clock.Clock
	prog   io.Writer
	id     core.RunID
	rd     *store.RunDir
	inputs map[string]any
	done   map[string]*nodeDone
	vars   map[string]expr.NodeVars
}

// Run executes g node by node in graph order. The first failure stops the
// run. The run directory (events, items, logs, run.json) is always completed,
// also on failure and cancel. Run does not return before the finishing events
// are written.
func Run(ctx context.Context, g *pipeline.Graph, opt Options) Result {
	r := &runner{
		g: g, opt: opt, clk: opt.Clock, prog: opt.Progress,
		done: map[string]*nodeDone{}, vars: map[string]expr.NodeVars{},
	}
	if r.prog == nil {
		r.prog = io.Discard
	}
	if r.opt.Out == nil {
		r.opt.Out = io.Discard
	}

	inputs, err := resolveInputs(g, opt.Inputs)
	if err != nil {
		return Result{State: core.StateFailed, Err: err}
	}
	r.inputs = inputs

	r.id = core.NewRunID()
	rd, err := store.Create(opt.StoreRoot, r.id, r.clk)
	if err != nil {
		return Result{State: core.StateFailed, Err: err}
	}
	defer func() { _ = rd.Close() }()
	r.rd = rd

	started := r.clk.Now()
	state, outputs, runErr := r.execute(ctx)
	return r.finish(started, state, outputs, runErr)
}

// execute does everything between RunCreated and RunFinished.
func (r *runner) execute(ctx context.Context) (core.State, map[string]any, error) {
	if err := r.rd.WriteJSON("inputs.json", r.inputs); err != nil {
		return core.StateFailed, nil, err
	}
	if err := r.rd.Event("RunCreated", "", map[string]any{
		"log_v": 1, "run": string(r.id), "pipeline": r.g.Name,
		"bundle_hash": r.g.BundleHash, "local": true,
	}); err != nil {
		return core.StateFailed, nil, err
	}
	fmt.Fprintf(r.prog, "≋ %s %s\n", r.g.Name, shortID(r.id))

	stdinUsed := false
	for _, n := range r.g.Nodes {
		if ctx.Err() != nil {
			return core.StateCancelled, nil, ctx.Err()
		}
		var in []core.Item
		if n.Source {
			if !stdinUsed {
				for _, raw := range r.opt.Stdin {
					in = append(in, core.Item{Data: raw})
				}
			}
			stdinUsed = true
		} else {
			for _, ref := range n.In {
				in = append(in, r.done[ref.Node].input(ref)...)
			}
		}
		if reason := r.skipReason(n); reason != "" {
			if err := r.skipNode(n, reason); err != nil {
				return core.StateFailed, nil, err
			}
			continue
		}
		if state, err := r.runNode(ctx, n, in); err != nil {
			return state, nil, err
		}
	}

	outs, err := r.evalOutputs()
	if err != nil {
		return core.StateFailed, nil, err
	}
	return core.StateDone, outs, nil
}

// skipReason says why n does not run, or "" when it does (engine.md §4). A
// node is skipped when every input it reads is closed to it: the upstream
// node was skipped, or the input is a port of a branching part that got no
// items. A plain part that emitted nothing does not skip its readers.
func (r *runner) skipReason(n *pipeline.Node) string {
	if len(n.In) == 0 {
		return ""
	}
	reason := "upstream_skipped"
	for _, ref := range n.In {
		up := r.done[ref.Node]
		switch {
		case up.skipped:
		case up.branching() && len(up.input(ref)) == 0:
			reason = "branch_not_taken"
		default:
			return ""
		}
	}
	return reason
}

// branching reports whether the node's part has ports besides "out".
func (d *nodeDone) branching() bool {
	_, out := d.ports[partproto.PortOut]
	return len(d.ports) > 1 || !out
}

// skipNode records a node that did not run. Downstream it counts as a node
// with no items.
func (r *runner) skipNode(n *pipeline.Node, reason string) error {
	if err := r.rd.Event("NodeRunFinished", n.ID+"@1", map[string]any{
		"state": string(core.StateSkipped), "reason": reason,
		"exit_code": 0, "duration_ms": 0, "items_out": map[string]int{},
	}); err != nil {
		return err
	}
	fmt.Fprintf(r.prog, "  – %s skipped (%s)\n", n.ID, strings.ReplaceAll(reason, "_", " "))
	nd := &nodeDone{ports: make(map[string][]core.Item, len(n.Ports)), skipped: true}
	for _, p := range n.Ports {
		nd.ports[p] = nil
	}
	r.done[n.ID] = nd
	r.vars[n.ID] = expr.NodeVars{State: string(core.StateSkipped)}
	return nil
}

// runNode runs one node end to end: it opens a session on the node's part,
// feeds it the input, and stores what the part emitted. A non-nil error
// comes with the run state to finish in (failed or cancelled).
func (r *runner) runNode(ctx context.Context, n *pipeline.Node, in []core.Item) (core.State, error) {
	nr := n.ID + "@1"

	items, err := decodeAll(in)
	if err != nil {
		return core.StateFailed, r.failNodeEarly(nr, n, errs.Internal(fmt.Errorf("node %q: input item is not valid JSON: %w", n.ID, err)))
	}
	vars := expr.Vars{Inputs: r.inputs, Items: items, Nodes: maps.Clone(r.vars), Now: r.clk.Now()}
	if len(items) > 0 {
		vars.Item = items[0]
	}
	with, err := evalWith(n, vars)
	if err != nil {
		return core.StateFailed, r.failNodeEarly(nr, n, err)
	}

	part, ok := r.opt.Parts.Lookup(n.Uses)
	if !ok {
		return core.StateFailed, r.failNodeEarly(nr, n,
			errs.New(codeUnknownPart, "node %q uses unknown part %q", n.ID, n.Uses).InNode(n.ID))
	}

	logOut, logErr, err := r.rd.Logs(nr)
	if err != nil {
		return core.StateFailed, err
	}
	defer func() { _ = logOut.Close(); _ = logErr.Close() }()

	if err := r.rd.Event("NodeRunStarted", nr, map[string]any{"node": n.ID, "part": n.Uses}); err != nil {
		return core.StateFailed, err
	}
	t0 := r.clk.Now()
	got := &collector{}
	runErr := drive(ctx, part, partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: r.id, Node: n.ID, NodeRun: nr, Attempt: 1},
		With:    with, IO: n.IO,
		Env:    proc.StepEnv(string(r.id), n.ID, nil),
		Stdout: logOut, Stderr: logErr,
		Host: partproto.HostServices{Expr: &nodeEval{n: n, vars: vars}, Out: r.opt.Out},
	}, in, got)
	dur := r.clk.Now().Sub(t0)

	state, exit := core.StateDone, 0
	switch {
	case ctx.Err() != nil: // cancel is decided by the context, not by what the part said
		state, runErr = core.StateCancelled, ctx.Err()
	case runErr != nil:
		state = core.StateFailed
	case got.fail != nil:
		state, runErr, exit = core.StateFailed, got.fail.Err(n.ID), got.fail.ExitCode
	case got.done != nil:
		exit = got.done.ExitCode
	default:
		state, runErr = core.StateFailed, errs.Internal(fmt.Errorf("node %q: part %s ended without Done or Fail", n.ID, n.Uses))
	}

	var nd *nodeDone
	if state == core.StateDone {
		if nd, err = r.storeItems(nr, n, in, got.items); err != nil {
			state, runErr = core.StateFailed, err
		}
	}
	counts := map[string]int{}
	if state == core.StateDone {
		for port, its := range nd.ports {
			counts[port] = len(its)
		}
	}
	if err := r.rd.Event("NodeRunFinished", nr, map[string]any{
		"state": string(state), "exit_code": exit,
		"duration_ms": dur.Milliseconds(), "items_out": counts,
	}); err != nil {
		return core.StateFailed, err
	}

	if state != core.StateDone {
		fmt.Fprintf(r.prog, "  ✗ %s %s\n", n.ID, failLabel(state, runErr))
		return state, runErr
	}
	fmt.Fprintf(r.prog, "  ✓ %s %s %s\n", n.ID, itemsLabel(n, nd), fmtDur(dur))
	r.done[n.ID] = nd
	outItems, err := decodeAll(nd.all)
	if err != nil { // the guard checked every item
		return core.StateFailed, errs.Internal(err)
	}
	nv := expr.NodeVars{Items: outItems, State: string(core.StateDone), ExitCode: exit}
	if len(outItems) > 0 {
		nv.Item = outItems[0]
	}
	r.vars[n.ID] = nv
	return core.StateDone, nil
}

// drive runs one session: open, feed, end of input, close. The part's
// answer lands in got. The returned error is a failure to run the session
// at all; a part's own failure is got.fail.
func drive(ctx context.Context, part partproto.Part, req partproto.OpenRequest, in []core.Item, got *collector) error {
	s, err := part.Open(ctx, req, got)
	if err != nil {
		return errs.Internal(fmt.Errorf("open part %s: %w", part.Describe().ID, err))
	}
	defer func() { _ = s.Close() }()
	stop := context.AfterFunc(ctx, func() { s.Cancel("run cancelled") })
	defer stop()
	for _, it := range in {
		if err := s.Item(ctx, it); err != nil {
			return errs.Internal(fmt.Errorf("part %s: item: %w", part.Describe().ID, err))
		}
	}
	if err := s.EndOfInput(ctx); err != nil {
		return errs.Internal(fmt.Errorf("part %s: end of input: %w", part.Describe().ID, err))
	}
	return nil
}

// emitted is one item a part sent, before the engine gives it its meta.
type emitted struct {
	port string
	item core.Item
}

// collector is the engine's Emitter for one node-run.
type collector struct {
	mu    sync.Mutex
	items []emitted
	usage core.Usage
	done  *partproto.DoneInfo
	fail  *partproto.Failure
}

func (c *collector) Item(port string, it core.Item) error {
	c.mu.Lock()
	c.items = append(c.items, emitted{port, it})
	c.mu.Unlock()
	return nil
}

// Log drops part log lines: M1 slice F routes them to the run's log.
func (c *collector) Log(slog.Level, string, ...slog.Attr) {}

func (c *collector) Usage(u core.Usage) {
	c.mu.Lock()
	c.usage.TokensIn += u.TokensIn
	c.usage.TokensOut += u.TokensOut
	c.usage.TokensCache += u.TokensCache
	c.usage.CostMicroUSD += u.CostMicroUSD
	c.mu.Unlock()
}

func (c *collector) Done(d partproto.DoneInfo) {
	c.mu.Lock()
	if c.done == nil && c.fail == nil {
		c.done = &d
	}
	c.mu.Unlock()
}

func (c *collector) Fail(f partproto.Failure) {
	c.mu.Lock()
	if c.done == nil && c.fail == nil {
		c.fail = &f
	}
	c.mu.Unlock()
}

// nodeEval evaluates a node's per-item fields against a snapshot of the
// run's variables taken when the node started.
type nodeEval struct {
	n    *pipeline.Node
	vars expr.Vars
}

func (e *nodeEval) Eval(field string, item core.Item) (any, error) {
	tree, ok := e.n.PerItem[field]
	if !ok {
		return nil, nil
	}
	v := e.vars
	if len(item.Data) > 0 {
		dec := json.NewDecoder(bytes.NewReader(item.Data))
		dec.UseNumber()
		var data any
		if err := dec.Decode(&data); err != nil {
			return nil, errs.Internal(fmt.Errorf("node %q: item is not valid JSON: %w", e.n.ID, err))
		}
		v.Item = normalize(data)
	}
	out, err := evalTree(tree, v)
	if err != nil {
		return nil, withContext(err, fmt.Sprintf("node %q, %s", e.n.ID, field))
	}
	return out, nil
}

func (e *nodeEval) Source(field string) string { return e.n.PerItemSrc[field] }

// itemsLabel is the progress text for a finished node: "3 items", or for a
// part with named ports "true 1 · false 2".
func itemsLabel(n *pipeline.Node, nd *nodeDone) string {
	if len(n.Ports) == 1 && n.Ports[0] == partproto.PortOut {
		return fmt.Sprintf("%d items", len(nd.all))
	}
	parts := make([]string, len(n.Ports))
	for i, p := range n.Ports {
		parts[i] = fmt.Sprintf("%s %d", p, len(nd.ports[p]))
	}
	return strings.Join(parts, " · ")
}

// failNodeEarly records a node that failed before its part started: the
// events still pair up so the log shows which node broke the run.
func (r *runner) failNodeEarly(nr string, n *pipeline.Node, err error) error {
	if e := r.rd.Event("NodeRunStarted", nr, map[string]any{"node": n.ID, "part": n.Uses}); e != nil {
		return e
	}
	if e := r.rd.Event("NodeRunFinished", nr, map[string]any{
		"state": string(core.StateFailed), "exit_code": 0, "duration_ms": 0, "items_out": map[string]int{},
	}); e != nil {
		return e
	}
	fmt.Fprintf(r.prog, "  ✗ %s %s\n", n.ID, failLabel(core.StateFailed, err))
	return err
}

// storeItems gives the emitted items their meta and writes them to the run
// directory, one file per port. Every item's parents are the node-run's
// inputs; an item with no workspace of its own inherits the one all its
// parents share.
func (r *runner) storeItems(nr string, n *pipeline.Node, in []core.Item, out []emitted) (*nodeDone, error) {
	var parents []string
	var ws *core.WorkspaceRef
	for i, it := range in {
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
	ts := r.clk.Now()
	nd := &nodeDone{ports: make(map[string][]core.Item, len(n.Ports))}
	for _, p := range n.Ports {
		nd.ports[p] = nil
	}
	for _, e := range out {
		it := e.item
		idx := len(nd.ports[e.port])
		it.Meta = core.ItemMeta{
			ID:  fmt.Sprintf("%s/%s/%d", nr, e.port, idx),
			Run: r.id, Node: n.ID, Port: e.port, Index: idx, Parents: parents, TS: ts,
		}
		if it.WS == nil {
			it.WS = ws
		}
		nd.ports[e.port] = append(nd.ports[e.port], it)
		nd.all = append(nd.all, it)
	}
	for port, items := range nd.ports {
		if err := r.rd.WriteItems(nr, port, items); err != nil {
			return nil, err
		}
	}
	return nd, nil
}

func (r *runner) evalOutputs() (map[string]any, error) {
	outs := make(map[string]any, len(r.g.Outputs))
	v := expr.Vars{Inputs: r.inputs, Nodes: r.vars, Now: r.clk.Now()}
	for _, o := range r.g.Outputs {
		val, err := o.Expr.Eval(v)
		if err != nil {
			return nil, withContext(err, fmt.Sprintf("output %q", o.Name))
		}
		outs[o.Name] = val
	}
	return outs, nil
}

// finish writes RunFinished and run.json, whatever the outcome.
func (r *runner) finish(started time.Time, state core.State, outputs map[string]any, runErr error) Result {
	ended := r.clk.Now()
	if outputs == nil {
		outputs = map[string]any{}
	}
	data := map[string]any{"state": string(state), "duration_ms": ended.Sub(started).Milliseconds()}
	switch {
	case state == core.StateCancelled:
		data["reason"] = "cancelled"
	case runErr != nil:
		data["reason"] = runErr.Error()
	}
	res := Result{RunID: r.id, State: state, Outputs: outputs, Dir: r.rd.Path, Err: runErr}
	if err := r.rd.Event("RunFinished", "", data); err != nil && res.Err == nil {
		res.State, res.Err = core.StateFailed, err
	}
	rec := map[string]any{
		"run": string(r.id), "pipeline": r.g.Name, "state": string(res.State), "outputs": outputs,
		"started_at":  started.UTC().Format(time.RFC3339Nano),
		"finished_at": ended.UTC().Format(time.RFC3339Nano),
	}
	if err := r.rd.WriteJSON("run.json", rec); err != nil && res.Err == nil {
		res.State, res.Err = core.StateFailed, err
	}
	return res
}

// resolveInputs applies declared defaults and normalizes numbers. Provided
// values that the pipeline does not declare are dropped.
func resolveInputs(g *pipeline.Graph, given map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(g.Inputs))
	for _, d := range g.Inputs {
		switch v, ok := given[d.Name]; {
		case ok:
			out[d.Name] = normalize(asDeclared(d.Type, v))
		case d.HasDefault:
			out[d.Name] = normalize(d.Default)
		default:
			return nil, errs.New(codeInputRequired, "input %q is required", d.Name).
				WithHelp(fmt.Sprintf("pass it with --input %s=<value>", d.Name))
		}
	}
	return out, nil
}

// asDeclared keeps a value given for a `type: string` input as text. The
// command line reads `--input x=true` and `x=42` as JSON, which is right
// for other types and wrong for a string: the text the user typed is what
// the pipeline should see.
func asDeclared(typ string, v any) any {
	if typ != "string" {
		return v
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case bool, int, int64, float64:
		return fmt.Sprint(x)
	case nil:
		return "null"
	}
	if b, err := json.Marshal(v); err == nil {
		return string(b)
	}
	return v
}

// evalWith evaluates a node's with-tree into the map a part receives.
func evalWith(n *pipeline.Node, v expr.Vars) (map[string]any, error) {
	if n.With == nil {
		return map[string]any{}, nil
	}
	val, err := evalTree(n.With, v)
	if err != nil {
		return nil, withContext(err, fmt.Sprintf("node %q", n.ID))
	}
	m, ok := val.(map[string]any)
	if !ok {
		return nil, errs.New(codeExpr, "node %q: with must be a map", n.ID)
	}
	return m, nil
}

func evalTree(t any, v expr.Vars) (any, error) {
	switch x := t.(type) {
	case *expr.Template:
		return x.Eval(v)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			ev, err := evalTree(e, v)
			if err != nil {
				return nil, err
			}
			out[k] = ev
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			ev, err := evalTree(e, v)
			if err != nil {
				return nil, err
			}
			out[i] = ev
		}
		return out, nil
	default:
		return t, nil
	}
}

// withContext returns an M3101 error whose message is prefixed with ctxt.
func withContext(err error, ctxt string) error {
	var ee *errs.Error
	if errors.As(err, &ee) {
		return errs.New(codeExpr, "%s: %s", ctxt, ee.Message).
			At(ee.Where.File, ee.Where.Line, ee.Where.Col).Src(ee.Where.Source).WithHelp(ee.Help...)
	}
	return errs.New(codeExpr, "%s: %v", ctxt, err)
}

// decodeAll decodes item JSON for expressions.
func decodeAll(items []core.Item) ([]any, error) {
	out := make([]any, len(items))
	for i, it := range items {
		dec := json.NewDecoder(bytes.NewReader(it.Data))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("item %d: trailing data after JSON value", i)
		}
		out[i] = normalize(v)
	}
	return out, nil
}

// normalize makes numbers CEL-friendly: whole numbers are int64 and
// fractional ones float64, recursively.
func normalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return wholeOrFloat(f)
	case float64:
		return wholeOrFloat(x)
	case float32:
		return wholeOrFloat(float64(x))
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case uint:
		return int64(x) //nolint:gosec // input values are small user numbers
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalize(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalize(e)
		}
		return out
	default:
		return v
	}
}

// wholeOrFloat returns f as int64 when it is a whole number that int64
// represents exactly, else f.
func wholeOrFloat(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	return f
}

func shortID(id core.RunID) string {
	if len(id) > 8 {
		return string(id[:8])
	}
	return string(id)
}

func failLabel(state core.State, err error) string {
	if state == core.StateCancelled {
		return "cancelled"
	}
	var ee *errs.Error
	if errors.As(err, &ee) {
		return ee.Code
	}
	return string(state)
}

func fmtDur(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

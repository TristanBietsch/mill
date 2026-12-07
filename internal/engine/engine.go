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
	"math"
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
	codePartFailed    = "M5201"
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

// nodeDone is what downstream nodes and outputs see of a finished node.
type nodeDone struct {
	raw   []json.RawMessage
	items []any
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
		var in []json.RawMessage
		if n.Source {
			if !stdinUsed {
				in = r.opt.Stdin
			}
			stdinUsed = true
		} else {
			for _, up := range n.In {
				in = append(in, r.done[up].raw...)
			}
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

// runNode runs one node end to end. A non-nil error comes with the run state
// to finish in (failed or cancelled).
func (r *runner) runNode(ctx context.Context, n *pipeline.Node, in []json.RawMessage) (core.State, error) {
	nr := n.ID + "@1"

	items, err := decodeAll(in)
	if err != nil {
		return core.StateFailed, r.failNodeEarly(nr, n, partFailed(n.ID, "input item is not valid JSON: "+err.Error()))
	}
	var item any
	if len(items) > 0 {
		item = items[0]
	}
	with, err := evalWith(n, expr.Vars{
		Inputs: r.inputs, Items: items, Item: item, Nodes: r.vars, Now: r.clk.Now(),
	})
	if err != nil {
		return core.StateFailed, r.failNodeEarly(nr, n, err)
	}

	part, ok := r.opt.Parts.Lookup(n.Uses)
	if !ok {
		return core.StateFailed, r.failNodeEarly(nr, n, &errs.Error{
			Code: codeUnknownPart, Message: fmt.Sprintf("node %q uses unknown part %q", n.ID, n.Uses),
		})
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
	res, runErr := part.Run(ctx, partproto.Call{
		RunID: r.id, Node: n.ID, NR: nr, IO: n.IO,
		With: with, Input: in,
		Stdout: logOut, Stderr: logErr, Out: r.opt.Out,
		Env: proc.StepEnv(string(r.id), n.ID, nil),
	})
	dur := r.clk.Now().Sub(t0)

	state := core.StateDone
	switch {
	case ctx.Err() != nil: // cancel is decided by the context, not the part's error text
		state, runErr = core.StateCancelled, ctx.Err()
	case runErr != nil:
		state = core.StateFailed
		var ee *errs.Error
		if !errors.As(runErr, &ee) {
			runErr = partFailed(n.ID, runErr.Error())
		}
	}

	var outItems []any
	if state == core.StateDone {
		if outItems, err = r.storeItems(nr, n, res.Items); err != nil {
			state, runErr = core.StateFailed, err
		}
	}
	itemsOut := 0
	if state == core.StateDone {
		itemsOut = len(res.Items)
	}
	if err := r.rd.Event("NodeRunFinished", nr, map[string]any{
		"state": string(state), "exit_code": res.ExitCode,
		"duration_ms": dur.Milliseconds(), "items_out": itemsOut,
	}); err != nil {
		return core.StateFailed, err
	}

	if state != core.StateDone {
		fmt.Fprintf(r.prog, "  ✗ %s %s\n", n.ID, failLabel(state, runErr))
		return state, runErr
	}
	fmt.Fprintf(r.prog, "  ✓ %s %d items %s\n", n.ID, itemsOut, fmtDur(dur))
	nd := &nodeDone{raw: res.Items, items: outItems}
	r.done[n.ID] = nd
	nv := expr.NodeVars{Items: outItems, State: string(core.StateDone), ExitCode: res.ExitCode}
	if len(outItems) > 0 {
		nv.Item = outItems[0]
	}
	r.vars[n.ID] = nv
	return core.StateDone, nil
}

// failNodeEarly records a node that failed before its part started: the
// events still pair up so the log shows which node broke the run.
func (r *runner) failNodeEarly(nr string, n *pipeline.Node, err error) error {
	if e := r.rd.Event("NodeRunStarted", nr, map[string]any{"node": n.ID, "part": n.Uses}); e != nil {
		return e
	}
	if e := r.rd.Event("NodeRunFinished", nr, map[string]any{
		"state": string(core.StateFailed), "exit_code": 0, "duration_ms": 0, "items_out": 0,
	}); e != nil {
		return e
	}
	fmt.Fprintf(r.prog, "  ✗ %s %s\n", n.ID, failLabel(core.StateFailed, err))
	return err
}

// storeItems writes a node's items to the run directory and returns them
// decoded for expressions.
func (r *runner) storeItems(nr string, n *pipeline.Node, raw []json.RawMessage) ([]any, error) {
	decoded, err := decodeAll(raw)
	if err != nil {
		return nil, partFailed(n.ID, "part returned an item that is not valid JSON: "+err.Error())
	}
	ts := r.clk.Now()
	items := make([]core.Item, len(raw))
	for i, d := range raw {
		items[i] = core.Item{Data: d, Meta: core.ItemMeta{
			ID:  fmt.Sprintf("%s/out/%d", nr, i),
			Run: r.id, Node: n.ID, Port: "out", Index: i, TS: ts,
		}}
	}
	if err := r.rd.WriteItems(nr, "out", items); err != nil {
		return nil, err
	}
	return decoded, nil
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
			out[d.Name] = normalize(v)
		case d.HasDefault:
			out[d.Name] = normalize(d.Default)
		default:
			return nil, &errs.Error{
				Code: codeInputRequired, Message: fmt.Sprintf("input %q is required", d.Name),
				Help: fmt.Sprintf("pass it with --input %s=<value>", d.Name),
			}
		}
	}
	return out, nil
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
		return nil, &errs.Error{Code: codeExpr, Message: fmt.Sprintf("node %q: with must be a map", n.ID)}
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
		c := *ee
		c.Code = codeExpr
		c.Message = ctxt + ": " + ee.Message
		return &c
	}
	return &errs.Error{Code: codeExpr, Message: ctxt + ": " + err.Error()}
}

func partFailed(node, msg string) *errs.Error {
	return &errs.Error{Code: codePartFailed, Message: fmt.Sprintf("node %q failed: %s", node, msg)}
}

// decodeAll decodes item JSON for expressions.
func decodeAll(raw []json.RawMessage) ([]any, error) {
	out := make([]any, len(raw))
	for i, r := range raw {
		dec := json.NewDecoder(bytes.NewReader(r))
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

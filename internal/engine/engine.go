// Package engine runs a compiled pipeline graph (L4). One run actor owns a
// run: it decides what is ready, writes every event and item file, and keeps
// the run's state as a fold over those events. Workers, one per node-run,
// take slots from the scheduler, drive the part and report back. The engine
// never imports parthost or the built-in parts; the composition root
// supplies them through PartSource.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/core/fold"
	"github.com/TristanBietsch/mill/internal/engine/sched"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

const (
	codeInputRequired = "M1309"
	codeExpr          = "M3101"
	codeUnknownPart   = "M5101"
	codeBudgetTokens  = "M4101"
	codeNodeTimeout   = "M4201"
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
	// Sched is the slot scheduler. Nil means a private one with the default
	// pool sizes; the daemon will share one across runs.
	Sched *sched.Scheduler
	// BudgetTokens, when above zero, replaces the pipeline's
	// budget.max_tokens (`mill run --budget-tokens`).
	BudgetTokens int64
	// OnEvent, when set, sees every event right after it is logged, on the
	// run actor's goroutine: it must return quickly and must not call back
	// into the run (the live diagram of `mill run`, spec §17.7).
	OnEvent func(event.Event)
	// Freeze, base name → content, is copied into the run dir's pipeline/
	// before the run starts: the pipeline as it ran (storage.md §1).
	Freeze map[string][]byte
}

// Default sizes of the fixed slot pools (engine.md §5).
const (
	PoolNodes  = "nodes"
	PoolAgents = "agents"

	DefaultMaxNodes  = 16
	DefaultMaxAgents = 4
)

// NewScheduler returns a scheduler with the default fixed pools.
func NewScheduler() *sched.Scheduler {
	return sched.New(map[string]int{PoolNodes: DefaultMaxNodes, PoolAgents: DefaultMaxAgents})
}

// Result is the outcome of a run. Err is nil for a done run; for a run the
// caller cancelled it is the context error, and for one stopped by its
// budget the M4101 error. Reason is "" for a done or failed run, "cancelled"
// when the caller cancelled and "budget" when a budget stopped it. RunID and
// Dir are empty when the run failed before a run directory was created.
type Result struct {
	RunID   core.RunID
	State   core.State
	Reason  string
	Outputs map[string]any
	Dir     string
	Err     error

	state fold.Run // what the actor folded; tests compare it with a replay
}

// Folded returns the run state the engine folded from the events it wrote.
func (r Result) Folded() fold.Run { return r.state }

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
	if u.Model != "" {
		c.usage.Model = u.Model
	}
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

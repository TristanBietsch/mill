package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	coreevent "github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/core/fold"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/luaapi"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/sh"
	"github.com/TristanBietsch/mill/internal/parts/builtin/stdout"
	"github.com/TristanBietsch/mill/internal/pipeline"
	"go.uber.org/goleak"
)

// reg is a test PartSource and pipeline.PartSet. Parts are guarded, as the
// real registry guards them.
type reg map[string]partproto.Part

func (r reg) Lookup(id string) (partproto.Part, bool) {
	p, ok := r[id]
	if !ok {
		return nil, false
	}
	return parthost.Guard(p), true
}

func (r reg) Manifest(id string) (partproto.Manifest, bool) {
	p, ok := r[id]
	if !ok {
		return partproto.Manifest{}, false
	}
	return p.Describe(), true
}

func (r reg) IDs() []string {
	ids := make([]string, 0, len(r))
	for id := range r {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// fakeCall and fakeResult are what a fakePart sees and returns.
type fakeCall struct {
	With           map[string]any
	Input          []json.RawMessage
	Env            []string
	Stdout, Stderr io.Writer
}

type fakeResult struct {
	Items []json.RawMessage
}

// fakePart is a Part defined by a function.
type fakePart func(ctx context.Context, c fakeCall) (fakeResult, error)

func (f fakePart) Describe() partproto.Manifest { return partproto.Manifest{ID: "fake"} }

func (f fakePart) Open(ctx context.Context, req partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
	return partproto.Batch(f.Describe(), func(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error {
		fc := fakeCall{With: c.Req.With, Env: c.Req.Env, Stdout: c.Req.Stdout, Stderr: c.Req.Stderr}
		for _, it := range in {
			fc.Input = append(fc.Input, it.Data)
		}
		res, err := f(ctx, fc)
		for _, it := range res.Items {
			if eerr := c.Emit(it); eerr != nil {
				return eerr
			}
		}
		return err
	}).Open(ctx, req, out)
}

func realParts(clk clock.Clock) reg {
	return reg{"sh": sh.New(clk), "stdout": stdout.New()}
}

func needJQ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed")
	}
}

// compile builds a Graph from a diagram (t.mmd) and its spec file (t.lua).
// The pipeline is named "t", after the diagram file.
func compile(t testing.TB, parts reg, mmd, lua string) *pipeline.Graph {
	t.Helper()
	d, err := mermaid.Parse("t.mmd", []byte(mmd))
	if err != nil {
		t.Fatalf("parse: %v", errs.Human(err))
	}
	sf, err := luaapi.Load(t.Context(), "t.lua", []byte(lua))
	if err != nil {
		t.Fatalf("load: %v", errs.Human(err))
	}
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	g, err := pipeline.CompileMermaid(pipeline.Mermaid{
		DiagramPath: "t.mmd", DiagramSrc: []byte(mmd), Diagram: d, Spec: sf, SpecSrc: []byte(lua),
	}, env, parts)
	if err != nil {
		t.Fatalf("compile: %v", errs.Human(err))
	}
	return g
}

type event struct {
	Seq  int             `json:"seq"`
	TS   string          `json:"ts"`
	Type string          `json:"type"`
	NR   string          `json:"nr"`
	Data json.RawMessage `json:"data"`
}

func readEvents(t *testing.T, dir string) []event {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var evs []event
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatalf("event line %q: %v", l, err)
		}
		if len(e.Data) == 0 || e.Data[0] != '{' {
			t.Fatalf("event %s data is not an object: %s", e.Type, e.Data)
		}
		evs = append(evs, e)
	}
	return evs
}

func types(evs []event) string {
	var ts []string
	for _, e := range evs {
		ts = append(ts, e.Type)
	}
	return strings.Join(ts, ",")
}

func dataOf(t *testing.T, e event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func lastEvent(t *testing.T, evs []event, typ string) map[string]any {
	t.Helper()
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == typ {
			return dataOf(t, evs[i])
		}
	}
	t.Fatalf("no %s event", typ)
	return nil
}

func errCode(t *testing.T, err error) string {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *errs.Error", err)
	}
	return e.Code
}

func opts(t *testing.T, parts reg, clk clock.Clock) engine.Options {
	t.Helper()
	return engine.Options{Parts: parts, Clock: clk, StoreRoot: t.TempDir()}
}

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// runEngine runs the engine and then checks what must hold after every
// run, whatever its outcome: every slot is back, and replaying the events
// the run wrote gives the state the engine itself ended with.
func runEngine(t *testing.T, ctx context.Context, g *pipeline.Graph, o engine.Options) engine.Result {
	t.Helper()
	if o.Sched == nil {
		o.Sched = engine.NewScheduler()
	}
	// OnEvent sees every logged event once, in log order (the live diagram).
	var seen []uint64
	var seenMu sync.Mutex
	user := o.OnEvent
	o.OnEvent = func(e coreevent.Event) {
		seenMu.Lock()
		seen = append(seen, e.Seq)
		seenMu.Unlock()
		if user != nil {
			user(e)
		}
	}
	res := engine.Run(ctx, g, o)
	if err := o.Sched.AssertDrained(); err != nil {
		t.Error(err)
	}
	if res.Dir == "" {
		return res
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	seenMu.Lock()
	if n := bytes.Count(bytes.TrimSpace(b), []byte("\n")) + 1; len(seen) != n || !slices.IsSorted(seen) || len(slices.Compact(slices.Clone(seen))) != n {
		t.Errorf("OnEvent saw seqs %v; the log has %d events", seen, n)
	}
	seenMu.Unlock()
	replayed, err := fold.Replay(bytes.SplitSeq(bytes.TrimSpace(b), []byte("\n")))
	if err != nil {
		t.Errorf("replay: %v", err)
	}
	if live := res.Folded(); !reflect.DeepEqual(normalizeRun(replayed), normalizeRun(live)) {
		t.Errorf("replay differs from the live state:\nreplay %+v\nlive   %+v", replayed, live)
	}
	if res.State != replayed.State {
		t.Errorf("result state %q, log says %q", res.State, replayed.State)
	}
	// Seq is gapless and every node-run is created before it starts and
	// started (or still queued) before it finishes: fold accepted the log.
	return res
}

// normalizeRun drops what a JSON round trip changes in form but not in
// meaning: error objects (their cause is `any`) and nil versus empty maps.
func normalizeRun(r fold.Run) fold.Run {
	r.Error = nil
	nrs := make(map[string]fold.NodeRun, len(r.NodeRuns))
	for id, nr := range r.NodeRuns {
		nr.Error = nil
		if len(nr.ItemsOut) == 0 {
			nr.ItemsOut = nil
		}
		nrs[id] = nr
	}
	r.NodeRuns = nrs
	if len(r.Expanded) == 0 {
		r.Expanded = nil
	}
	return r
}

func TestRunLinear(t *testing.T) {
	needJQ(t)
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    a --> b
`, `return {
  pipeline = { outputs = { n = "${{ nodes.b.item.n }}" } },
  nodes = {
    a = { uses = "sh", with = { run = "echo '{\"n\":1}'" } },
    b = { uses = "sh", with = { run = "jq -c '{n: (.n+1)}'" } },
  },
}
`)
	o := opts(t, parts, clk)
	var prog bytes.Buffer
	o.Progress = &prog
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil || res.State != core.StateDone {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	if res.Outputs["n"] != int64(2) {
		t.Fatalf("outputs = %#v", res.Outputs)
	}
	evs := readEvents(t, res.Dir)
	const one = "NodeExpanded,NodeRunCreated,NodeRunStarted,NodeRunFinished"
	want := "RunCreated," + one + "," + one + ",RunFinished"
	if got := types(evs); got != want {
		t.Fatalf("events = %s", got)
	}
	rc := dataOf(t, evs[0])
	if rc["log_v"] != float64(1) || rc["run"] != string(res.RunID) || rc["pipeline"] != "t" || rc["local"] != true {
		t.Fatalf("RunCreated data = %v", rc)
	}
	if _, ok := rc["bundle_hash"]; !ok {
		t.Fatalf("RunCreated lacks bundle_hash: %v", rc)
	}
	if evs[2].NR != "a@1" || dataOf(t, evs[2])["part"] != "sh" || dataOf(t, evs[2])["node"] != "a" || dataOf(t, evs[2])["mode"] != "batch" {
		t.Fatalf("NodeRunCreated = %+v", evs[2])
	}
	if evs[3].NR != "a@1" || evs[3].Type != "NodeRunStarted" {
		t.Fatalf("NodeRunStarted = %+v", evs[3])
	}
	nf := dataOf(t, evs[4])
	if nf["state"] != "done" || itemsOut(nf, "out") != 1 || nf["exit_code"] != float64(0) {
		t.Fatalf("NodeRunFinished = %v", nf)
	}
	if _, ok := nf["duration_ms"]; !ok {
		t.Fatalf("NodeRunFinished lacks duration_ms: %v", nf)
	}
	if rf := dataOf(t, evs[9]); rf["state"] != "done" {
		t.Fatalf("RunFinished = %v", rf)
	}

	// items/<nr>/out.jsonl carries ItemMeta.
	b, err := os.ReadFile(filepath.Join(res.Dir, "items", "b@1", "out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var it core.Item
	if err := json.Unmarshal(bytes.TrimSpace(b), &it); err != nil {
		t.Fatal(err)
	}
	if string(it.Data) != `{"n":2}` || it.Meta.ID != "b@1/out/0" || it.Meta.Run != res.RunID ||
		it.Meta.Node != "b" || it.Meta.Port != "out" || it.Meta.Index != 0 || !it.Meta.TS.Equal(clk.Now()) {
		t.Fatalf("item = %+v", it)
	}

	// run.json and inputs.json exist.
	var rec map[string]any
	rb, err := os.ReadFile(filepath.Join(res.Dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rb, &rec); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"run", "pipeline", "state", "outputs", "started_at", "finished_at"} {
		if _, ok := rec[k]; !ok {
			t.Errorf("run.json lacks %q: %v", k, rec)
		}
	}
	if rec["state"] != "done" || rec["pipeline"] != "t" {
		t.Errorf("run.json = %v", rec)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "inputs.json")); err != nil {
		t.Error(err)
	}
	lines := strings.Split(strings.TrimSpace(prog.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "≋ t ") ||
		!strings.HasPrefix(lines[1], "  ✓ a 1 items ") || !strings.HasPrefix(lines[2], "  ✓ b 1 items ") {
		t.Fatalf("progress = %q", prog.String())
	}
}

func TestRunStdinFirstSourceOnly(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    one
    two
    done([done])
    one --> done
    two --> done
`, `return {
  pipeline = { outputs = { one = "${{ nodes.one.item }}", two = "${{ nodes.two.item }}" } },
  nodes = {
    one = { uses = "sh", with = { run = "cat | wc -l | tr -d ' '" } },
    two = { uses = "sh", with = { run = "cat | wc -l | tr -d ' '" } },
  },
}
`)
	o := opts(t, parts, clk)
	o.Stdin = []json.RawMessage{json.RawMessage(`1`), json.RawMessage(`2`)}
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if res.Outputs["one"] != int64(2) || res.Outputs["two"] != int64(0) {
		t.Fatalf("outputs = %#v", res.Outputs)
	}
}

// A diagram's start can feed a node that has other edges in: it reads the
// run's items and then its inputs.
func TestRunSourceAlsoReadsIn(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    a --> b
`, `return {
  pipeline = { outputs = { b = "${{ nodes.b.item }}" } },
  nodes = {
    a = { uses = "sh", with = { run = "echo 3" } },
    b = { uses = "sh", with = { run = "cat | wc -l | tr -d ' '" } },
  },
}
`)
	g.Nodes[1].Source = true // as start --> a, start --> b, a --> b compiles: both are sources
	o := opts(t, parts, clk)
	o.Stdin = []json.RawMessage{json.RawMessage(`1`), json.RawMessage(`2`)}
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if res.Outputs["b"] != int64(3) {
		t.Fatalf("outputs = %#v; want b to read 2 run items and 1 from a", res.Outputs)
	}
}

func TestRunFailureStops(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    a --> b
`, `return {
  nodes = {
    a = { uses = "sh", with = { run = "exit 1" } },
    b = { uses = "sh", with = { run = "echo ${{ nodes.a.item }}" } },
  },
}
`)
	o := opts(t, parts, clk)
	var prog bytes.Buffer
	o.Progress = &prog
	res := runEngine(t, context.Background(), g, o)
	if res.State != core.StateFailed || errCode(t, res.Err) != "M5201" {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	evs := readEvents(t, res.Dir)
	if got := types(evs); got != "RunCreated,NodeExpanded,NodeRunCreated,NodeRunStarted,NodeRunFinished,NodeRunSkipped,RunFinished" {
		t.Fatalf("events = %s", got)
	}
	// b never ran: it is recorded as skipped because its upstream failed.
	if sk := lastEvent(t, evs, "NodeRunSkipped"); sk["node"] != "b" || sk["reason"] != "upstream_failed" {
		t.Fatalf("NodeRunSkipped = %v", sk)
	}
	nf := lastEvent(t, evs, "NodeRunFinished")
	if nf["state"] != "failed" || nf["exit_code"] != float64(1) || len(nf["items_out"].(map[string]any)) != 0 {
		t.Fatalf("NodeRunFinished = %v", nf)
	}
	rf := lastEvent(t, evs, "RunFinished")
	if code, _ := rf["error"].(map[string]any)["code"].(string); rf["state"] != "failed" || code != "M5201" {
		t.Fatalf("RunFinished = %v", rf)
	}
	if !strings.Contains(prog.String(), "  ✗ a M5201\n") {
		t.Fatalf("progress = %q", prog.String())
	}
	rb, err := os.ReadFile(filepath.Join(res.Dir, "run.json"))
	if err != nil || !strings.Contains(string(rb), `"state":"failed"`) {
		t.Fatalf("run.json = %q err=%v", rb, err)
	}
}

func TestRunMissingInput(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  pipeline = { inputs = { who = { type = "string" } } },
  nodes = { a = { uses = "sh", with = { run = "echo '\"${{ inputs.who }}\"'" } } },
}
`)
	o := opts(t, parts, clk)
	res := runEngine(t, context.Background(), g, o)
	if errCode(t, res.Err) != "M1309" || !strings.Contains(res.Err.Error(), `input "who" is required`) {
		t.Fatalf("err = %v", res.Err)
	}
	if res.State != core.StateFailed || res.Dir != "" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(o.StoreRoot, "runs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("run store was created: %v", err)
	}
}

func TestRunInputDefault(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  pipeline = {
    inputs = { who = { type = "string", default = "world" } },
    outputs = { o = "${{ nodes.a.item }}" },
  },
  nodes = { a = { uses = "sh", with = { run = "echo '${{ json(inputs.who) }}'" } } },
}
`)
	res := runEngine(t, context.Background(), g, opts(t, parts, clk))
	if res.Err != nil || res.Outputs["o"] != "world" {
		t.Fatalf("res = %+v", res)
	}
}

func TestRunCancel(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    a --> b
`, `return {
  nodes = {
    a = { uses = "sh", with = { run = "sleep 308" } },
    b = { uses = "sh", with = { run = "echo ${{ nodes.a.item }}" } },
  },
}
`)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	time.AfterFunc(100*time.Millisecond, cancel)
	done := make(chan engine.Result, 1)
	go func() { done <- runEngine(t, ctx, g, opts(t, parts, clk)) }()
	var res engine.Result
	select {
	case res = <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("run did not stop within 6s of cancel")
	}
	if res.State != core.StateCancelled {
		t.Fatalf("state = %s err=%v", res.State, res.Err)
	}
	evs := readEvents(t, res.Dir)
	if got := types(evs); got != "RunCreated,NodeExpanded,NodeRunCreated,NodeRunStarted,NodeRunFinished,RunFinished" {
		t.Fatalf("events = %s", got)
	}
	if nf := lastEvent(t, evs, "NodeRunFinished"); nf["state"] != "cancelled" {
		t.Fatalf("NodeRunFinished = %v", nf)
	}
	if rf := lastEvent(t, evs, "RunFinished"); rf["state"] != "cancelled" {
		t.Fatalf("RunFinished = %v", rf)
	}
	rb, err := os.ReadFile(filepath.Join(res.Dir, "run.json"))
	if err != nil || !strings.Contains(string(rb), `"state":"cancelled"`) {
		t.Fatalf("run.json = %q err=%v", rb, err)
	}
}

// cancelOn is a progress writer that cancels the run when it sees marker:
// the actor writes progress in its own goroutine, so the cancel lands after
// that node's result is recorded and before the run finishes.
type cancelOn struct {
	marker string
	cancel context.CancelFunc
}

func (w cancelOn) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.marker) {
		w.cancel()
	}
	return len(p), nil
}

// A cancel that arrives once every node has finished does not turn a
// finished run into a cancelled one.
func TestRunCancelAfterLastNodeIsDone(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "sh", with = { run = "echo 1" } } },
}
`)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	o := opts(t, parts, clk)
	o.Progress = cancelOn{marker: "✓ a", cancel: cancel}
	res := runEngine(t, ctx, g, o)
	if res.State != core.StateDone || res.Err != nil {
		t.Fatalf("state = %s err = %v, want done", res.State, res.Err)
	}
}

func TestRunCancelIgnoresErrorText(t *testing.T) {
	clk := clock.Real{}
	parts := reg{"p": fakePart(func(ctx context.Context, _ fakeCall) (fakeResult, error) {
		<-ctx.Done()
		return fakeResult{}, errors.New("something unrelated")
	})}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "p" } },
}
`)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	time.AfterFunc(20*time.Millisecond, cancel)
	res := runEngine(t, ctx, g, opts(t, parts, clk))
	if res.State != core.StateCancelled {
		t.Fatalf("state = %s", res.State)
	}
}

func TestRunWithTemplating(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  pipeline = { inputs = { msg = { type = "string" } }, outputs = { o = "${{ nodes.a.item }}" } },
  nodes = { a = { uses = "sh", with = { run = "echo '${{ json(inputs.msg) }}'" } } },
}
`)
	o := opts(t, parts, clk)
	o.Inputs = map[string]any{"msg": "hi"}
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil || res.Outputs["o"] != "hi" {
		t.Fatalf("res = %+v", res)
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "items", "a@1", "out.jsonl"))
	if err != nil || !strings.Contains(string(b), `"data":"hi"`) {
		t.Fatalf("items = %q err=%v", b, err)
	}
	ib, err := os.ReadFile(filepath.Join(res.Dir, "inputs.json"))
	if err != nil || strings.TrimSpace(string(ib)) != `{"msg":"hi"}` {
		t.Fatalf("inputs.json = %q err=%v", ib, err)
	}
}

func TestRunWithTreeAndNumbers(t *testing.T) {
	clk := clock.Real{}
	var got map[string]any
	parts := reg{
		"emit": fakePart(func(_ context.Context, _ fakeCall) (fakeResult, error) {
			return fakeResult{Items: []json.RawMessage{json.RawMessage(`{"i":3,"f":1.5}`)}}, nil
		}),
		"see": fakePart(func(_ context.Context, c fakeCall) (fakeResult, error) {
			got = c.With
			return fakeResult{}, nil
		}),
	}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    e
    s
    e --> s
`, `return {
  pipeline = { inputs = { k = { type = "number" } } },
  nodes = {
    e = { uses = "emit" },
    s = {
      uses = "see",
      with = {
        sum = "${{ nodes.e.item.i + inputs.k }}",
        half = "${{ nodes.e.item.f * 2.0 }}",
        list = { "x ${{ nodes.e.item.i }}", 7, true },
        nested = { lit = "plain" },
      },
    },
  },
}
`)
	o := opts(t, parts, clk)
	o.Inputs = map[string]any{"k": 2.0} // whole float64 must behave as int
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if got["sum"] != int64(5) || got["half"] != float64(3) {
		t.Fatalf("with = %#v", got)
	}
	l, _ := got["list"].([]any)
	if len(l) != 3 || l[0] != "x 3" || l[1] != int64(7) || l[2] != true {
		t.Fatalf("list = %#v", got["list"])
	}
	if n, _ := got["nested"].(map[string]any); n["lit"] != "plain" {
		t.Fatalf("nested = %#v", got["nested"])
	}
}

func TestRunEvalErrorFailsNode(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    bad
`, `return {
  nodes = { bad = { uses = "sh", with = { run = "echo ${{ 1 / 0 }}" } } },
}
`)
	res := runEngine(t, context.Background(), g, opts(t, parts, clk))
	if res.State != core.StateFailed || errCode(t, res.Err) != "M3101" || !strings.Contains(res.Err.Error(), `"bad"`) {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	if got := types(readEvents(t, res.Dir)); got != "RunCreated,NodeExpanded,NodeRunCreated,NodeRunStarted,NodeRunFinished,RunFinished" {
		t.Fatalf("events = %s", got)
	}
}

func TestRunUnknownPart(t *testing.T) {
	clk := clock.Real{}
	full := reg{"sh": sh.New(clk)}
	g := compile(t, full, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "sh", with = { run = "x" } } },
}
`)
	o := opts(t, reg{}, clk) // runtime registry lacks sh
	res := runEngine(t, context.Background(), g, o)
	if res.State != core.StateFailed || errCode(t, res.Err) != "M5101" {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
}

func TestRunStdoutNodeAndPlainError(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	parts["boom"] = fakePart(func(_ context.Context, c fakeCall) (fakeResult, error) {
		return fakeResult{}, errors.New("plain go error")
	})
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    show
    a --> show
`, `return {
  nodes = { a = { uses = "sh", with = { run = "echo '{\"x\":1}'" } }, show = { uses = "stdout" } },
}
`)
	o := opts(t, parts, clk)
	var out bytes.Buffer
	o.Out = &out
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil || out.String() != "{\"x\":1}\n" {
		t.Fatalf("err=%v out=%q", res.Err, out.String())
	}

	g2 := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "boom" } },
}
`)
	res = runEngine(t, context.Background(), g2, opts(t, parts, clk))
	if errCode(t, res.Err) != "M5201" || !strings.Contains(errs.Human(res.Err), "caused by: plain go error") {
		t.Fatalf("err = %v", res.Err)
	}
}

func TestRunStepEnvAndLogs(t *testing.T) {
	clk := clock.Real{}
	t.Setenv("SECRET_X", "leak")
	var env []string
	parts := reg{"p": fakePart(func(_ context.Context, c fakeCall) (fakeResult, error) {
		env = c.Env
		_, _ = c.Stdout.Write([]byte("out-line\n"))
		_, _ = c.Stderr.Write([]byte("err-line\n"))
		return fakeResult{}, nil
	})}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "p" } },
}
`)
	res := runEngine(t, context.Background(), g, opts(t, parts, clk))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "SECRET_X") || !strings.Contains(joined, "MILL_RUN_ID="+string(res.RunID)) ||
		!strings.Contains(joined, "MILL_NODE_ID=a") {
		t.Fatalf("env = %v", env)
	}
	for name, want := range map[string]string{"a@1.out.log": "out-line\n", "a@1.err.log": "err-line\n"} {
		b, err := os.ReadFile(filepath.Join(res.Dir, "logs", name))
		if err != nil || string(b) != want {
			t.Fatalf("%s = %q err=%v", name, b, err)
		}
	}
}

// itemsOut reads one port's count from a NodeRunFinished event's items_out.
func itemsOut(ev map[string]any, port string) float64 {
	m, _ := ev["items_out"].(map[string]any)
	n, _ := m[port].(float64)
	return n
}

// evenPart routes each item to "even" or "odd" by with.n evaluated per item.
func evenPart(calls *int) partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "even", Out: []string{"even", "odd"}, PerItem: []string{"n"}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			*calls++
			v, err := c.Req.Host.Expr.Eval("n", it)
			if err != nil {
				return err
			}
			port := "odd"
			if n, _ := v.(int64); n%2 == 0 {
				port = "even"
			}
			return c.EmitItem(port, it)
		})
}

func emitPart(data ...string) partproto.Part {
	return fakePart(func(context.Context, fakeCall) (fakeResult, error) {
		var res fakeResult
		for _, d := range data {
			res.Items = append(res.Items, json.RawMessage(d))
		}
		return res, nil
	})
}

const portsMMD = `%% mill: 1
flowchart TD
    src
    split{split}
    evens
    odds
    all
    src --> split
    split -->|even| evens
    split -->|odd| odds
    split -->|even| all
    split -->|odd| all
`

const portsLua = `return {
  pipeline = { outputs = { first = "${{ nodes.split.item.n }}" } },
  nodes = {
    src = { uses = "emit" },
    split = { uses = "even", with = { n = "${{ item.n }}" } },
    evens = { uses = "see" },
    odds = { uses = "see" },
    all = { uses = "see", with = { count = "${{ size(nodes.split.items) }}" } },
  },
}
`

func TestEngine_PortsAndPerItemFields(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	calls := 0
	var mu sync.Mutex // the three "see" nodes run at the same time
	seen := map[string][]string{}
	var counts []any
	parts := reg{
		"emit": emitPart(`{"n":1}`, `{"n":2}`, `{"n":3}`),
		"even": evenPart(&calls),
		"see": fakePart(func(_ context.Context, c fakeCall) (fakeResult, error) {
			key := ""
			for _, it := range c.Input {
				key += string(it)
			}
			mu.Lock()
			defer mu.Unlock()
			seen[key] = nil
			if n, ok := c.With["count"]; ok {
				counts = append(counts, n)
			}
			return fakeResult{}, nil
		}),
	}
	g := compile(t, parts, portsMMD, portsLua)
	var prog bytes.Buffer
	o := opts(t, parts, clk)
	o.Progress = &prog
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	if calls != 3 {
		t.Errorf("per-item function ran %d times, want 3", calls)
	}
	// An edge labeled even gets only that port; edges from both ports get
	// each port's items, in edge order.
	for _, want := range []string{`{"n":2}`, `{"n":1}{"n":3}`, `{"n":2}{"n":1}{"n":3}`} {
		if _, ok := seen[want]; !ok {
			t.Errorf("no node saw input %s; saw %v", want, seen)
		}
	}
	// nodes.x.items is every port's items; nodes.x.item the first emitted.
	if len(counts) != 1 || counts[0] != int64(3) {
		t.Errorf("size(nodes.split.items) = %v, want 3", counts)
	}
	if res.Outputs["first"] != int64(1) {
		t.Errorf("outputs.first = %v", res.Outputs["first"])
	}
	if !strings.Contains(prog.String(), "  ✓ split even 1 · odd 2 ") {
		t.Errorf("progress:\n%s", prog.String())
	}

	// Items are stored per port, with lineage back to the inputs.
	b, err := os.ReadFile(filepath.Join(res.Dir, "items", "split@1", "odd.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		t.Fatalf("odd.jsonl has %d lines:\n%s", len(lines), b)
	}
	var it core.Item
	if err := json.Unmarshal([]byte(lines[1]), &it); err != nil {
		t.Fatal(err)
	}
	if it.Meta.ID != "split@1/odd/1" || it.Meta.Port != "odd" || it.Meta.Index != 1 || len(it.Meta.Parents) != 3 || it.Meta.Parents[0] != "src@1/out/0" {
		t.Errorf("meta = %+v", it.Meta)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "items", "split@1", "even.jsonl")); err != nil {
		t.Errorf("even.jsonl: %v", err)
	}
}

// A per-item field is not evaluated when the node opens: with no items, an
// expression over `item` never runs and cannot fail.
func TestEngine_PerItemFieldSkippedAtOpen(t *testing.T) {
	calls := 0
	parts := reg{"emit": emitPart(), "even": evenPart(&calls), "see": emitPart()}
	g := compile(t, parts, portsMMD, portsLua)
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	// outputs.first reads nodes.split.item of zero items: that fails, the node does not.
	nf := lastNodeFinished(t, res.Dir, "split@1")
	if calls != 0 || nf["state"] != "done" {
		t.Fatalf("calls %d, split finished %v (run err: %v)", calls, nf, res.Err)
	}
}

func TestEngine_WorkspaceCarriedFromParents(t *testing.T) {
	ws := &core.WorkspaceRef{ID: "w1", Kind: "git", Path: "/tmp/w1"}
	parts := reg{
		"mk": partproto.Batch(partproto.Manifest{ID: "mk"}, func(_ context.Context, c *partproto.NodeCtx, _ []core.Item) error {
			return c.Out.Item("out", core.Item{Data: json.RawMessage(`1`), WS: ws})
		}),
		"plain": emitPart(`2`),
	}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    a --> b
`, `return {
  nodes = { a = { uses = "mk" }, b = { uses = "plain" } },
}
`)
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "items", "b@1", "out.jsonl"))
	if err != nil || !strings.Contains(string(b), `"ws":{"id":"w1"`) {
		t.Errorf("b's item did not inherit the workspace: %s (%v)", b, err)
	}
}

// lastNodeFinished returns the data of the event that ended nr:
// NodeRunFinished, or NodeRunSkipped with state "skipped" added.
func lastNodeFinished(t *testing.T, dir, nr string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var ev struct {
			Type string         `json:"type"`
			NR   string         `json:"nr"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "NodeRunFinished" && ev.NR == nr {
			out = ev.Data
		}
		if ev.Type == "NodeRunSkipped" && ev.NR == nr {
			out = ev.Data
			out["state"] = "skipped"
		}
	}
	if out == nil {
		t.Fatalf("no NodeRunFinished for %s", nr)
	}
	return out
}

// A node whose only input is a branch that got no items is skipped, and so
// is what reads from it. A plain part that emits nothing skips no one.
func TestEngine_SkipsBranchNotTaken(t *testing.T) {
	calls := 0
	var mu sync.Mutex
	ran := map[string]bool{}
	see := func(name string) partproto.Part {
		return fakePart(func(context.Context, fakeCall) (fakeResult, error) {
			mu.Lock()
			defer mu.Unlock()
			ran[name] = true
			return fakeResult{}, nil
		})
	}
	parts := reg{
		"emit": emitPart(`{"n":2}`), "even": evenPart(&calls),
		"a": see("a"), "b": see("b"), "c": see("c"), "d": see("d"), "e": see("e"),
	}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    src
    split{split}
    taken
    not-taken
    after
    mixed
    after-empty
    src --> split
    split -->|even| taken
    split -->|odd| not-taken
    not-taken --> after
    split -->|odd| mixed
    split -->|even| mixed
    taken --> after-empty
`, `return {
  nodes = {
    src = { uses = "emit" },
    split = { uses = "even", with = { n = "${{ item.n }}" } },
    taken = { uses = "a" },
    ["not-taken"] = { uses = "b" },
    after = { uses = "c" },
    mixed = { uses = "d" },
    ["after-empty"] = { uses = "e" },
  },
}
`)
	var prog bytes.Buffer
	o := opts(t, parts, clock.Real{})
	o.Progress = &prog
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil || res.State != core.StateDone {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	// "taken" emits nothing, but it is a plain part: after-empty still runs.
	want := map[string]bool{"a": true, "d": true, "e": true}
	if fmt.Sprint(ran) != fmt.Sprint(want) {
		t.Errorf("ran %v, want %v", ran, want)
	}
	if nf := lastNodeFinished(t, res.Dir, "not-taken@1"); nf["state"] != "skipped" || nf["reason"] != "branch_not_taken" {
		t.Errorf("not-taken: %v", nf)
	}
	if nf := lastNodeFinished(t, res.Dir, "after@1"); nf["state"] != "skipped" || nf["reason"] != "upstream_skipped" {
		t.Errorf("after: %v", nf)
	}
	if !strings.Contains(prog.String(), "  – not-taken skipped (branch not taken)\n") {
		t.Errorf("progress:\n%s", prog.String())
	}
}

// A value for a string input stays the text that was typed, also when it
// reads as JSON.
func TestRunStringInputKeepsText(t *testing.T) {
	var got map[string]any
	parts := reg{"see": fakePart(func(_ context.Context, c fakeCall) (fakeResult, error) { got = c.With; return fakeResult{}, nil })}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    x
`, `return {
  pipeline = {
    inputs = {
      a = { type = "string" },
      b = { type = "string" },
      c = { type = "string" },
      n = { type = "number" },
    },
  },
  nodes = {
    x = {
      uses = "see",
      with = { a = "${{ inputs.a }}", b = "${{ inputs.b }}", c = "${{ inputs.c }}", n = "${{ inputs.n }}" },
    },
  },
}
`)
	o := opts(t, parts, clock.Real{})
	o.Inputs = map[string]any{"a": true, "b": json.Number("1.50"), "c": map[string]any{"k": json.Number("1")}, "n": json.Number("2")}
	if res := runEngine(t, context.Background(), g, o); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got["a"] != "true" || got["b"] != "1.50" || got["c"] != `{"k":1}` || got["n"] != int64(2) {
		t.Errorf("with = %#v", got)
	}
}

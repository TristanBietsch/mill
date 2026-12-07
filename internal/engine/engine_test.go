package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/sh"
	"github.com/TristanBietsch/mill/internal/parts/builtin/stdout"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

// reg is a test PartSource and pipeline.PartSet.
type reg map[string]partproto.Part

func (r reg) Lookup(id string) (partproto.Part, bool) { p, ok := r[id]; return p, ok }
func (r reg) Known(id string) bool                    { _, ok := r[id]; return ok }

// fakePart is a Part defined by a function.
type fakePart func(ctx context.Context, c partproto.Call) (partproto.Result, error)

func (f fakePart) Run(ctx context.Context, c partproto.Call) (partproto.Result, error) {
	return f(ctx, c)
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

func compile(t *testing.T, parts reg, src string) *pipeline.Graph {
	t.Helper()
	spec, err := pipeline.Parse("t.mill.yaml", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	g, err := pipeline.Compile(spec, env, parts)
	if err != nil {
		t.Fatalf("compile: %v", err)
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

func TestRunLinear(t *testing.T) {
	needJQ(t)
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	parts := realParts(clk)
	g := compile(t, parts, `mill: 1
name: lin
nodes:
  a:
    uses: sh
    with: {run: "echo '{\"n\":1}'"}
  b:
    uses: sh
    in: [a]
    with: {run: "jq -c '{n: (.n+1)}'"}
outputs:
  n: ${{ nodes.b.item.n }}
`)
	o := opts(t, parts, clk)
	var prog bytes.Buffer
	o.Progress = &prog
	res := engine.Run(context.Background(), g, o)
	if res.Err != nil || res.State != core.StateDone {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	if res.Outputs["n"] != int64(2) {
		t.Fatalf("outputs = %#v", res.Outputs)
	}
	evs := readEvents(t, res.Dir)
	want := "RunCreated,NodeRunStarted,NodeRunFinished,NodeRunStarted,NodeRunFinished,RunFinished"
	if got := types(evs); got != want {
		t.Fatalf("events = %s", got)
	}
	rc := dataOf(t, evs[0])
	if rc["log_v"] != float64(1) || rc["run"] != string(res.RunID) || rc["pipeline"] != "lin" || rc["local"] != true {
		t.Fatalf("RunCreated data = %v", rc)
	}
	if _, ok := rc["bundle_hash"]; !ok {
		t.Fatalf("RunCreated lacks bundle_hash: %v", rc)
	}
	if evs[1].NR != "a@1" || dataOf(t, evs[1])["part"] != "sh" || dataOf(t, evs[1])["node"] != "a" {
		t.Fatalf("NodeRunStarted = %+v", evs[1])
	}
	nf := dataOf(t, evs[2])
	if nf["state"] != "done" || nf["items_out"] != float64(1) || nf["exit_code"] != float64(0) {
		t.Fatalf("NodeRunFinished = %v", nf)
	}
	if _, ok := nf["duration_ms"]; !ok {
		t.Fatalf("NodeRunFinished lacks duration_ms: %v", nf)
	}
	if rf := dataOf(t, evs[5]); rf["state"] != "done" {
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
	if rec["state"] != "done" || rec["pipeline"] != "lin" {
		t.Errorf("run.json = %v", rec)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "inputs.json")); err != nil {
		t.Error(err)
	}
	lines := strings.Split(strings.TrimSpace(prog.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "≋ lin ") ||
		!strings.HasPrefix(lines[1], "  ✓ a 1 items ") || !strings.HasPrefix(lines[2], "  ✓ b 1 items ") {
		t.Fatalf("progress = %q", prog.String())
	}
}

func TestRunStdinFirstSourceOnly(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `mill: 1
name: two
nodes:
  one:
    uses: sh
    with: {run: "cat | wc -l | tr -d ' '"}
  two:
    uses: sh
    with: {run: "cat | wc -l | tr -d ' '"}
outputs:
  one: ${{ nodes.one.item }}
  two: ${{ nodes.two.item }}
`)
	o := opts(t, parts, clk)
	o.Stdin = []json.RawMessage{json.RawMessage(`1`), json.RawMessage(`2`)}
	res := engine.Run(context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if res.Outputs["one"] != int64(2) || res.Outputs["two"] != int64(0) {
		t.Fatalf("outputs = %#v", res.Outputs)
	}
}

func TestRunFailureStops(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `mill: 1
name: fail
nodes:
  a:
    uses: sh
    with: {run: "exit 1"}
  b:
    uses: sh
    with: {run: "echo ${{ nodes.a.item }}"}
`)
	o := opts(t, parts, clk)
	var prog bytes.Buffer
	o.Progress = &prog
	res := engine.Run(context.Background(), g, o)
	if res.State != core.StateFailed || errCode(t, res.Err) != "M5201" {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	evs := readEvents(t, res.Dir)
	if got := types(evs); got != "RunCreated,NodeRunStarted,NodeRunFinished,RunFinished" {
		t.Fatalf("events = %s", got)
	}
	for _, e := range evs {
		if e.NR == "b@1" {
			t.Fatalf("event for b: %+v", e)
		}
	}
	nf := lastEvent(t, evs, "NodeRunFinished")
	if nf["state"] != "failed" || nf["exit_code"] != float64(1) || nf["items_out"] != float64(0) {
		t.Fatalf("NodeRunFinished = %v", nf)
	}
	rf := lastEvent(t, evs, "RunFinished")
	if rf["state"] != "failed" || rf["reason"] == nil {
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
	g := compile(t, parts, `mill: 1
name: need
inputs:
  who: {type: string}
nodes:
  a:
    uses: sh
    with: {run: "echo '\"${{ inputs.who }}\"'"}
`)
	o := opts(t, parts, clk)
	res := engine.Run(context.Background(), g, o)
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
	g := compile(t, parts, `mill: 1
name: dflt
inputs:
  who: {type: string, default: world}
nodes:
  a:
    uses: sh
    with: {run: "echo '${{ json(inputs.who) }}'"}
outputs:
  o: ${{ nodes.a.item }}
`)
	res := engine.Run(context.Background(), g, opts(t, parts, clk))
	if res.Err != nil || res.Outputs["o"] != "world" {
		t.Fatalf("res = %+v", res)
	}
}

func TestRunCancel(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `mill: 1
name: slow
nodes:
  a:
    uses: sh
    with: {run: "sleep 308"}
  b:
    uses: sh
    with: {run: "echo ${{ nodes.a.item }}"}
`)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	time.AfterFunc(100*time.Millisecond, cancel)
	done := make(chan engine.Result, 1)
	go func() { done <- engine.Run(ctx, g, opts(t, parts, clk)) }()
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
	if got := types(evs); got != "RunCreated,NodeRunStarted,NodeRunFinished,RunFinished" {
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

func TestRunCancelIgnoresErrorText(t *testing.T) {
	clk := clock.Real{}
	parts := reg{"p": fakePart(func(ctx context.Context, _ partproto.Call) (partproto.Result, error) {
		<-ctx.Done()
		return partproto.Result{}, errors.New("something unrelated")
	})}
	g := compile(t, parts, "mill: 1\nname: c\nnodes:\n  a: {uses: p}\n")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	time.AfterFunc(20*time.Millisecond, cancel)
	res := engine.Run(ctx, g, opts(t, parts, clk))
	if res.State != core.StateCancelled {
		t.Fatalf("state = %s", res.State)
	}
}

func TestRunWithTemplating(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	g := compile(t, parts, `mill: 1
name: tpl
inputs:
  msg: {type: string}
nodes:
  a:
    uses: sh
    with:
      run: "echo '${{ json(inputs.msg) }}'"
outputs:
  o: ${{ nodes.a.item }}
`)
	o := opts(t, parts, clk)
	o.Inputs = map[string]any{"msg": "hi"}
	res := engine.Run(context.Background(), g, o)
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
		"emit": fakePart(func(_ context.Context, _ partproto.Call) (partproto.Result, error) {
			return partproto.Result{Items: []json.RawMessage{json.RawMessage(`{"i":3,"f":1.5}`)}}, nil
		}),
		"see": fakePart(func(_ context.Context, c partproto.Call) (partproto.Result, error) {
			got = c.With
			return partproto.Result{}, nil
		}),
	}
	g := compile(t, parts, `mill: 1
name: tree
inputs:
  k: {type: number}
nodes:
  e: {uses: emit}
  s:
    uses: see
    with:
      sum: ${{ nodes.e.item.i + inputs.k }}
      half: ${{ nodes.e.item.f * 2.0 }}
      list: ["x ${{ nodes.e.item.i }}", 7, true]
      nested: {lit: plain}
`)
	o := opts(t, parts, clk)
	o.Inputs = map[string]any{"k": 2.0} // whole float64 must behave as int
	res := engine.Run(context.Background(), g, o)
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
	g := compile(t, parts, `mill: 1
name: ev
nodes:
  bad:
    uses: sh
    with: {run: "echo ${{ 1 / 0 }}"}
`)
	res := engine.Run(context.Background(), g, opts(t, parts, clk))
	if res.State != core.StateFailed || errCode(t, res.Err) != "M3101" || !strings.Contains(res.Err.Error(), `"bad"`) {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
	if got := types(readEvents(t, res.Dir)); got != "RunCreated,NodeRunStarted,NodeRunFinished,RunFinished" {
		t.Fatalf("events = %s", got)
	}
}

func TestRunUnknownPart(t *testing.T) {
	clk := clock.Real{}
	full := reg{"sh": sh.New(clk)}
	g := compile(t, full, "mill: 1\nname: u\nnodes:\n  a: {uses: sh, with: {run: x}}\n")
	o := opts(t, reg{}, clk) // runtime registry lacks sh
	res := engine.Run(context.Background(), g, o)
	if res.State != core.StateFailed || errCode(t, res.Err) != "M5101" {
		t.Fatalf("state=%s err=%v", res.State, res.Err)
	}
}

func TestRunStdoutNodeAndPlainError(t *testing.T) {
	clk := clock.Real{}
	parts := realParts(clk)
	parts["boom"] = fakePart(func(_ context.Context, c partproto.Call) (partproto.Result, error) {
		return partproto.Result{}, errors.New("plain go error")
	})
	g := compile(t, parts, `mill: 1
name: so
nodes:
  a:
    uses: sh
    with: {run: "echo '{\"x\":1}'"}
  show:
    uses: stdout
    in: [a]
`)
	o := opts(t, parts, clk)
	var out bytes.Buffer
	o.Out = &out
	res := engine.Run(context.Background(), g, o)
	if res.Err != nil || out.String() != "{\"x\":1}\n" {
		t.Fatalf("err=%v out=%q", res.Err, out.String())
	}

	g2 := compile(t, parts, "mill: 1\nname: b\nnodes:\n  a: {uses: boom}\n")
	res = engine.Run(context.Background(), g2, opts(t, parts, clk))
	if errCode(t, res.Err) != "M5201" || !strings.Contains(res.Err.Error(), "plain go error") {
		t.Fatalf("err = %v", res.Err)
	}
}

func TestRunStepEnvAndLogs(t *testing.T) {
	clk := clock.Real{}
	t.Setenv("SECRET_X", "leak")
	var env []string
	parts := reg{"p": fakePart(func(_ context.Context, c partproto.Call) (partproto.Result, error) {
		env = c.Env
		_, _ = c.Stdout.Write([]byte("out-line\n"))
		_, _ = c.Stderr.Write([]byte("err-line\n"))
		return partproto.Result{}, nil
	})}
	g := compile(t, parts, "mill: 1\nname: e\nnodes:\n  a: {uses: p}\n")
	res := engine.Run(context.Background(), g, opts(t, parts, clk))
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

package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// seq emits n items {"n":0} … {"n":n-1}.
func seq(n int) partproto.Part {
	data := make([]string, n)
	for i := range data {
		data[i] = fmt.Sprintf(`{"n":%d}`, i)
	}
	return emitPart(data...)
}

// fn is a batch part that passes its `with` and input to f and emits what f
// returns.
func fn(f func(ctx context.Context, with map[string]any, in []json.RawMessage) ([]json.RawMessage, error)) partproto.Part {
	return fakePart(func(ctx context.Context, c fakeCall) (fakeResult, error) {
		out, err := f(ctx, c.With, c.Input)
		return fakeResult{Items: out}, err
	})
}

func raw(s ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(s))
	for i, x := range s {
		out[i] = json.RawMessage(x)
	}
	return out
}

// Two nodes that do not depend on each other run at the same time: each
// waits until the other has started.
func TestParallel_IndependentNodesOverlap(t *testing.T) {
	aStarted, bStarted := make(chan struct{}), make(chan struct{})
	wait := func(mine, other chan struct{}) partproto.Part {
		return fn(func(ctx context.Context, _ map[string]any, _ []json.RawMessage) ([]json.RawMessage, error) {
			close(mine)
			select {
			case <-other:
				return raw(`1`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(10 * time.Second):
				return nil, errors.New("the other node never started: nodes ran one after the other")
			}
		})
	}
	parts := reg{"a": wait(aStarted, bStarted), "b": wait(bStarted, aStarted), "join": emitPart(`"ok"`)}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
    b
    c
    a --> c
    b --> c
`, `return {
  nodes = { a = { uses = "a" }, b = { uses = "b" }, c = { uses = "join" } },
}
`)
	if res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{})); res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
}

const eachMMD = `%% mill: 1
flowchart TD
    src
    work
    sum
    src --> work
    work --> sum
`

// eachLua takes the concurrency of work.
const eachLua = `return {
  pipeline = { outputs = { got = "${{ nodes.work.items }}" } },
  nodes = {
    src = { uses = "src" },
    work = {
      uses = "work",
      mode = "each",
      concurrency = %d,
      with = { n = "${{ item.n }}", total = "${{ size(items) }}" },
    },
    sum = { uses = "sum" },
  },
}
`

// An each node runs once per item; its output is in input order whatever
// order the node-runs finish in.
func TestEach_OutputInInputOrder(t *testing.T) {
	release := make(chan struct{})
	var started atomic.Int32
	var mu sync.Mutex
	var finishOrder []int64
	parts := reg{
		"src": seq(3),
		"work": fn(func(ctx context.Context, with map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
			n := with["n"].(int64)
			if len(in) != 1 || with["total"] != int64(3) {
				return nil, fmt.Errorf("node-run %d got %d items, items size %v", n, len(in), with["total"])
			}
			if started.Add(1) == 3 {
				close(release) // all three are live at once
			}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			// Finish in reverse: item 0 last.
			time.Sleep(time.Duration(2-n) * 30 * time.Millisecond)
			mu.Lock()
			finishOrder = append(finishOrder, n)
			mu.Unlock()
			return raw(fmt.Sprintf(`{"did":%d}`, n)), nil
		}),
		"sum": fn(func(_ context.Context, _ map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
			return raw(fmt.Sprintf(`%d`, len(in))), nil
		}),
	}
	g := compile(t, parts, eachMMD, fmt.Sprintf(eachLua, 3))
	var prog bytes.Buffer
	o := opts(t, parts, clock.Real{})
	o.Progress = &prog
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	if fmt.Sprint(finishOrder) != "[2 1 0]" {
		t.Fatalf("node-runs finished in order %v; the test needs 2, 1, 0", finishOrder)
	}
	got, _ := json.Marshal(res.Outputs["got"])
	if string(got) != `[{"did":0},{"did":1},{"did":2}]` {
		t.Errorf("output order = %s, want input order", got)
	}
	if !strings.Contains(prog.String(), "  ✓ work ×3 3 items ") {
		t.Errorf("progress:\n%s", prog.String())
	}

	// One node-run per item, each with its own id, items and lineage.
	st := res.Folded()
	if st.Expanded["work"] != 3 || st.NodeRuns["work[1]@1"].Item != 1 || st.NodeRuns["work[1]@1"].State != core.StateDone {
		t.Errorf("folded: expanded %v, work[1]@1 %+v", st.Expanded, st.NodeRuns["work[1]@1"])
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "items", "work[2]@1", "out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var it core.Item
	if err := json.Unmarshal(bytes.TrimSpace(b), &it); err != nil {
		t.Fatal(err)
	}
	if it.Meta.ID != "work[2]@1/out/0" || len(it.Meta.Parents) != 1 || it.Meta.Parents[0] != "src@1/out/2" {
		t.Errorf("meta = %+v", it.Meta)
	}
}

func TestEach_ConcurrencyCap(t *testing.T) {
	var live, peak atomic.Int32
	parts := reg{
		"src": seq(6),
		"work": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
			n := live.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			live.Add(-1)
			return raw(`1`), nil
		}),
		"sum": emitPart(),
	}
	g := compile(t, parts, eachMMD, fmt.Sprintf(eachLua, 2))
	if res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{})); res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	if peak.Load() != 2 {
		t.Errorf("peak live node-runs = %d, want exactly the cap of 2", peak.Load())
	}
}

// An each node over no items is done at once with no node-runs, and what
// reads it still runs.
func TestEach_ZeroItems(t *testing.T) {
	ran := false
	parts := reg{
		"src": seq(0),
		"work": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
			return nil, errors.New("must not run")
		}),
		"sum": fn(func(_ context.Context, _ map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
			ran = len(in) == 0
			return nil, nil
		}),
	}
	g := compile(t, parts, eachMMD, fmt.Sprintf(eachLua, 2))
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.Err != nil || !ran {
		t.Fatalf("err %v, downstream ran %v", res.Err, ran)
	}
	if n, ok := res.Folded().Expanded["work"]; !ok || n != 0 {
		t.Errorf("expanded = %v: a zero-item each must still be in the log", res.Folded().Expanded)
	}
}

// Inside an each node-run, nodes.x.item is the item of x this node-run's
// item came from, also through a node in between.
func TestEach_LineageItem(t *testing.T) {
	var mu sync.Mutex
	got := map[string]bool{}
	parts := reg{
		"src": seq(3),
		"tag": partproto.Each(partproto.Manifest{ID: "tag"}, func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			return c.Emit(json.RawMessage(strings.Replace(string(it.Data), `"n"`, `"tagged"`, 1)))
		}),
		"work": fn(func(_ context.Context, with map[string]any, _ []json.RawMessage) ([]json.RawMessage, error) {
			mu.Lock()
			defer mu.Unlock()
			got[fmt.Sprintf("%v<-%v", with["mine"], with["origin"])] = true
			return nil, nil
		}),
	}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    src
    tag
    work
    src --> tag
    tag --> work
    src -.-> work
`, `return {
  nodes = {
    src = { uses = "src" },
    tag = { uses = "tag", mode = "each" },
    work = {
      uses = "work",
      mode = "each",
      with = { mine = "${{ item.tagged }}", origin = "${{ nodes.src.item.n }}" },
    },
  },
}
`)
	if res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{})); res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	for _, want := range []string{"0<-0", "1<-1", "2<-2"} {
		if !got[want] {
			t.Errorf("no node-run saw %s; saw %v", want, got)
		}
	}
}

func TestWhen(t *testing.T) {
	cases := []struct {
		name, when string
		items      int
		wantRan    bool
		wantCode   string
	}{
		{"true runs", "${{ size(items) > 0 }}", 2, true, ""},
		{"false skips", "${{ size(items) > 0 }}", 0, false, ""},
		{"reads other nodes", "${{ nodes.src.state == 'done' }}", 1, true, ""},
		{"not a bool fails", "${{ size(items) }}", 1, false, "M3101"},
		{"error fails", "${{ items[5].n > 0 }}", 1, false, "M3101"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ran, afterRan := false, false
			parts := reg{
				"src": seq(c.items),
				"gate": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
					ran = true
					return raw(`1`), nil
				}),
				"after": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
					afterRan = true
					return nil, nil
				}),
			}
			g := compile(t, parts, "%% mill: 1\nflowchart TD\n    src --> gate\n    gate --> after\n", `return {
  pipeline = { outputs = { v = "${{ nodes.gate.item }}" } },
  nodes = {
    src = { uses = "src" },
    gate = { uses = "gate", when = "`+c.when+`" },
    after = { uses = "after" },
  },
}
`)
			res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
			if ran != c.wantRan {
				t.Errorf("gate ran = %v, want %v", ran, c.wantRan)
			}
			if c.wantCode != "" {
				if res.State != core.StateFailed || errCode(t, res.Err) != c.wantCode {
					t.Fatalf("state %s err %v, want failed %s", res.State, res.Err, c.wantCode)
				}
				if nr := res.Folded().NodeRuns["gate@1"]; nr.State != core.StateFailed {
					t.Errorf("gate@1 = %+v", nr)
				}
				return
			}
			if res.Err != nil {
				t.Fatal(errs.Human(res.Err))
			}
			if !c.wantRan {
				// Skipped with its reason; what only reads it is skipped too;
				// an output that reads it is null, not an error.
				st := res.Folded()
				if st.NodeRuns["gate@1"].Reason != "when_false" || st.NodeRuns["after@1"].Reason != "upstream_skipped" || afterRan {
					t.Errorf("gate %+v, after %+v, after ran %v", st.NodeRuns["gate@1"], st.NodeRuns["after@1"], afterRan)
				}
				if v, ok := res.Outputs["v"]; !ok || v != nil {
					t.Errorf("outputs.v = %#v, want null", v)
				}
			}
		})
	}
}

// on_error decides what a failure means (spec §15.8).
func TestOnError(t *testing.T) {
	// beside has only a dotted edge in, so the start feeds it.
	const mmd = `%% mill: 1
flowchart TD
    start([start])
    src
    work
    after
    beside
    start --> src
    start --> beside
    src --> work
    work --> after
    after -.-> beside
`
	const lua = `return {
  pipeline = { outputs = { n = "${{ size(nodes.work.items) }}", state = "${{ nodes.work.state }}" } },
  nodes = {
    src = { uses = "src" },
    work = { uses = "work", mode = "each", on_error = "%s" },
    after = { uses = "after" },
    beside = { uses = "beside" },
  },
}
`
	for _, mode := range []string{"fail", "continue"} {
		t.Run(mode, func(t *testing.T) {
			var afterIn atomic.Int64
			afterIn.Store(-1)
			besideRan := false
			parts := reg{
				"src": seq(3),
				"work": fn(func(_ context.Context, _ map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
					if string(in[0]) == `{"n":1}` {
						return nil, errors.New("item 1 is bad")
					}
					return in, nil
				}),
				"after": fn(func(_ context.Context, _ map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
					afterIn.Store(int64(len(in)))
					return nil, nil
				}),
				"beside": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
					besideRan = true
					return nil, nil
				}),
			}
			g := compile(t, parts, mmd, fmt.Sprintf(lua, mode))
			var prog bytes.Buffer
			o := opts(t, parts, clock.Real{})
			o.Progress = &prog
			res := runEngine(t, context.Background(), g, o)
			st := res.Folded()
			if st.NodeRuns["work[1]@1"].State != core.StateFailed {
				t.Fatalf("work[1]@1 = %+v", st.NodeRuns["work[1]@1"])
			}
			if mode == "continue" {
				// The failed node-run is recorded; the node's other items
				// flow on and the run is done.
				if res.Err != nil || res.State != core.StateDone {
					t.Fatalf("state %s err %v", res.State, res.Err)
				}
				if afterIn.Load() != 2 || !besideRan || res.Outputs["n"] != int64(2) || res.Outputs["state"] != "failed" {
					t.Errorf("after got %d items, beside ran %v, outputs %v", afterIn.Load(), besideRan, res.Outputs)
				}
				if !strings.Contains(prog.String(), "  ! work M5201 (continuing) ×3 2 items") {
					t.Errorf("progress:\n%s", prog.String())
				}
				return
			}
			// fail: the run fails with that error; what depends on the node
			// is skipped with the reason, directly or through another node.
			if res.State != core.StateFailed || errCode(t, res.Err) != "M5201" {
				t.Fatalf("state %s err %v", res.State, res.Err)
			}
			if afterIn.Load() != -1 || besideRan {
				t.Errorf("after ran with %d items, beside ran %v", afterIn.Load(), besideRan)
			}
			for _, nr := range []string{"after@1", "beside@1"} {
				if got := st.NodeRuns[nr]; got.State != core.StateSkipped || got.Reason != "upstream_failed" {
					t.Errorf("%s = %+v", nr, got)
				}
			}
			// Outputs of a failed run are best effort.
			if res.Outputs["state"] != "failed" {
				t.Errorf("outputs = %v", res.Outputs)
			}
		})
	}
}

// The first failure cancels what is live at once: a sibling that would run
// for a minute is cancelled, and the run fails with the failure, not as
// cancelled.
func TestFailFast_CancelsSiblings(t *testing.T) {
	slowStarted := make(chan struct{})
	parts := reg{
		"slow": fn(func(ctx context.Context, _ map[string]any, _ []json.RawMessage) ([]json.RawMessage, error) {
			close(slowStarted)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Minute):
				return nil, errors.New("was never cancelled")
			}
		}),
		"bad": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
			<-slowStarted
			return nil, errors.New("boom")
		}),
		"never": emitPart(),
	}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    slow
    bad
    never
    done([done])
    slow --> never
    bad --> done
`, `return {
  nodes = { slow = { uses = "slow" }, bad = { uses = "bad" }, never = { uses = "never" } },
}
`)
	t0 := time.Now()
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if time.Since(t0) > 20*time.Second {
		t.Fatal("the slow sibling was not cancelled")
	}
	if res.State != core.StateFailed || errCode(t, res.Err) != "M5201" {
		t.Fatalf("state %s err %v, want failed M5201", res.State, res.Err)
	}
	st := res.Folded()
	if nr := st.NodeRuns["slow@1"]; nr.State != core.StateCancelled || nr.Reason != "fail_fast" {
		t.Errorf("slow@1 = %+v", nr)
	}
	if _, has := st.NodeRuns["never@1"]; has {
		t.Errorf("never@1 = %+v: it is downstream of a cancelled node, not of the failure, and has no event", st.NodeRuns["never@1"])
	}
}

// Cancel in the middle of an each node: live node-runs are cancelled,
// queued ones never start, the run is cancelled, nothing is left behind.
func TestCancel_MidEach(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var started atomic.Int32
	parts := reg{
		"src": seq(6),
		"work": fn(func(ctx context.Context, _ map[string]any, _ []json.RawMessage) ([]json.RawMessage, error) {
			if started.Add(1) == 2 {
				cancel()
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}),
		"sum": emitPart(),
	}
	g := compile(t, parts, eachMMD, fmt.Sprintf(eachLua, 2))
	res := runEngine(t, ctx, g, opts(t, parts, clock.Real{}))
	if res.State != core.StateCancelled || !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	st := res.Folded()
	cancelled := 0
	for id, nr := range st.NodeRuns {
		if strings.HasPrefix(id, "work[") {
			if nr.State != core.StateCancelled || nr.Reason != "cancelled" {
				t.Errorf("%s = %+v", id, nr)
			}
			cancelled++
		}
	}
	if cancelled != 6 || started.Load() != 2 {
		t.Errorf("%d node-runs cancelled, %d started; want 6 and 2", cancelled, started.Load())
	}
	if _, has := st.NodeRuns["sum@1"]; has {
		t.Error("sum ran or was recorded after a cancel")
	}
}

// A part that panics fails its node-run with M0001; the run survives to
// write its log.
func TestWorker_PanicIsInternal(t *testing.T) {
	parts := reg{"p": fn(func(context.Context, map[string]any, []json.RawMessage) ([]json.RawMessage, error) {
		panic("part bug")
	})}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    a
`, `return {
  nodes = { a = { uses = "p" } },
}
`)
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.State != core.StateFailed || errCode(t, res.Err) != "M0001" || !strings.Contains(errs.Human(res.Err), "panicked") {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
}

// Agent parts never run more at once than the agents pool allows, also
// across nodes.
func TestSched_AgentPool(t *testing.T) {
	var live, peak atomic.Int32
	agent := partproto.Batch(partproto.Manifest{ID: "agent", Flags: partproto.Flags{Agent: true}},
		func(context.Context, *partproto.NodeCtx, []core.Item) error {
			n := live.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			live.Add(-1)
			return nil
		})
	parts := reg{"src": seq(8), "agent": agent}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    src
    one
    two
    src --> one
    src --> two
`, `return {
  nodes = {
    src = { uses = "src" },
    one = { uses = "agent", mode = "each", concurrency = 8 },
    two = { uses = "agent", mode = "each", concurrency = 8 },
  },
}
`)
	if res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{})); res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	if peak.Load() != engine.DefaultMaxAgents {
		t.Errorf("peak live agents = %d, want the pool size %d", peak.Load(), engine.DefaultMaxAgents)
	}
}

// Many stdout node-runs at once: every line arrives whole.
func TestStdout_ConcurrentWritesAreWhole(t *testing.T) {
	parts := realParts(clock.Real{})
	parts["src"] = seq(40)
	g := compile(t, parts, `%% mill: 1
flowchart TD
    src
    show
    src --> show
`, `return {
  nodes = { src = { uses = "src" }, show = { uses = "stdout", mode = "each", concurrency = 16 } },
}
`)
	var out bytes.Buffer
	o := opts(t, parts, clock.Real{})
	o.Out = &out
	if res := runEngine(t, context.Background(), g, o); res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 40 {
		t.Fatalf("%d lines, want 40", len(lines))
	}
	for _, l := range lines {
		if !json.Valid([]byte(l)) {
			t.Fatalf("torn line %q", l)
		}
	}
}

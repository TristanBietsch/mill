package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// progress is a Progress writer that hands every line to the test, so a
// test knows the actor has scheduled a retry before it touches the fake
// clock. Its channel is large enough that the actor never blocks on it.
type progress chan string

func (p progress) Write(b []byte) (int, error) {
	p <- string(b)
	return len(b), nil
}

// retryLine waits for the next "↻" progress line, written when the actor
// has created the next attempt and its worker is about to wait out the delay.
func retryLine(t *testing.T, p progress) string {
	t.Helper()
	for {
		select {
		case l := <-p:
			if strings.Contains(l, "↻") {
				return l
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no retry was scheduled")
		}
	}
}

// waitBackoff waits for a retry to be scheduled and for its worker to be
// parked on the fake clock, and returns the progress line. No other timer
// can be pending then: an attempt's timeout timer is stopped before its
// outcome is reported, which is before the retry is scheduled.
func waitBackoff(t *testing.T, p progress, clk *clock.Fake) string {
	t.Helper()
	l := retryLine(t, p)
	clk.BlockUntil(1)
	return l
}

// part makes a batch part with the given flags.
func part(flags partproto.Flags, f func(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error) partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "fake", Flags: flags}, f)
}

// failing is a part that fails with err until it has been called `failures`
// times, then emits {"try":N}. calls counts every attempt.
func failing(flags partproto.Flags, failures int32, err error) (partproto.Part, *atomic.Int32) {
	var calls atomic.Int32
	return part(flags, func(_ context.Context, c *partproto.NodeCtx, _ []core.Item) error {
		if n := calls.Add(1); n <= failures {
			return err
		}
		return c.Emit(map[string]int32{"try": calls.Load()})
	}), &calls
}

func transient() *errs.Error { return errs.New("M5201", "boom").WithClass(errs.ClassTransient) }

func start(t *testing.T, ctx context.Context, parts reg, mmd, lua string, o engine.Options) <-chan engine.Result {
	t.Helper()
	g := compile(t, parts, mmd, lua) //nolint:contextcheck // compiling is not part of the run
	done := make(chan engine.Result, 1)
	go func() { done <- runEngine(t, ctx, g, o) }()
	return done
}

func await(t *testing.T, done <-chan engine.Result) engine.Result {
	t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish")
	}
	return engine.Result{}
}

func eventsOf(evs []event, typ string) []event {
	var out []event
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func finishedOf(t *testing.T, evs []event, nr string) map[string]any {
	t.Helper()
	for _, e := range eventsOf(evs, "NodeRunFinished") {
		if e.NR == nr {
			return dataOf(t, e)
		}
	}
	t.Fatalf("no NodeRunFinished for %s in %s", nr, types(evs))
	return nil
}

func errCodeOf(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

const buildMMD = "%% mill: 1\nflowchart TD\n    build\n"

const retryOnlyLua = `return {
  pipeline = { outputs = { n = "${{ nodes.build.item.try }}" } },
  nodes = { build = { uses = "p", retry = { max = 2, backoff = "fixed(10s)", on = { "class:transient" } } } },
}
`

func TestRetry_NewAttemptPerTry(t *testing.T) {
	clk := clock.NewFake(t0)
	p, calls := failing(partproto.Flags{}, 2, transient())
	parts := reg{"p": p}
	o := opts(t, parts, clk)
	prog := make(progress, 64)
	o.Progress = prog
	done := start(t, context.Background(), parts, buildMMD, retryOnlyLua, o)

	for attempt := int32(1); attempt <= 2; attempt++ {
		l := waitBackoff(t, prog, clk)
		want := fmt.Sprintf("↻ build@%d retry %d/3 in ", attempt+1, attempt+1)
		if !strings.Contains(l, want) || !strings.Contains(l, "(class:transient)") {
			t.Errorf("progress line %q, want it to contain %q and (class:transient)", l, want)
		}
		if got := calls.Load(); got != attempt {
			t.Errorf("part ran %d times before the delay passed, want %d", got, attempt)
		}
		clk.Advance(10 * time.Second)
	}
	res := await(t, done)

	if res.State != core.StateDone || res.Err != nil {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	if res.Outputs["n"] != int64(3) {
		t.Errorf("outputs = %#v, want n=3 (attempt 3's item)", res.Outputs)
	}
	run := res.Folded()
	for nr, want := range map[string]core.State{"build@1": core.StateFailed, "build@2": core.StateFailed, "build@3": core.StateDone} {
		if got := run.NodeRuns[nr]; got.State != want || got.Node != "build" {
			t.Errorf("%s = %+v, want state %s", nr, got, want)
		}
	}
	if len(run.NodeRuns) != 3 || run.NodeRuns["build@3"].Attempt != 3 || run.NodeRuns["build@2"].Of != 3 {
		t.Errorf("node-runs = %+v", run.NodeRuns)
	}
	evs := readEvents(t, res.Dir)
	rs := eventsOf(evs, "RetryScheduled")
	if len(rs) != 2 {
		t.Fatalf("RetryScheduled events: %s", types(evs))
	}
	for i, e := range rs {
		d := dataOf(t, e)
		attempt := float64(i + 2)
		ms := d["delay_ms"].(float64)
		if e.NR != fmt.Sprintf("build@%d", i+2) || d["attempt"] != attempt || d["of"] != float64(3) ||
			d["reason"] != "class:transient" || ms < 5000 || ms > 10000 {
			t.Errorf("RetryScheduled = %s %v", e.NR, d)
		}
		if _, err := time.Parse(time.RFC3339Nano, d["retry_at"].(string)); err != nil {
			t.Errorf("retry_at: %v", err)
		}
	}
	// The new attempt is created right before its RetryScheduled.
	for i, e := range evs {
		if e.Type == "RetryScheduled" && (i == 0 || evs[i-1].Type != "NodeRunCreated" || evs[i-1].NR != e.NR) {
			t.Errorf("RetryScheduled for %s does not follow its NodeRunCreated", e.NR)
		}
	}
	if d := dataOf(t, eventsOf(evs, "NodeRunCreated")[2]); d["attempt"] != float64(3) {
		t.Errorf("NodeRunCreated for build@3 = %v", d)
	}
}

func TestRetry_DefaultPolicyTable(t *testing.T) {
	idem := partproto.Flags{Idempotent: true}
	retryable := transient()
	retryable.Retryable = true
	tests := []struct {
		name    string
		flags   partproto.Flags
		err     error
		retry   string // extra Lua node field
		attempt int32  // attempts the part is expected to run
	}{
		{"transient and idempotent", idem, transient(), "", 3},
		{"transient, not idempotent, not retryable", partproto.Flags{}, transient(), "", 1},
		{"transient, not idempotent, retryable", partproto.Flags{}, retryable, "", 3},
		{"user class", idem, errs.New("M5201", "bad input"), "", 1},
		{"max 0 never retries", idem, transient(), ", retry = { max = 0 }", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clk := clock.NewFake(t0)
			p, calls := failing(tc.flags, 100, tc.err)
			parts := reg{"p": p}
			o := opts(t, parts, clk)
			prog := make(progress, 64)
			o.Progress = prog
			lua := "return { nodes = { build = { uses = \"p\"" + tc.retry + " } } }\n"
			done := start(t, context.Background(), parts, buildMMD, lua, o)
			for range tc.attempt - 1 {
				waitBackoff(t, prog, clk)
				clk.Advance(time.Minute)
			}
			res := await(t, done)
			if res.State != core.StateFailed {
				t.Errorf("state = %s, want failed", res.State)
			}
			if got := calls.Load(); got != tc.attempt {
				t.Errorf("part ran %d times, want %d", got, tc.attempt)
			}
		})
	}
}

func TestRetry_HonoursRetryAfter(t *testing.T) {
	clk := clock.NewFake(t0)
	limited := errs.New("M5201", "slow down").WithClass(errs.ClassRateLimited)
	limited.RetryAfter = 40 * time.Second
	p, calls := failing(partproto.Flags{}, 1, limited)
	parts := reg{"p": p}
	o := opts(t, parts, clk)
	prog := make(progress, 64)
	o.Progress = prog
	lua := `return { nodes = { build = { uses = "p", retry = { max = 1, backoff = "fixed(1s)", on = { "class:rate_limited" } } } } }`
	done := start(t, context.Background(), parts, buildMMD, lua, o)

	waitBackoff(t, prog, clk)
	clk.Advance(39 * time.Second)
	if clk.Pending() != 1 || calls.Load() != 1 {
		t.Errorf("after 39s: %d timers pending, %d calls; the wait must still be on", clk.Pending(), calls.Load())
	}
	clk.Advance(time.Second)
	res := await(t, done)
	if res.State != core.StateDone {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	rs := eventsOf(readEvents(t, res.Dir), "RetryScheduled")
	if len(rs) != 1 || dataOf(t, rs[0])["delay_ms"] != float64(40000) {
		t.Errorf("RetryScheduled = %v", rs)
	}
}

func TestRetry_ExhaustedFailsRun(t *testing.T) {
	clk := clock.NewFake(t0)
	p, calls := failing(partproto.Flags{}, 100, transient())
	parts := reg{"p": p}
	o := opts(t, parts, clk)
	prog := make(progress, 64)
	o.Progress = prog
	lua := `return { nodes = { build = { uses = "p", retry = { max = 1, backoff = "fixed(10s)", on = { "class:transient" } } } } }`
	done := start(t, context.Background(), parts, buildMMD, lua, o)

	waitBackoff(t, prog, clk)
	clk.Advance(10 * time.Second)
	res := await(t, done)

	if res.State != core.StateFailed || errCode(t, res.Err) != "M5201" {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	if calls.Load() != 2 {
		t.Errorf("attempts = %d, want 2", calls.Load())
	}
	run := res.Folded()
	if len(run.NodeRuns) != 2 || run.NodeRuns["build@2"].State != core.StateFailed {
		t.Errorf("node-runs = %+v", run.NodeRuns)
	}
	if rf := lastEvent(t, readEvents(t, res.Dir), "RunFinished"); errCodeOf(rf) != "M5201" {
		t.Errorf("RunFinished = %v", rf)
	}
}

func TestRetry_EachRetriesOnlyFailed(t *testing.T) {
	var mu sync.Mutex
	var ran []string
	parts := reg{
		"src": seq(3),
		"work": part(partproto.Flags{}, func(_ context.Context, c *partproto.NodeCtx, in []core.Item) error {
			var it struct{ N int }
			if err := json.Unmarshal(in[0].Data, &it); err != nil {
				return err
			}
			mu.Lock()
			ran = append(ran, c.Req.Context.NodeRun)
			mu.Unlock()
			if it.N == 1 && c.Req.Context.Attempt == 1 {
				return transient()
			}
			return c.Emit(map[string]any{"n": it.N, "attempt": c.Req.Context.Attempt})
		}),
		"sum": emitPart(),
	}
	mmd := `%% mill: 1
flowchart TD
    src
    work
    sum
    src --> work
    work --> sum
`
	lua := `return {
  pipeline = { outputs = { got = "${{ nodes.work.items }}" } },
  nodes = {
    src = { uses = "src" },
    work = {
      uses = "work",
      mode = "each",
      retry = { max = 1, backoff = "fixed(10ms)", on = { "class:transient" } },
    },
    sum = { uses = "sum" },
  },
}
`
	// A real clock with a 10ms backoff: the fake clock cannot tell which
	// timers belong to which node-run here.
	res := await(t, start(t, context.Background(), parts, mmd, lua, opts(t, parts, clock.Real{})))

	if res.State != core.StateDone {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	slices.Sort(ran)
	if want := []string{"work[0]@1", "work[1]@1", "work[1]@2", "work[2]@1"}; !slices.Equal(ran, want) {
		t.Errorf("node-runs that ran = %v, want %v", ran, want)
	}
	want := []any{
		map[string]any{"n": int64(0), "attempt": int64(1)},
		map[string]any{"n": int64(1), "attempt": int64(2)},
		map[string]any{"n": int64(2), "attempt": int64(1)},
	}
	if fmt.Sprint(res.Outputs["got"]) != fmt.Sprint(want) {
		t.Errorf("got = %v, want %v", res.Outputs["got"], want)
	}
	if got := len(res.Folded().NodeRuns); got != 3+1+1+1 { // src, work[0..2] and work[1]@2, sum
		t.Errorf("%d node-runs in the log", got)
	}
}

func TestCancel_DuringBackoff(t *testing.T) {
	clk := clock.NewFake(t0)
	p, calls := failing(partproto.Flags{}, 100, transient())
	parts := reg{"p": p}
	o := opts(t, parts, clk)
	prog := make(progress, 64)
	o.Progress = prog
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := start(t, ctx, parts, buildMMD, retryOnlyLua, o)

	waitBackoff(t, prog, clk)
	cancel()
	res := await(t, done)

	if res.State != core.StateCancelled || res.Reason != "cancelled" || !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("state %s reason %q err %v", res.State, res.Reason, res.Err)
	}
	if clk.Pending() != 0 {
		t.Errorf("%d timers still pending", clk.Pending())
	}
	if calls.Load() != 1 {
		t.Errorf("part ran %d times, want 1", calls.Load())
	}
	evs := readEvents(t, res.Dir)
	if f := finishedOf(t, evs, "build@2"); f["state"] != "cancelled" || f["reason"] != "cancelled" {
		t.Errorf("build@2 finished = %v", f)
	}
	if f := finishedOf(t, evs, "build@1"); f["state"] != "failed" {
		t.Errorf("build@1 finished = %v", f)
	}
}

const slowMMD = "%% mill: 1\nflowchart TD\n    slow\n"

// blocking is a part that waits for its context to end and reports it.
func blocking(started chan<- struct{}) partproto.Part {
	return part(partproto.Flags{}, func(ctx context.Context, _ *partproto.NodeCtx, _ []core.Item) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
}

func TestTimeout_FailsNodeRun(t *testing.T) {
	clk := clock.NewFake(t0)
	started := make(chan struct{}, 1)
	parts := reg{"p": blocking(started)}
	done := start(t, context.Background(), parts, slowMMD, `return { nodes = { slow = { uses = "p", timeout = "5s" } } }`, opts(t, parts, clk))

	<-started
	clk.BlockUntil(1)
	clk.Advance(5 * time.Second)
	res := await(t, done)

	if res.State != core.StateFailed || errCode(t, res.Err) != "M4201" || errs.ClassOf(res.Err) != errs.ClassTimeout {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	if !strings.Contains(res.Err.Error(), `node "slow" timed out after 5s`) {
		t.Errorf("message = %q", res.Err)
	}
	f := finishedOf(t, readEvents(t, res.Dir), "slow@1")
	if f["state"] != "failed" || errCodeOf(f) != "M4201" || f["reason"] != nil {
		t.Errorf("slow@1 finished = %v", f)
	}
	if e := f["error"].(map[string]any); e["class"] != "timeout" {
		t.Errorf("error = %v", e)
	}
	if clk.Pending() != 0 {
		t.Errorf("%d timers pending", clk.Pending())
	}
}

func TestTimeout_IsAFailure(t *testing.T) {
	t.Run("on_error continue", func(t *testing.T) {
		clk := clock.NewFake(t0)
		started := make(chan struct{}, 1)
		parts := reg{"p": blocking(started)}
		lua := `return {
  pipeline = { outputs = { s = "${{ nodes.slow.state }}" } },
  nodes = { slow = { uses = "p", timeout = "5s", on_error = "continue" } },
}
`
		done := start(t, context.Background(), parts, slowMMD, lua, opts(t, parts, clk))
		<-started
		clk.BlockUntil(1)
		clk.Advance(5 * time.Second)
		res := await(t, done)
		if res.State != core.StateDone || res.Outputs["s"] != "failed" {
			t.Errorf("state %s outputs %v err %v", res.State, res.Outputs, res.Err)
		}
	})
	t.Run("retry on class:timeout", func(t *testing.T) {
		clk := clock.NewFake(t0)
		var calls atomic.Int32
		started := make(chan struct{}, 2)
		parts := reg{"p": part(partproto.Flags{}, func(ctx context.Context, c *partproto.NodeCtx, _ []core.Item) error {
			started <- struct{}{}
			if calls.Add(1) == 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			return c.Emit(map[string]int{"ok": 1})
		})}
		lua := `return {
  nodes = { slow = { uses = "p", timeout = "5s", retry = { max = 1, backoff = "fixed(1s)", on = { "class:timeout" } } } },
}
`
		o := opts(t, parts, clk)
		prog := make(progress, 64)
		o.Progress = prog
		done := start(t, context.Background(), parts, slowMMD, lua, o)
		<-started
		clk.BlockUntil(1)
		clk.Advance(5 * time.Second)
		if l := waitBackoff(t, prog, clk); !strings.Contains(l, "(class:timeout)") {
			t.Errorf("progress line %q", l)
		}
		clk.Advance(time.Second)
		res := await(t, done)
		if res.State != core.StateDone {
			t.Fatalf("state %s err %v", res.State, res.Err)
		}
		run := res.Folded()
		if run.NodeRuns["slow@1"].State != core.StateFailed || run.NodeRuns["slow@2"].State != core.StateDone {
			t.Errorf("node-runs = %+v", run.NodeRuns)
		}
	})
}

// lateDone is a part that sends Done and then moves the fake clock past the
// node's timeout, waiting until the timeout has really cancelled its context
// before it returns: the timeout has fired by the time the engine looks.
type lateDone struct {
	clk *clock.Fake
	d   time.Duration
	// fail, when set, is sent instead of an item and Done.
	fail *partproto.Failure
}

func (lateDone) Describe() partproto.Manifest { return partproto.Manifest{ID: "fake"} }

func (l lateDone) Open(_ context.Context, _ partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
	return &lateSession{l: l, out: out}, nil
}

type lateSession struct {
	l   lateDone
	out partproto.Emitter
}

func (s *lateSession) Item(context.Context, core.Item) error { return nil }
func (s *lateSession) Cancel(string)                         {}
func (s *lateSession) Close() error                          { return nil }
func (s *lateSession) EndOfInput(ctx context.Context) error {
	if s.l.fail != nil {
		s.out.Fail(*s.l.fail)
	} else {
		if err := s.out.Item(partproto.PortOut, core.Item{Data: json.RawMessage(`{"ok":1}`)}); err != nil {
			return err
		}
		s.out.Done(partproto.DoneInfo{})
	}
	s.l.clk.Advance(s.l.d)
	<-ctx.Done()
	return nil
}

const (
	quickMMD = "%% mill: 1\nflowchart TD\n    quick\n"
	quickLua = `return { nodes = { quick = { uses = "p", timeout = "5s" } } }`
)

func TestTimeout_DoneWins(t *testing.T) {
	t.Run("clock advanced after the run", func(t *testing.T) {
		clk := clock.NewFake(t0)
		parts := reg{"p": emitPart(`{"ok":1}`)}
		res := await(t, start(t, context.Background(), parts, quickMMD, quickLua, opts(t, parts, clk)))
		clk.Advance(time.Hour)
		if res.State != core.StateDone || clk.Pending() != 0 {
			t.Errorf("state %s err %v, %d timers pending", res.State, res.Err, clk.Pending())
		}
	})
	t.Run("timer fires after Done", func(t *testing.T) {
		clk := clock.NewFake(t0)
		parts := reg{"p": lateDone{clk: clk, d: time.Minute}}
		res := await(t, start(t, context.Background(), parts, quickMMD, quickLua, opts(t, parts, clk)))
		if res.State != core.StateDone || res.Err != nil {
			t.Fatalf("state %s err %v", res.State, res.Err)
		}
		if f := finishedOf(t, readEvents(t, res.Dir), "quick@1"); f["state"] != "done" {
			t.Errorf("quick@1 finished = %v", f)
		}
	})
	// A failure of the part's own that came before the timer is the
	// node-run's failure: its class and code are not replaced by M4201.
	t.Run("timer fires after the part's own Fail", func(t *testing.T) {
		clk := clock.NewFake(t0)
		own := partproto.Failure{Class: errs.ClassAuth, Code: "M6300", Message: "agent is not signed in", ExitCode: 3}
		parts := reg{"p": lateDone{clk: clk, d: time.Minute, fail: &own}}
		res := await(t, start(t, context.Background(), parts, quickMMD, quickLua, opts(t, parts, clk)))
		e, ok := errs.As(res.Err)
		if res.State != core.StateFailed || !ok || e.Code != "M6300" || e.Class != errs.ClassAuth {
			t.Fatalf("state %s err %v, want the part's own M6300 (auth), not a timeout", res.State, res.Err)
		}
	})
}

// A caller's cancel that arrives while a budget stop winds the run down
// does not turn it into a plain cancel: the log already says BudgetExceeded.
func TestBudget_StopSurvivesCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	parts := reg{"spend": spender(150, nil)}
	mmd := `%% mill: 1
flowchart TD
    start([start])
    slow
    spend
    gate
    start --> slow
    start --> spend
    start --> gate
    gate -.-> spend
`
	lua := `return {
  pipeline = { budget = { max_tokens = 100 } },
  nodes = { slow = { uses = "slow" }, spend = { uses = "spend" }, gate = { uses = "gate" } },
}
`
	started := make(chan struct{})
	parts["gate"] = part(partproto.Flags{}, func(context.Context, *partproto.NodeCtx, []core.Item) error { <-started; return nil })
	parts["slow"] = part(partproto.Flags{}, func(ctx context.Context, _ *partproto.NodeCtx, _ []core.Item) error {
		close(started) // spend runs only once slow is live
		<-ctx.Done()   // the budget stop cancels this node-run
		cancel()       // then the caller cancels too, before the run ends
		return ctx.Err()
	})
	res := await(t, start(t, ctx, parts, mmd, lua, opts(t, parts, clock.Real{})))
	if res.State != core.StateCancelled || res.Reason != "budget" || errCode(t, res.Err) != "M4101" {
		t.Fatalf("state %s reason %q err %v, want cancelled/budget/M4101", res.State, res.Reason, res.Err)
	}
	if rf := lastEvent(t, readEvents(t, res.Dir), "RunFinished"); rf["reason"] != "budget" {
		t.Errorf("RunFinished = %v", rf)
	}
}

// spender is a part that reports tokens through the emitter. When wait is
// set it first waits for that channel; when signal is set it closes it
// once running.
func spender(tokens int64, wait <-chan struct{}) partproto.Part {
	return part(partproto.Flags{}, func(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error {
		if wait != nil {
			select {
			case <-wait:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		c.Out.Usage(core.Usage{TokensIn: tokens / 2, TokensOut: tokens - tokens/2, Model: "m"})
		return c.Emit(map[string]int64{"tokens": tokens})
	})
}

func TestBudget_Tokens(t *testing.T) {
	tests := []struct {
		name         string
		pipelineMax  string
		budgetTokens int64
	}{
		{"from the pipeline", "100", 0},
		{"option overrides the pipeline", "100000", 100},
		{"option overrides a stricter pipeline", "10", 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			slowUp := make(chan struct{})
			var slowOnce sync.Once
			parts := reg{
				"first":  spender(60, nil),
				"second": spender(60, slowUp),
				"slow": part(partproto.Flags{}, func(ctx context.Context, _ *partproto.NodeCtx, _ []core.Item) error {
					slowOnce.Do(func() { close(slowUp) })
					<-ctx.Done()
					return ctx.Err()
				}),
				"down": emitPart(`{"never":1}`),
			}
			mmd := `%% mill: 1
flowchart TD
    first
    second
    slow
    down
    done([done])
    first --> second
    second --> down
    slow --> done
`
			lua := `return {
  pipeline = { budget = { max_tokens = ` + tc.pipelineMax + ` } },
  nodes = {
    first = { uses = "first" },
    second = { uses = "second" },
    slow = { uses = "slow" },
    down = { uses = "down" },
  },
}
`
			o := opts(t, parts, clock.Real{})
			o.BudgetTokens = tc.budgetTokens
			res := await(t, start(t, context.Background(), parts, mmd, lua, o))

			if res.State != core.StateCancelled || res.Reason != "budget" || errCode(t, res.Err) != "M4101" {
				t.Fatalf("state %s reason %q err %v", res.State, res.Reason, res.Err)
			}
			if errs.ClassOf(res.Err) != errs.ClassBudget || !strings.Contains(res.Err.Error(), "token budget 100 reached (120 used)") {
				t.Errorf("err = %v", res.Err)
			}
			run := res.Folded()
			if run.TokensIn+run.TokensOut != 120 || run.Budget == nil || run.Budget.Limit != "max_tokens" || run.Budget.Used != 120 || run.Budget.Max != 100 {
				t.Errorf("tokens %d+%d, budget %+v", run.TokensIn, run.TokensOut, run.Budget)
			}
			evs := readEvents(t, res.Dir)
			if be := eventsOf(evs, "BudgetExceeded"); len(be) != 1 {
				t.Fatalf("BudgetExceeded events: %s", types(evs))
			}
			if f := finishedOf(t, evs, "second@1"); f["state"] != "done" || itemsOut(f, "out") != 1 {
				t.Errorf("second@1 finished = %v", f)
			}
			if f := finishedOf(t, evs, "slow@1"); f["state"] != "cancelled" || f["reason"] != "budget" {
				t.Errorf("slow@1 finished = %v", f)
			}
			for _, e := range eventsOf(evs, "NodeRunCreated") {
				if e.NR == "down@1" {
					t.Error("the downstream node was started")
				}
			}
			rf := lastEvent(t, evs, "RunFinished")
			if rf["state"] != "cancelled" || rf["reason"] != "budget" || errCodeOf(rf) != "M4101" {
				t.Errorf("RunFinished = %v", rf)
			}
			// Usage comes before the node-run's NodeRunFinished.
			for i, e := range evs {
				if e.Type == "Usage" && (e.NR != "first@1" && e.NR != "second@1" || evs[i+1].Type != "NodeRunFinished" || evs[i+1].NR != e.NR) {
					t.Errorf("Usage for %s is followed by %s %s", e.NR, evs[i+1].Type, evs[i+1].NR)
				}
			}
		})
	}
}

const (
	onlyMMD = "%% mill: 1\nflowchart TD\n    only\n"
	onlyLua = `return { pipeline = { budget = { max_tokens = 100 } }, nodes = { only = { uses = "p" } } }`
)

func TestBudget_HitOnLastNode(t *testing.T) {
	parts := reg{"p": spender(150, nil)}
	res := await(t, start(t, context.Background(), parts, onlyMMD, onlyLua, opts(t, parts, clock.Real{})))

	if res.State != core.StateCancelled || res.Reason != "budget" || errCode(t, res.Err) != "M4101" {
		t.Fatalf("state %s reason %q err %v", res.State, res.Reason, res.Err)
	}
	evs := readEvents(t, res.Dir)
	if f := finishedOf(t, evs, "only@1"); f["state"] != "done" || itemsOut(f, "out") != 1 {
		t.Errorf("only@1 finished = %v", f)
	}
	if be := lastEvent(t, evs, "BudgetExceeded"); be["limit"] != "max_tokens" || be["used"] != float64(150) || be["max"] != float64(100) {
		t.Errorf("BudgetExceeded = %v", be)
	}
}

func TestBudget_UnderLimitIsDone(t *testing.T) {
	parts := reg{"p": spender(100, nil)}
	res := await(t, start(t, context.Background(), parts, onlyMMD, onlyLua, opts(t, parts, clock.Real{})))
	if res.State != core.StateDone || res.Reason != "" || res.Err != nil {
		t.Errorf("state %s reason %q err %v: reaching the limit is not exceeding it", res.State, res.Reason, res.Err)
	}
}

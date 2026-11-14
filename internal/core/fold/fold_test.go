package fold_test

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/core/fold"
)

func intp(i int) *int { return &i }

// log numbers the payloads from 1.
type step struct {
	nr string
	p  event.Payload
}

func log(steps ...step) []event.Event {
	out := make([]event.Event, len(steps))
	for i, s := range steps {
		out[i] = event.Event{Seq: uint64(i + 1), TS: time.Unix(int64(i), 0), NR: s.nr, Payload: s.p}
	}
	return out
}

func apply(t *testing.T, evs []event.Event) (fold.Run, error) {
	t.Helper()
	var r fold.Run
	var err error
	for _, e := range evs {
		if r, err = fold.Apply(r, e); err != nil {
			return r, err
		}
	}
	return r, nil
}

var (
	created  = step{"", event.RunCreated{LogV: 1, Run: "r1", Pipeline: "p"}}
	done     = event.NodeRunFinished{State: core.StateDone, ItemsOut: map[string]int{"out": 2}}
	finished = step{"", event.RunFinished{State: core.StateDone}}
)

func mk(node string, item *int) event.NodeRunCreated {
	return event.NodeRunCreated{Node: node, Attempt: 1, Item: item, Mode: "batch", Part: "sh"}
}

func attempt(node string, n int) event.NodeRunCreated {
	nr := mk(node, nil)
	nr.Attempt = n
	return nr
}

var retryAt = time.Date(2026, 11, 13, 12, 5, 0, 0, time.UTC)

// rs is a RetryScheduled for node-run nr with the given attempt number.
func rs(nr string, n int) step {
	return step{nr, event.RetryScheduled{Attempt: n, Of: 3, RetryAt: retryAt, DelayMS: 1000, Reason: "exit:7"}}
}

func usage(nr string, in, out int64) step {
	return step{nr, event.Usage{TokensIn: in, TokensOut: out, Model: "m"}}
}

var budgetHit = step{"", event.BudgetExceeded{Limit: "max_tokens", Used: 11, Max: 10}}

func TestApply_Retry(t *testing.T) {
	failed := event.NodeRunFinished{State: core.StateFailed, ExitCode: 7}
	evs := log(
		created,
		step{"build@1", mk("build", nil)},
		step{"build@1", event.NodeRunStarted{}},
		step{"build@1", failed},
		step{"build@2", attempt("build", 2)},
		rs("build@2", 2),
	)
	r, err := apply(t, evs)
	if err != nil {
		t.Fatal(err)
	}
	if nr := r.NodeRuns["build@2"]; nr.State != core.StateRetrying || !nr.RetryAt.Equal(retryAt) || nr.Of != 3 || nr.Attempt != 2 {
		t.Errorf("build@2 = %+v", nr)
	}
	if r.NodeRuns["build@1"].State != core.StateFailed {
		t.Errorf("build@1 = %+v", r.NodeRuns["build@1"])
	}
	// Still retrying, so the run cannot end yet; start, finish, then it can.
	r, err = apply(t, append(evs,
		event.Event{Seq: 7, NR: "build@2", Payload: event.NodeRunStarted{}},
		event.Event{Seq: 8, NR: "build@2", Payload: done},
		event.Event{Seq: 9, Payload: event.RunFinished{State: core.StateDone}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if r.State != core.StateDone || r.NodeRuns["build@2"].State != core.StateDone || r.NodeRuns["build@1"].State != core.StateFailed {
		t.Errorf("run %+v", r)
	}
}

func TestApply_RetryCancelledWhileWaiting(t *testing.T) {
	r, err := apply(t, log(
		created,
		step{"a@2", attempt("a", 2)},
		rs("a@2", 2),
		step{"a@2", event.NodeRunFinished{State: core.StateCancelled, Reason: "cancelled"}},
		step{"", event.RunFinished{State: core.StateCancelled, Reason: "cancelled"}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if r.State != core.StateCancelled || r.NodeRuns["a@2"].State != core.StateCancelled {
		t.Errorf("run %+v", r)
	}
}

func TestApply_UsageTotals(t *testing.T) {
	r, err := apply(t, log(
		created,
		step{"a@1", mk("a", nil)},
		step{"b@1", mk("b", nil)},
		usage("a@1", 10, 1),
		usage("b@1", 100, 20),
		step{"a@1", event.NodeRunStarted{}},
		usage("a@1", 5, 2),
		usage("a@1", -50, -60), // negatives count as 0
		budgetHit,
	))
	if err != nil {
		t.Fatal(err)
	}
	if a := r.NodeRuns["a@1"]; a.TokensIn != 15 || a.TokensOut != 3 {
		t.Errorf("a@1 = %+v", a)
	}
	if b := r.NodeRuns["b@1"]; b.TokensIn != 100 || b.TokensOut != 20 {
		t.Errorf("b@1 = %+v", b)
	}
	if r.TokensIn != 115 || r.TokensOut != 23 {
		t.Errorf("run tokens %d/%d", r.TokensIn, r.TokensOut)
	}
	if r.Budget == nil || *r.Budget != (event.BudgetExceeded{Limit: "max_tokens", Used: 11, Max: 10}) || r.State != core.StateWorking {
		t.Errorf("budget %+v state %q", r.Budget, r.State)
	}

	// Saturation: sums stop at MaxInt64 instead of wrapping.
	r, err = apply(t, log(
		created,
		step{"a@1", mk("a", nil)},
		step{"b@1", mk("b", nil)},
		usage("a@1", math.MaxInt64, math.MaxInt64),
		usage("a@1", 1, 1),
		usage("b@1", 7, 7),
	))
	if err != nil {
		t.Fatal(err)
	}
	if a := r.NodeRuns["a@1"]; a.TokensIn != math.MaxInt64 || a.TokensOut != math.MaxInt64 {
		t.Errorf("a@1 = %+v", a)
	}
	if r.TokensIn != math.MaxInt64 || r.TokensOut != math.MaxInt64 {
		t.Errorf("run tokens %d/%d", r.TokensIn, r.TokensOut)
	}
	if b := r.NodeRuns["b@1"]; b.TokensIn != 7 {
		t.Errorf("b@1 = %+v", b)
	}
}

func TestApply_HappyRun(t *testing.T) {
	r, err := apply(t, log(
		created,
		step{"", event.NodeExpanded{Node: "a", Count: 1}},
		step{"a@1", mk("a", nil)},
		step{"a@1", event.NodeRunStarted{}},
		step{"a@1", done},
		step{"", event.NodeExpanded{Node: "b", Count: 2}},
		step{"b[0]@1", mk("b", intp(0))},
		step{"b[1]@1", mk("b", intp(1))},
		step{"b[1]@1", event.NodeRunStarted{}},
		step{"b[1]@1", event.NodeRunFinished{State: core.StateFailed, ExitCode: 3}},
		step{"b[0]@1", event.NodeRunFinished{State: core.StateCancelled, Reason: "fail_fast"}}, // cancelled while queued
		step{"c@1", event.NodeRunSkipped{Node: "c", Part: "sh", Reason: "upstream_failed"}},
		step{"", event.RunFinished{State: core.StateFailed, Reason: "M5201"}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "r1" || r.Pipeline != "p" || r.State != core.StateFailed || r.Seq != 13 || r.Expanded["b"] != 2 {
		t.Errorf("run %+v", r)
	}
	want := map[string]core.State{"a@1": core.StateDone, "b[0]@1": core.StateCancelled, "b[1]@1": core.StateFailed, "c@1": core.StateSkipped}
	for id, st := range want {
		if r.NodeRuns[id].State != st {
			t.Errorf("%s is %q, want %q", id, r.NodeRuns[id].State, st)
		}
	}
	if a := r.NodeRuns["a@1"]; a.ItemsOut["out"] != 2 || a.Item != -1 || a.Part != "sh" {
		t.Errorf("a@1 = %+v", a)
	}
	if b := r.NodeRuns["b[1]@1"]; b.Item != 1 || b.ExitCode != 3 {
		t.Errorf("b[1]@1 = %+v", b)
	}
}

func TestApply_Illegal(t *testing.T) {
	a := step{"a@1", mk("a", nil)}
	started := step{"a@1", event.NodeRunStarted{}}
	a2 := step{"a@2", attempt("a", 2)}
	cases := []struct {
		name string
		evs  []event.Event
		want string
	}{
		{"not RunCreated first", log(a), "first event must be RunCreated"},
		{"RunCreated twice", log(created, created), "RunCreated again"},
		{"after the end", log(created, finished, a), "already done"},
		{"created twice", log(created, a, a), "already exists"},
		{"started unknown", log(created, started), "not queued"},
		{"started twice", log(created, a, started, started), "not queued"},
		{"finished unknown", log(created, step{"a@1", done}), "not queued, retrying or working"},
		{"finished twice", log(created, a, step{"a@1", done}, step{"a@1", done}), "not queued, retrying or working"},
		{"finished as working", log(created, a, step{"a@1", event.NodeRunFinished{State: core.StateWorking}}), "cannot finish as"},
		{"skip of a created run", log(created, a, step{"a@1", event.NodeRunSkipped{Node: "a"}}), "already exists"},
		{"expanded twice", log(created, step{"", event.NodeExpanded{Node: "a"}}, step{"", event.NodeExpanded{Node: "a"}}), "expanded twice"},
		{"run ends with live work", log(created, a, started, finished), "still working"},
		{"retry on attempt 1", log(created, a, rs("a@1", 1)), "attempt"},
		{"retry on unknown", log(created, rs("a@2", 2)), "does not exist"},
		{"retry on working", log(created, a2, step{"a@2", event.NodeRunStarted{}}, rs("a@2", 2)), "not queued"},
		{"retry twice", log(created, a2, rs("a@2", 2), rs("a@2", 2)), "not queued"},
		{"retry attempt mismatch", log(created, a2, rs("a@2", 3)), "attempt"},
		{"usage on unknown", log(created, usage("a@1", 1, 1)), "does not exist"},
		{"usage after finish", log(created, a, started, step{"a@1", done}, usage("a@1", 1, 1)), "already done"},
		{"usage on skipped", log(created, step{"a@1", event.NodeRunSkipped{Node: "a"}}, usage("a@1", 1, 1)), "already skipped"},
		{"budget twice", log(created, budgetHit, budgetHit), "twice"},
		{"run ends while retrying", log(created, a2, rs("a@2", 2), finished), "still retrying"},
		{"run ends while queued", log(created, a, finished), "still queued"},
		{"run ends as queued", log(created, step{"", event.RunFinished{State: core.StateQueued}}), "cannot finish as"},
	}
	for _, c := range cases {
		if _, err := apply(t, c.evs); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	// A gap in seq.
	evs := log(created, a)
	evs[1].Seq = 5
	if _, err := apply(t, evs); err == nil || !strings.Contains(err.Error(), "seq follows 1") {
		t.Errorf("gap: %v", err)
	}
}

// Apply never changes the state it was given, and the same input gives the
// same output.
func TestApply_Pure(t *testing.T) {
	evs := log(created, step{"", event.NodeExpanded{Node: "a", Count: 1}}, step{"a@1", mk("a", nil)}, step{"a@1", event.NodeRunStarted{}}, step{"a@1", done},
		step{"a@2", attempt("a", 2)}, rs("a@2", 2), usage("a@2", 3, 4), budgetHit)
	var states []fold.Run
	var r fold.Run
	for _, e := range evs {
		before := snapshot(r)
		next, err := fold.Apply(r, e)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(snapshot(r), before) {
			t.Fatalf("event %d changed its input state", e.Seq)
		}
		again, _ := fold.Apply(r, e)
		if !reflect.DeepEqual(next, again) {
			t.Fatalf("event %d: two applications differ", e.Seq)
		}
		states = append(states, next)
		r = next
	}
	// Earlier states are still what they were.
	if states[2].NodeRuns["a@1"].State != core.StateQueued || states[4].NodeRuns["a@1"].State != core.StateDone {
		t.Errorf("an earlier state was overwritten: %+v", states[2].NodeRuns)
	}
	if states[6].NodeRuns["a@2"].State != core.StateRetrying || states[7].NodeRuns["a@2"].TokensIn != 3 || states[7].TokensIn != 3 || states[7].Budget != nil {
		t.Errorf("an earlier state was overwritten: %+v", states[7])
	}
	// The recorded budget hit is a copy, not the event's payload.
	hit := evs[8].Payload.(event.BudgetExceeded)
	if states[8].Budget == &hit {
		t.Error("Budget aliases the payload")
	}
}

func snapshot(r fold.Run) fold.Run {
	c := r
	c.NodeRuns = map[string]fold.NodeRun{}
	for k, v := range r.NodeRuns {
		c.NodeRuns[k] = v
	}
	if r.Budget != nil {
		b := *r.Budget
		c.Budget = &b
	}
	c.Expanded = map[string]int{}
	for k, v := range r.Expanded {
		c.Expanded[k] = v
	}
	return c
}

func TestReplay(t *testing.T) {
	evs := log(created, step{"a@1", mk("a", nil)}, step{"a@1", event.NodeRunStarted{}}, step{"a@1", done}, finished)
	var lines [][]byte
	for _, e := range evs {
		b, err := event.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, b)
	}
	want, _ := apply(t, evs)
	got, err := fold.Replay(slices.Values(lines))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("replay = %+v (%v), want %+v", got, err, want)
	}
	// An event type from a newer mill is skipped, not an error.
	extra := append(slices.Clone(lines[:1]), []byte(`{"seq":2,"ts":"2026-11-13T12:04:00Z","type":"BudgetWarning","data":{}}`))
	if r, err := fold.Replay(slices.Values(extra)); err != nil || r.Seq != 2 || r.State != core.StateWorking {
		t.Errorf("unknown type: %+v %v", r, err)
	}
	if _, err := fold.Replay(slices.Values([][]byte{[]byte("{")})); err == nil {
		t.Error("garbage replayed")
	}
}

func FuzzReplay(f *testing.F) {
	f.Add([]byte(`{"seq":1,"ts":"2026-11-13T12:04:00Z","type":"RunCreated","data":{"run":"r"}}` + "\n" + `{"seq":2,"ts":"2026-11-13T12:04:00Z","type":"NodeRunSkipped","nr":"a@1","data":{}}`))
	f.Add([]byte(`{"seq":1,"ts":"2026-11-13T12:04:00Z","type":"RunCreated","data":{"run":"r"}}` + "\n" +
		`{"seq":2,"ts":"2026-11-13T12:04:00Z","type":"NodeRunCreated","nr":"a@2","data":{"node":"a","attempt":2,"item":null,"mode":"batch","part":"sh"}}` + "\n" +
		`{"seq":3,"ts":"2026-11-13T12:04:00Z","type":"RetryScheduled","nr":"a@2","data":{"attempt":2,"of":3,"retry_at":"2026-11-13T12:04:30Z","delay_ms":30000,"reason":"exit:7"}}` + "\n" +
		`{"seq":4,"ts":"2026-11-13T12:04:00Z","type":"Usage","nr":"a@2","data":{"tokens_in":-1,"tokens_out":9223372036854775807}}` + "\n" +
		`{"seq":5,"ts":"2026-11-13T12:04:00Z","type":"BudgetExceeded","data":{"limit":"max_tokens","used":2,"max":1}}`))
	f.Fuzz(func(_ *testing.T, data []byte) {
		lines := strings.Split(string(data), "\n")
		bs := make([][]byte, len(lines))
		for i, l := range lines {
			bs[i] = []byte(l)
		}
		_, _ = fold.Replay(slices.Values(bs)) // must not panic
	})
}

package parthost_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
)

// raw is a hand-written part whose EndOfInput does whatever end says.
type raw struct {
	out []string
	end func(partproto.Emitter)
}

func (p raw) Describe() partproto.Manifest { return partproto.Manifest{ID: "raw", Out: p.out} }

func (p raw) Open(_ context.Context, _ partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
	return rawSession{p.end, out}, nil
}

type rawSession struct {
	end func(partproto.Emitter)
	out partproto.Emitter
}

func (rawSession) Item(context.Context, core.Item) error { return nil }
func (s rawSession) EndOfInput(context.Context) error    { s.end(s.out); return nil }
func (rawSession) Cancel(string)                         {}
func (rawSession) Close() error                          { return nil }

func item(data string) core.Item { return core.Item{Data: json.RawMessage(data)} }

// guardedRun drives the guarded part and returns what the engine would see.
func guardedRun(t *testing.T, p partproto.Part) *conformance.Recorder {
	t.Helper()
	return conformance.Drive(context.Background(), t, parthost.Guard(p), conformance.Case{})
}

func wantFail(t *testing.T, rec *conformance.Recorder, code string) *partproto.Failure {
	t.Helper()
	n, after := rec.Counts()
	_, f := rec.Outcome()
	if n != 1 || after != 0 || f == nil || f.Code != code {
		t.Fatalf("terminals %d, items after %d, fail %+v; want exactly one Fail %s", n, after, f, code)
	}
	return f
}

func TestHost_NoTerminalIsM5202(t *testing.T) {
	f := wantFail(t, guardedRun(t, raw{end: func(partproto.Emitter) {}}), "M5202")
	if f.Class != errs.ClassInternal || !strings.Contains(f.Message, "ended without Done or Fail") {
		t.Errorf("fail = %+v", f)
	}
}

func TestHost_UndeclaredPortIsM5202(t *testing.T) {
	rec := guardedRun(t, raw{out: []string{"true", "false"}, end: func(o partproto.Emitter) {
		_ = o.Item("true", item("1"))
		_ = o.Item("out", item("2"))
		_ = o.Item("false", item("3"))
		o.Done(partproto.DoneInfo{})
	}})
	wantFail(t, rec, "M5202")
	if got := rec.Data("true"); len(got) != 1 || len(rec.Items()) != 1 {
		t.Errorf("items %v: the item before the violation is kept, the rest dropped", rec.Items())
	}
}

func TestHost_InvalidJSONIsM5201(t *testing.T) {
	rec := guardedRun(t, raw{end: func(o partproto.Emitter) {
		_ = o.Item("out", item("{not json"))
		o.Done(partproto.DoneInfo{})
	}})
	wantFail(t, rec, "M5201")
}

// After the terminal the guard drops and logs (protocols.md §3.3 rule 1):
// the engine still sees exactly one Done.
func TestHost_AfterTerminalIsDroppedAndLogged(t *testing.T) {
	rec := guardedRun(t, raw{end: func(o partproto.Emitter) {
		_ = o.Item("out", item("1"))
		o.Done(partproto.DoneInfo{ExitCode: 0})
		_ = o.Item("out", item("2"))
		o.Fail(partproto.Failure{Message: "late"})
		o.Done(partproto.DoneInfo{})
	}})
	n, after := rec.Counts()
	d, _ := rec.Outcome()
	if n != 1 || after != 0 || d == nil || len(rec.Items()) != 1 {
		t.Fatalf("terminals %d, after %d, done %v, items %d", n, after, d, len(rec.Items()))
	}
	if logs := rec.Logs(); len(logs) != 3 {
		t.Errorf("logs %q, want one line per dropped message", logs)
	}
}

func TestHost_FailureTranslation(t *testing.T) {
	root := errors.New("429 too many requests")
	cases := []struct {
		name string
		in   partproto.Failure
		code string
		cls  errs.Class
		// text that must appear in the cause chain, never in the headline
		cause string
	}{
		{"coded failure passes through",
			partproto.Failure{Class: errs.ClassRateLimited, Code: "M6300", Message: `agent "claude" failed`, Cause: root, RetryAfter: 40 * time.Second, Retryable: true},
			"M6300", errs.ClassRateLimited, "429 too many requests"},
		{"no code becomes M5201 with the text as cause",
			partproto.Failure{Message: "disk on fire"},
			"M5201", errs.ClassUser, "disk on fire"},
		{"a plugin code is kept in the cause",
			partproto.Failure{Class: errs.ClassNotFound, Code: "linear/E_TEAM", Message: `team "ENGG" not found`},
			"M5201", errs.ClassNotFound, `team "ENGG" not found [linear/E_TEAM]`},
		{"cancelled keeps its class",
			partproto.Failure{Class: errs.ClassCancelled, Message: "stop requested"},
			"M5201", errs.ClassCancelled, "stop requested"},
	}
	for _, c := range cases {
		rec := guardedRun(t, raw{end: func(o partproto.Emitter) { o.Fail(c.in) }})
		f := wantFail(t, rec, c.code)
		e := f.Err("build")
		if e.Class != c.cls || e.Where.Node != "build" {
			t.Errorf("%s: class %q node %q", c.name, e.Class, e.Where.Node)
		}
		if e.Cause == nil || !strings.Contains(e.Cause.Error(), c.cause) {
			t.Errorf("%s: cause %v, want %q", c.name, e.Cause, c.cause)
		}
		if c.code == "M5201" && strings.Contains(e.Message, c.cause) {
			t.Errorf("%s: the part's text is in the headline: %q", c.name, e.Message)
		}
	}
	// Retry hints survive.
	rec := guardedRun(t, raw{end: func(o partproto.Emitter) { o.Fail(cases[0].in) }})
	if _, f := rec.Outcome(); !f.Retryable || f.RetryAfter != 40*time.Second {
		t.Errorf("retry hints lost: %+v", f)
	}
}

func TestGuard_Idempotent(t *testing.T) {
	g := parthost.Guard(raw{end: func(partproto.Emitter) {}})
	if parthost.Guard(g) != g {
		t.Error("guarding a guarded part wraps it again")
	}
}

func TestGuard_GoodPartPassesConformance(t *testing.T) {
	p := partproto.Each(partproto.Manifest{ID: "id"}, func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
		return c.EmitItem("out", it)
	})
	conformance.Run(t, parthost.Guard(p), conformance.Case{In: conformance.Items("1", "2")})
}

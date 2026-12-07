package partproto_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
)

func items(data ...string) []core.Item {
	out := make([]core.Item, len(data))
	for i, d := range data {
		out[i] = core.Item{Data: json.RawMessage(d)}
	}
	return out
}

var upper = partproto.Batch(partproto.Manifest{ID: "upper"},
	func(_ context.Context, c *partproto.NodeCtx, in []core.Item) error {
		for _, it := range in {
			var s string
			if err := json.Unmarshal(it.Data, &s); err != nil {
				return err
			}
			if err := c.Emit(strings.ToUpper(s)); err != nil {
				return err
			}
		}
		return nil
	})

func TestBatch_DoneOnNil(t *testing.T) {
	rec := conformance.Drive(context.Background(), t, upper, conformance.Case{In: items(`"a"`, `"b"`)})
	if got := rec.Data("out"); strings.Join(got, ",") != `"A","B"` {
		t.Errorf("items %v", got)
	}
	if d, f := rec.Outcome(); d == nil || f != nil {
		t.Errorf("want Done, got done=%v fail=%v", d, f)
	}
}

func TestBatch_ErrorBecomesFail(t *testing.T) {
	p := partproto.Batch(partproto.Manifest{ID: "boom"}, func(_ context.Context, c *partproto.NodeCtx, _ []core.Item) error {
		c.SetExitCode(3)
		return errors.New("boom")
	})
	rec := conformance.Drive(context.Background(), t, p, conformance.Case{})
	_, f := rec.Outcome()
	if f == nil || f.Code != "" || f.Message != "boom" || f.ExitCode != 3 {
		t.Errorf("fail = %+v", f)
	}
}

func TestBatch_CodedErrorKeepsCodeAndClass(t *testing.T) {
	root := errors.New("exit 1: not signed in")
	p := partproto.Batch(partproto.Manifest{ID: "agent"}, func(context.Context, *partproto.NodeCtx, []core.Item) error {
		return errs.Wrap(root, "M6300", `agent "claude" failed`).WithHelp("sign in").WithClass(errs.ClassAuth)
	})
	rec := conformance.Drive(context.Background(), t, p, conformance.Case{})
	_, f := rec.Outcome()
	if f == nil || f.Code != "M6300" || f.Class != errs.ClassAuth || len(f.Help) != 1 || !errors.Is(f.Cause, root) {
		t.Fatalf("fail = %+v", f)
	}
	// The round trip back to an error keeps all of it and names the node.
	e := f.Err("triage")
	if e.Code != "M6300" || e.Class != errs.ClassAuth || e.Where.Node != "triage" || !errors.Is(e, root) || e.Help[0] != "sign in" {
		t.Errorf("Err() = %+v", e)
	}
}

func TestFailure_UnregisteredCodeIsInternal(t *testing.T) {
	e := partproto.Failure{Code: "linear/E_TEAM", Message: "team not found"}.Err("n")
	if e.Code != "M0001" || !strings.Contains(e.Cause.Error(), "team not found [linear/E_TEAM]") {
		t.Errorf("got %v cause %v", e, e.Cause)
	}
}

func TestEach_PerItem(t *testing.T) {
	var seen []string
	p := partproto.Each(partproto.Manifest{ID: "odd", Out: []string{"true", "false"}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			seen = append(seen, string(it.Data))
			port := "false"
			if string(it.Data) == "1" || string(it.Data) == "3" {
				port = "true"
			}
			return c.EmitItem(port, it)
		})
	in := items("1", "2", "3")
	in[0].WS = &core.WorkspaceRef{ID: "w1"}
	rec := conformance.Drive(context.Background(), t, p, conformance.Case{In: in})
	if strings.Join(seen, "") != "123" {
		t.Errorf("calls %v", seen)
	}
	if strings.Join(rec.Data("true"), "") != "13" || strings.Join(rec.Data("false"), "") != "2" {
		t.Errorf("true %v false %v", rec.Data("true"), rec.Data("false"))
	}
	if ws := rec.Items()[0].Item.WS; ws == nil || ws.ID != "w1" {
		t.Error("EmitItem dropped the workspace")
	}
}

func TestEach_FirstErrorStops(t *testing.T) {
	calls := 0
	p := partproto.Each(partproto.Manifest{ID: "e"}, func(context.Context, *partproto.NodeCtx, core.Item) error {
		calls++
		return errors.New("no")
	})
	rec := conformance.Drive(context.Background(), t, p, conformance.Case{In: items("1", "2", "3")})
	if n, _ := rec.Counts(); calls != 1 || n != 1 {
		t.Errorf("calls %d terminals %d, want 1 and 1", calls, n)
	}
}

func TestAdapter_CancelStopsFn(t *testing.T) {
	started := make(chan struct{})
	p := partproto.Batch(partproto.Manifest{ID: "slow"}, func(ctx context.Context, _ *partproto.NodeCtx, _ []core.Item) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	rec := conformance.NewRecorder()
	s, err := p.Open(context.Background(), partproto.OpenRequest{}, rec)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = s.EndOfInput(context.Background()); close(done) }()
	<-started
	s.Cancel("test")
	<-done
	if _, f := rec.Outcome(); f == nil || f.Class != errs.ClassCancelled {
		t.Errorf("fail = %+v, want class cancelled", f)
	}
}

func TestConformance_GoodPartPasses(t *testing.T) {
	conformance.Run(t, upper, conformance.Case{In: items(`"a"`)})
}

// Each broken part must be caught by the rule it breaks.
func TestConformance_CatchesBadParts(t *testing.T) {
	cases := []struct {
		name string
		part partproto.Part
		want string
	}{
		{"no terminal", rawPart{end: func(partproto.Emitter) {}}, "sent 0 terminals"},
		{"two terminals", rawPart{end: func(o partproto.Emitter) { o.Done(partproto.DoneInfo{}); o.Done(partproto.DoneInfo{}) }}, "sent 2 terminals"},
		{"item after done", rawPart{end: func(o partproto.Emitter) {
			o.Done(partproto.DoneInfo{})
			_ = o.Item("out", core.Item{Data: json.RawMessage("1")})
		}}, "items after its Done or Fail"},
		{"undeclared port", rawPart{end: func(o partproto.Emitter) {
			_ = o.Item("side", core.Item{Data: json.RawMessage("1")})
			o.Done(partproto.DoneInfo{})
		}}, `item on port "side"`},
		{"ignores cancel", rawPart{end: func(o partproto.Emitter) { o.Done(partproto.DoneInfo{}) }}, "after Cancel the part must Fail"},
	}
	for _, c := range cases {
		problems := strings.Join(conformance.Check(c.part, conformance.Case{}), "\n")
		if !strings.Contains(problems, c.want) {
			t.Errorf("%s: want a problem containing %q, got:\n%s", c.name, c.want, problems)
		}
	}
}

// rawPart is a hand-written part whose EndOfInput does whatever end says.
type rawPart struct{ end func(partproto.Emitter) }

func (rawPart) Describe() partproto.Manifest { return partproto.Manifest{ID: "raw"} }

func (p rawPart) Open(_ context.Context, _ partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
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

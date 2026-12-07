package conformance_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
)

// fake is a part whose misbehaviour is switched on field by field.
type fake struct {
	openErr, itemErr, endErr error
	badSecondClose           bool
	hang                     chan struct{} // the first EndOfInput blocks until it is closed
	ends                     atomic.Int32
	extraPort                string // emit one item on this undeclared port
	twoTerminals             bool
	itemAfterTerminal        bool
	failOnSuccess            bool
	ignoreCancel             bool
	noTerminal               bool
}

func (f *fake) Describe() partproto.Manifest { return partproto.Manifest{ID: "fake"} }

func (f *fake) Open(_ context.Context, _ partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
	if f.openErr != nil {
		return nil, f.openErr
	}
	return &fakeSession{f: f, out: out}, nil
}

type fakeSession struct {
	f         *fake
	out       partproto.Emitter
	mu        sync.Mutex
	cancelled bool
	closes    int
}

func (s *fakeSession) Item(_ context.Context, it core.Item) error {
	if s.f.itemErr != nil {
		return s.f.itemErr
	}
	return s.out.Item(partproto.PortOut, it)
}

func (s *fakeSession) EndOfInput(ctx context.Context) error {
	if s.f.hang != nil && s.f.ends.Add(1) == 1 { // only the first session hangs
		select {
		case <-s.f.hang:
		case <-ctx.Done():
		}
		return nil
	}
	if s.f.endErr != nil {
		return s.f.endErr
	}
	s.mu.Lock()
	cancelled := s.cancelled
	s.mu.Unlock()
	switch {
	case s.f.noTerminal:
	case cancelled && !s.f.ignoreCancel:
		s.out.Fail(partproto.Failure{Class: errs.ClassCancelled, Message: "cancelled"})
	case s.f.failOnSuccess:
		s.out.Fail(partproto.Failure{Message: "boom", ExitCode: 7})
	default:
		if s.f.extraPort != "" {
			_ = s.out.Item(s.f.extraPort, core.Item{Data: []byte(`1`)})
		}
		s.out.Done(partproto.DoneInfo{ExitCode: 3})
		if s.f.twoTerminals {
			s.out.Done(partproto.DoneInfo{})
		}
		if s.f.itemAfterTerminal {
			_ = s.out.Item(partproto.PortOut, core.Item{Data: []byte(`2`)})
		}
	}
	return nil
}

func (s *fakeSession) Cancel(string) {
	s.mu.Lock()
	s.cancelled = true
	s.mu.Unlock()
}

func (s *fakeSession) Close() error {
	s.closes++
	if s.closes > 1 && s.f.badSecondClose {
		return errors.New("closed twice")
	}
	return nil
}

func TestRecorder(t *testing.T) {
	r := conformance.NewRecorder()
	select {
	case <-r.Ended():
		t.Fatal("Ended closed before a terminal")
	default:
	}
	if d, f := r.Outcome(); d != nil || f != nil {
		t.Fatal("outcome before a terminal")
	}
	_ = r.Item("out", core.Item{Data: []byte(`"a"`)})
	_ = r.Item("alt", core.Item{Data: []byte(`"b"`)})
	r.Log(slog.LevelInfo, "hello")
	r.Usage(core.Usage{TokensIn: 1, TokensOut: 2, TokensCache: 3, CostMicroUSD: 4, Model: "m"})
	r.Usage(core.Usage{TokensIn: 10})
	r.Done(partproto.DoneInfo{ExitCode: 5})
	r.Fail(partproto.Failure{Message: "late"})
	_ = r.Item("out", core.Item{Data: []byte(`"late"`)})
	<-r.Ended()

	if got := r.Data("out"); len(got) != 1 || got[0] != `"a"` {
		t.Errorf("Data(out) = %v", got)
	}
	if got := r.Items(); len(got) != 2 || got[1].Port != "alt" {
		t.Errorf("Items = %v", got)
	}
	if got := r.Logs(); len(got) != 1 || got[0] != "hello" {
		t.Errorf("Logs = %v", got)
	}
	if u := r.UsageTotal(); u.TokensIn != 11 || u.TokensOut != 2 || u.TokensCache != 3 || u.CostMicroUSD != 4 || u.Model != "m" {
		t.Errorf("UsageTotal = %+v", u)
	}
	if d, f := r.Outcome(); d == nil || d.ExitCode != 5 || f != nil {
		t.Errorf("Outcome = %v, %v: the first terminal wins", d, f)
	}
	if terminals, after := r.Counts(); terminals != 2 || after != 1 {
		t.Errorf("Counts = %d, %d; want 2, 1", terminals, after)
	}
}

func TestCheck_GoodPart(t *testing.T) {
	c := conformance.Case{In: conformance.Items(`1`, `2`)}
	if problems := conformance.Check(&fake{}, c); len(problems) != 0 {
		t.Errorf("good part: %v", problems)
	}
	conformance.Run(t, &fake{}, c)
}

func TestCheck_BrokenParts(t *testing.T) {
	c := conformance.Case{In: conformance.Items(`1`)}
	tests := map[string]struct {
		part *fake
		want string
	}{
		"open fails":              {&fake{openErr: errors.New("nope")}, "OneTerminal: open: nope"},
		"item fails":              {&fake{itemErr: errors.New("nope")}, "OneTerminal: item: nope"},
		"end of input fails":      {&fake{endErr: errors.New("nope")}, "OneTerminal: end of input: nope"},
		"second close fails":      {&fake{badSecondClose: true}, "second Close: closed twice"},
		"undeclared port":         {&fake{extraPort: "ghost"}, `DeclaredPortsOnly: item on port "ghost"`},
		"two terminals":           {&fake{twoTerminals: true}, "part sent 2 terminals"},
		"item after terminal":     {&fake{itemAfterTerminal: true}, "1 items after its Done or Fail"},
		"no terminal":             {&fake{noTerminal: true}, "part sent 0 terminals"},
		"case must succeed":       {&fake{failOnSuccess: true}, "the case must succeed; the part failed"},
		"cancel not answered":     {&fake{ignoreCancel: true}, "Fail with class cancelled"},
		"cancel with no terminal": {&fake{noTerminal: true}, "Cancel: part sent 0 terminals"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			problems := conformance.Check(tc.part, c)
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Errorf("want a problem containing %q, got %q", tc.want, problems)
			}
		})
	}
}

// TestCheck_EndOfInputHangs waits out the 5 s limit on purpose.
func TestCheck_EndOfInputHangs(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the 5 s limit")
	}
	t.Parallel()
	p := &fake{hang: make(chan struct{})}
	t.Cleanup(func() { close(p.hang) })
	problems := conformance.Check(p, conformance.Case{})
	if !strings.Contains(strings.Join(problems, "\n"), "did not return within") {
		t.Errorf("got %q", problems)
	}
}

// fatalTB records Fatal and stops the calling goroutine, as testing.T does.
type fatalTB struct {
	testing.TB
	msg string
}

func (f *fatalTB) Helper() {}
func (f *fatalTB) Fatal(args ...any) {
	f.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

func TestDrive(t *testing.T) {
	c := conformance.Case{In: conformance.Items(`"x"`)}
	rec := conformance.Drive(context.Background(), t, &fake{}, c)
	if got := rec.Data("out"); len(got) != 1 || got[0] != `"x"` {
		t.Errorf("Drive recorded %v", got)
	}

	ftb := &fatalTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conformance.Drive(context.Background(), ftb, &fake{openErr: errors.New("nope")}, c)
	}()
	<-done
	if !strings.Contains(ftb.msg, "open: nope") {
		t.Errorf("Drive on a part that fails to open: Fatal got %q", ftb.msg)
	}
}

func TestCall(t *testing.T) {
	ctx := context.Background()
	res, err := conformance.Call(ctx, &fake{extraPort: "alt"}, conformance.Case{In: conformance.Items(`1`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || len(res.Ports["alt"]) != 1 || res.ExitCode != 3 {
		t.Errorf("Call = %+v", res)
	}

	res, err = conformance.Call(ctx, &fake{failOnSuccess: true}, conformance.Case{})
	var e *errs.Error
	if !errors.As(err, &e) || res.ExitCode != 7 {
		t.Errorf("failing part: err = %v, exit = %d; want an *errs.Error and 7", err, res.ExitCode)
	}

	if _, err = conformance.Call(ctx, &fake{noTerminal: true}, conformance.Case{}); err == nil || !strings.Contains(err.Error(), "ended without Done or Fail") {
		t.Errorf("part with no terminal: err = %v", err)
	}
	if _, err = conformance.Call(ctx, &fake{openErr: errors.New("nope")}, conformance.Case{}); err == nil {
		t.Error("open error not returned")
	}
}

func TestItems(t *testing.T) {
	got := conformance.Items(`1`, `{"a":2}`)
	if len(got) != 2 || string(got[1].Data) != `{"a":2}` {
		t.Errorf("Items = %v", got)
	}
}

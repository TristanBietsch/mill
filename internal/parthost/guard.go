package parthost

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// Guard wraps p so the session rules hold for the engine whatever the part
// does (protocols.md §3.3): the engine sees exactly one Done or Fail, only
// valid JSON on declared ports, and every Fail carries a registered code
// (errors.md translation point T4). A part that breaks a rule fails its
// node with M5202.
func Guard(p partproto.Part) partproto.Part {
	if _, ok := p.(*guarded); ok {
		return p
	}
	return &guarded{p}
}

type guarded struct{ partproto.Part }

func (g *guarded) Open(ctx context.Context, req partproto.OpenRequest, out partproto.Emitter) (partproto.Session, error) {
	e := &guardEmitter{out: out, m: g.Describe(), node: req.Context.Node}
	s, err := g.Part.Open(ctx, req, e)
	if err != nil {
		return nil, err
	}
	return &guardSession{Session: s, e: e}, nil
}

// guardEmitter sits between the part and the engine's emitter.
type guardEmitter struct {
	out  partproto.Emitter
	m    partproto.Manifest
	node string

	mu    sync.Mutex
	ended bool
}

// end marks the session ended and reports whether this call was the first.
func (e *guardEmitter) end() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended {
		return false
	}
	e.ended = true
	return true
}

func (e *guardEmitter) isEnded() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ended
}

// violation fails the session with M5202, once.
func (e *guardEmitter) violation(cause error, format string, args ...any) {
	if !e.end() {
		return
	}
	err := errs.Wrap(cause, "M5202", format, args...)
	e.out.Fail(partproto.FailureOf(err))
}

func (e *guardEmitter) Item(port string, it core.Item) error {
	switch {
	case e.isEnded():
		e.out.Log(slog.LevelWarn, "dropped an item sent after Done or Fail", slog.String("port", port))
	case !e.m.HasPort(port):
		e.violation(nil, "part %s sent an item on port %q, which it does not declare", e.m.ID, port)
	case !json.Valid(it.Data):
		if e.end() {
			e.out.Fail(partproto.FailureOf(
				errs.New("M5201", "node %q: part %s returned an item that is not valid JSON", e.node, e.m.ID)))
		}
	default:
		return e.out.Item(port, it)
	}
	return nil
}

func (e *guardEmitter) Log(level slog.Level, msg string, attrs ...slog.Attr) {
	e.out.Log(level, msg, attrs...)
}

func (e *guardEmitter) Usage(u core.Usage) { e.out.Usage(u) }

func (e *guardEmitter) Done(d partproto.DoneInfo) {
	if !e.end() {
		e.out.Log(slog.LevelWarn, "dropped a second Done or Fail")
		return
	}
	e.out.Done(d)
}

func (e *guardEmitter) Fail(f partproto.Failure) {
	if !e.end() {
		e.out.Log(slog.LevelWarn, "dropped a second Done or Fail")
		return
	}
	e.out.Fail(e.normalize(f))
}

// normalize gives f a registered code. A failure without one becomes M5201
// with the part's own text as the cause, so a part's raw output never
// becomes a headline (spec §29.1 rule 5).
func (e *guardEmitter) normalize(f partproto.Failure) partproto.Failure {
	if _, ok := errs.Lookup(f.Code); ok {
		return f
	}
	text := f.Message
	if f.Code != "" {
		text += " [" + f.Code + "]"
	}
	cause := errors.New(text)
	if f.Cause != nil {
		cause = errors.Join(cause, f.Cause)
	}
	what := "failed"
	if f.Class == errs.ClassCancelled {
		what = "was cancelled"
	}
	n := partproto.FailureOf(errs.Wrap(cause, "M5201", "node %q %s", e.node, what))
	if f.Class != "" {
		n.Class = f.Class
	}
	n.Help, n.Retryable, n.RetryAfter, n.ExitCode = f.Help, f.Retryable, f.RetryAfter, f.ExitCode
	return n
}

type guardSession struct {
	partproto.Session
	e *guardEmitter
}

func (s *guardSession) Item(ctx context.Context, it core.Item) error {
	if err := s.Session.Item(ctx, it); err != nil {
		s.e.violation(err, "part %s could not take an item", s.e.m.ID)
	}
	return nil
}

func (s *guardSession) EndOfInput(ctx context.Context) error {
	err := s.Session.EndOfInput(ctx)
	s.e.violation(err, "part %s ended without Done or Fail", s.e.m.ID)
	return nil
}

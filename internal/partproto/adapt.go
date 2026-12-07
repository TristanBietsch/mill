package partproto

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
)

// NodeCtx is what a Batch or Each function works with.
type NodeCtx struct {
	Req OpenRequest
	Out Emitter

	mu   sync.Mutex
	exit int
}

// Emit sends data as one item on the "out" port.
func (c *NodeCtx) Emit(data any) error { return c.EmitTo(PortOut, data) }

// EmitTo sends data as one item on port. A json.RawMessage is sent as is.
func (c *NodeCtx) EmitTo(port string, data any) error {
	raw, ok := data.(json.RawMessage)
	if !ok {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		raw = b
	}
	return c.Out.Item(port, core.Item{Data: raw})
}

// EmitItem sends an input item on through port unchanged, so its files and
// workspace travel with it.
func (c *NodeCtx) EmitItem(port string, it core.Item) error {
	return c.Out.Item(port, core.Item{Data: it.Data, Files: it.Files, WS: it.WS})
}

// SetExitCode records the exit code reported with Done or Fail.
func (c *NodeCtx) SetExitCode(code int) {
	c.mu.Lock()
	c.exit = code
	c.mu.Unlock()
}

func (c *NodeCtx) exitCode() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exit
}

// BatchFunc handles all of a node-run's input at once.
type BatchFunc func(ctx context.Context, c *NodeCtx, in []core.Item) error

// EachFunc handles one input item.
type EachFunc func(ctx context.Context, c *NodeCtx, it core.Item) error

// Batch makes a Part from a function that gets every input item in one
// call. The function runs when input ends; returning nil sends Done and
// returning an error sends Fail (see FailureOf).
func Batch(m Manifest, fn BatchFunc) Part { return adapter{m: m, batch: fn} }

// Each makes a Part from a function called once per input item, in order,
// as items arrive. The first error fails the session; later items are
// ignored.
func Each(m Manifest, fn EachFunc) Part { return adapter{m: m, each: fn} }

type adapter struct {
	m     Manifest
	batch BatchFunc
	each  EachFunc
}

func (a adapter) Describe() Manifest { return a.m }

func (a adapter) Open(_ context.Context, req OpenRequest, out Emitter) (Session, error) {
	return &session{a: a, c: &NodeCtx{Req: req, Out: out}}, nil
}

// session implements Session for both adapters. mu guards every field; the
// part's function runs without it held.
type session struct {
	a adapter
	c *NodeCtx

	mu        sync.Mutex
	in        []core.Item
	cancelled bool
	stop      context.CancelFunc // cancels the function that is running, if any
	ended     bool               // Done or Fail was sent
}

func (s *session) Item(ctx context.Context, it core.Item) error {
	if s.a.batch != nil {
		s.mu.Lock()
		s.in = append(s.in, it)
		s.mu.Unlock()
		return nil
	}
	s.call(ctx, func(ctx context.Context) error { return s.a.each(ctx, s.c, it) }, false)
	return nil
}

func (s *session) EndOfInput(ctx context.Context) error {
	if s.a.batch != nil {
		s.mu.Lock()
		in := s.in
		s.in = nil
		s.mu.Unlock()
		s.call(ctx, func(ctx context.Context) error { return s.a.batch(ctx, s.c, in) }, true)
		return nil
	}
	s.call(ctx, func(context.Context) error { return nil }, true)
	return nil
}

// call runs fn unless the session has ended, then sends the terminal: Fail
// on an error or a cancel, Done when last is set.
func (s *session) call(ctx context.Context, fn func(context.Context) error, last bool) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s.stop = stop
	cancelled := s.cancelled
	s.mu.Unlock()

	var err error
	if !cancelled {
		err = fn(ctx)
	}

	s.mu.Lock()
	s.stop = nil
	cancelled = s.cancelled || ctx.Err() != nil
	if err == nil && !cancelled && !last {
		s.mu.Unlock()
		return
	}
	s.ended = true
	s.mu.Unlock()

	switch {
	case cancelled:
		s.c.Out.Fail(Failure{Class: errs.ClassCancelled, Message: "cancelled", ExitCode: s.c.exitCode()})
	case err != nil:
		f := FailureOf(err)
		f.ExitCode = s.c.exitCode()
		s.c.Out.Fail(f)
	default:
		s.c.Out.Done(DoneInfo{ExitCode: s.c.exitCode()})
	}
}

func (s *session) Cancel(string) {
	s.mu.Lock()
	s.cancelled = true
	stop := s.stop
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *session) Close() error {
	s.Cancel("closed")
	return nil
}

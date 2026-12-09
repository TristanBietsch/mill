// Package partproto is the contract between the engine and parts (L1). A
// part is opened once per node-run; the host feeds it items and the part
// answers through an Emitter, ending with exactly one Done or Fail. The
// structs mirror the parts protocol's messages (protocols.md §3), so a stdio
// transport can carry them later without changing a built-in.
package partproto

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
)

// PortOut is the default output port.
const PortOut = "out"

// Part is one kind of step.
type Part interface {
	// Describe returns the part's manifest. It is constant for a part.
	Describe() Manifest
	// Open starts one node-run. The part reports through out; it must not
	// use out after its Done or Fail.
	Open(ctx context.Context, req OpenRequest, out Emitter) (Session, error)
}

// Manifest is what the compiler and the engine know about a part.
type Manifest struct {
	ID string
	// Out lists the output ports. Empty means one port, "out".
	Out []string
	// PerItem lists the `with` fields the part evaluates once per item
	// through Evaluator. The engine does not evaluate them at open.
	PerItem []string
	Flags   Flags
}

// Flags are a part's declared properties.
type Flags struct {
	Idempotent  bool
	Destructive bool
	Agent       bool
	// Light marks a part that only computes on items in memory. Its
	// node-runs take no slot in the "nodes" pool.
	Light bool
	// Silent marks a part that never emits an item (fail; later handoff):
	// a node fed only by it is unreachable (M3024).
	Silent bool
	// Interactive marks a part that waits for a person. No pipeline may
	// use one (M3206, hands-off).
	Interactive bool
}

// Ports returns the output ports, applying the default.
func (m Manifest) Ports() []string {
	if len(m.Out) == 0 {
		return []string{PortOut}
	}
	return m.Out
}

// HasPort reports whether port is one of the part's output ports.
func (m Manifest) HasPort(port string) bool {
	for _, p := range m.Ports() {
		if p == port {
			return true
		}
	}
	return false
}

// ContextInfo names the node-run a session belongs to.
type ContextInfo struct {
	Run     core.RunID
	Node    string
	NodeRun string // "<node>@<attempt>"
	Attempt int
}

// OpenRequest is everything one node-run gets. A part uses exactly Env for
// child processes and never reads the process environment.
type OpenRequest struct {
	Context ContextInfo
	With    map[string]any // evaluated `with:` values, without the PerItem fields
	IO      string         // "plain" (default) or "text"
	Env     []string       // KEY=VALUE, built by proc.StepEnv
	Stdout  io.Writer      // the node-run's stdout log
	Stderr  io.Writer      // the node-run's stderr log
	Host    HostServices
}

// HostServices is what a built-in gets from the host instead of importing
// the engine. An external part has none of it.
type HostServices struct {
	Expr Evaluator
	Out  io.Writer // mill's own stdout; the stdout part only
}

// Evaluator evaluates a node's PerItem fields.
type Evaluator interface {
	// Eval evaluates the whole value of the `with` field against item (as
	// `item` in expressions). A field the node does not set is nil.
	Eval(field string, item core.Item) (any, error)
	// Source returns the field's text as written, for messages. It is ""
	// when the node does not set the field.
	Source(field string) string
}

// Session is one open node-run, host to part.
type Session interface {
	// Item delivers one input item. It may block.
	Item(ctx context.Context, it core.Item) error
	// EndOfInput says no more items are coming. It returns when the part
	// has sent Done or Fail. Its error is for the transport only: a part
	// reports failure with Emitter.Fail.
	EndOfInput(ctx context.Context) error
	// Cancel asks the part to stop. It never blocks and is safe while Item
	// or EndOfInput is running. The part answers with Fail{cancelled}.
	Cancel(reason string)
	// Close releases the session. It is safe to call more than once.
	Close() error
}

// Emitter is part to host. It is safe for concurrent use.
type Emitter interface {
	// Item emits one item on port. The part sets Data, and Files or WS when
	// it has them; the host fills Meta.
	Item(port string, it core.Item) error
	Log(level slog.Level, msg string, attrs ...slog.Attr)
	Usage(u core.Usage)
	Done(d DoneInfo)
	Fail(f Failure)
}

// DoneInfo ends a session that succeeded.
type DoneInfo struct {
	ExitCode int
}

// Failure ends a session that failed.
type Failure struct {
	Class      errs.Class
	Code       string // an M-code; empty when the part has none
	Message    string
	Help       []string
	Retryable  bool
	RetryAfter time.Duration
	ExitCode   int
	Cause      error
}

// FailureOf turns an error a part returned into a Failure. An *errs.Error
// keeps its code, class, help and cause; a cancelled context is class
// cancelled; any other error has only a message.
func FailureOf(err error) Failure {
	if e, ok := errs.As(err); ok {
		return Failure{
			Class: e.Class, Code: e.Code, Message: e.Message, Help: e.Help,
			Retryable: e.Retryable, RetryAfter: e.RetryAfter, Cause: e.Cause,
		}
	}
	f := Failure{Message: err.Error()}
	if c := errs.ClassOf(err); c != errs.ClassInternal {
		f.Class = c
	}
	return f
}

// Err returns the failure as an *errs.Error about node. The host normalizes
// a Failure before the engine calls this, so Code is registered; one that is
// not becomes M0001 with the failure's text as the cause.
func (f Failure) Err(node string) *errs.Error {
	if _, ok := errs.Lookup(f.Code); !ok {
		return errs.Internal(failureText(f)).InNode(node)
	}
	e := errs.Wrap(f.Cause, f.Code, "%s", f.Message).InNode(node).WithHelp(f.Help...)
	if f.Class != "" {
		e = e.WithClass(f.Class)
	}
	e.Retryable, e.RetryAfter = f.Retryable, f.RetryAfter
	return e
}

type failureText Failure

func (f failureText) Error() string {
	if f.Code == "" {
		return f.Message
	}
	return f.Message + " [" + f.Code + "]"
}

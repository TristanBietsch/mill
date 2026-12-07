// Package conformance is the behaviour suite every part must pass, and the
// recording Emitter part tests use. It checks the session rules of
// protocols.md §3.3 against a part in process.
package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// Emitted is one item a part sent.
type Emitted struct {
	Port string
	Item core.Item
}

// Recorder is an Emitter that keeps what a part sends.
type Recorder struct {
	mu            sync.Mutex
	items         []Emitted
	logs          []string
	usage         core.Usage
	done          *partproto.DoneInfo
	fail          *partproto.Failure
	terminals     int
	afterTerminal int
	ended         chan struct{}
}

// NewRecorder returns an empty Recorder.
func NewRecorder() *Recorder { return &Recorder{ended: make(chan struct{})} }

// Item implements partproto.Emitter.
func (r *Recorder) Item(port string, it core.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.terminals > 0 {
		r.afterTerminal++
		return nil
	}
	r.items = append(r.items, Emitted{port, it})
	return nil
}

// Log implements partproto.Emitter.
func (r *Recorder) Log(_ slog.Level, msg string, _ ...slog.Attr) {
	r.mu.Lock()
	r.logs = append(r.logs, msg)
	r.mu.Unlock()
}

// Usage implements partproto.Emitter.
func (r *Recorder) Usage(u core.Usage) {
	r.mu.Lock()
	r.usage.TokensIn += u.TokensIn
	r.usage.TokensOut += u.TokensOut
	r.usage.TokensCache += u.TokensCache
	r.usage.CostMicroUSD += u.CostMicroUSD
	if u.Model != "" {
		r.usage.Model = u.Model
	}
	r.mu.Unlock()
}

// Done implements partproto.Emitter.
func (r *Recorder) Done(d partproto.DoneInfo) { r.terminal(&d, nil) }

// Fail implements partproto.Emitter.
func (r *Recorder) Fail(f partproto.Failure) { r.terminal(nil, &f) }

func (r *Recorder) terminal(d *partproto.DoneInfo, f *partproto.Failure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.terminals++
	if r.terminals == 1 {
		r.done, r.fail = d, f
		close(r.ended)
	}
}

// Items returns the items sent before the terminal, in order.
func (r *Recorder) Items() []Emitted {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Emitted(nil), r.items...)
}

// Data returns the data of the items sent on port, as strings.
func (r *Recorder) Data(port string) []string {
	var out []string
	for _, e := range r.Items() {
		if e.Port == port {
			out = append(out, string(e.Item.Data))
		}
	}
	return out
}

// Logs returns the log messages sent.
func (r *Recorder) Logs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.logs...)
}

// UsageTotal returns the summed usage.
func (r *Recorder) UsageTotal() core.Usage {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.usage
}

// Outcome returns the first terminal: one of the two is non-nil once the
// session has ended, both are nil before.
func (r *Recorder) Outcome() (*partproto.DoneInfo, *partproto.Failure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done, r.fail
}

// Counts returns how many terminals were sent and how many items came after
// the first one.
func (r *Recorder) Counts() (terminals, afterTerminal int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.terminals, r.afterTerminal
}

// Ended is closed at the first Done or Fail.
func (r *Recorder) Ended() <-chan struct{} { return r.ended }

// Case is one input for a part under test.
type Case struct {
	With   map[string]any
	In     []core.Item
	IO     string
	Env    []string
	Expr   partproto.Evaluator
	Stdout io.Writer // mill's stdout, for the stdout part
	// LogOut and LogErr are the node-run's stdout and stderr logs.
	LogOut, LogErr io.Writer
}

func (c Case) request() partproto.OpenRequest {
	return partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: "0123456789abcdef0123456789abcdef", Node: "n", NodeRun: "n@1", Attempt: 1},
		With:    c.With, IO: c.IO, Env: c.Env, Stdout: c.LogOut, Stderr: c.LogErr,
		Host: partproto.HostServices{Expr: c.Expr, Out: c.Stdout},
	}
}

// Drive opens p, feeds it c.In, ends input and closes the session. It
// returns what the part sent.
func Drive(ctx context.Context, t testing.TB, p partproto.Part, c Case) *Recorder {
	t.Helper()
	rec, err := drive(ctx, p, c, false)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func drive(ctx context.Context, p partproto.Part, c Case, cancel bool) (*Recorder, error) {
	rec := NewRecorder()
	s, err := p.Open(ctx, c.request(), rec)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	for _, it := range c.In {
		if err := s.Item(ctx, it); err != nil {
			return nil, fmt.Errorf("item: %w", err)
		}
	}
	if cancel {
		s.Cancel("conformance")
	}
	ended := make(chan error, 1)
	go func() { ended <- s.EndOfInput(ctx) }()
	select {
	case err := <-ended:
		if err != nil {
			return nil, fmt.Errorf("end of input: %w", err)
		}
	case <-clock.Real{}.After(waitLimit):
		return nil, fmt.Errorf("end of input did not return within %s", waitLimit)
	}
	if err := s.Close(); err != nil {
		return nil, fmt.Errorf("close: %w", err)
	}
	if err := s.Close(); err != nil {
		return nil, fmt.Errorf("second Close: %w", err)
	}
	return rec, nil
}

// waitLimit bounds how long a part may take to answer in the suite.
const waitLimit = 5 * time.Second

// Run fails t for every session rule p breaks. See Check.
func Run(t *testing.T, p partproto.Part, c Case) {
	t.Helper()
	for _, problem := range Check(p, c) {
		t.Error(problem)
	}
}

// Check runs p against the session rules of protocols.md §3.3 with c as
// its input and returns one line per broken rule: exactly one Done or Fail,
// nothing after it, only declared ports, a clean answer to no input at all,
// Fail{cancelled} after a cancel, and a Close that is safe to repeat. c
// must be an input the part succeeds on.
func Check(p partproto.Part, c Case) []string {
	ctx := context.Background()
	m := p.Describe()
	var out []string
	add := func(name, format string, args ...any) {
		out = append(out, name+": "+fmt.Sprintf(format, args...))
	}
	terminal := func(name string, rec *Recorder) {
		terminals, after := rec.Counts()
		if terminals != 1 {
			add(name, "part sent %d terminals (Done or Fail), want exactly 1", terminals)
		}
		if after != 0 {
			add(name, "part sent %d items after its Done or Fail", after)
		}
	}

	if rec, err := drive(ctx, p, c, false); err != nil {
		add("OneTerminal", "%v", err)
	} else {
		terminal("OneTerminal", rec)
		if d, f := rec.Outcome(); d == nil && f != nil {
			add("OneTerminal", "the case must succeed; the part failed: %s %s", f.Code, f.Message)
		}
		for _, e := range rec.Items() {
			if !m.HasPort(e.Port) {
				add("DeclaredPortsOnly", "item on port %q; the manifest declares %v", e.Port, m.Ports())
			}
		}
	}

	none := c
	none.In = nil
	if rec, err := drive(ctx, p, none, false); err != nil {
		add("ZeroItems", "%v", err)
	} else {
		terminal("ZeroItems", rec)
	}

	if rec, err := drive(ctx, p, c, true); err != nil {
		add("Cancel", "%v", err)
	} else {
		terminal("Cancel", rec)
		if _, f := rec.Outcome(); f == nil || f.Class != errs.ClassCancelled {
			add("Cancel", "after Cancel the part must Fail with class cancelled")
		}
	}
	return out
}

// Result is what a part produced for one Call, flattened for tests.
type Result struct {
	Items    []json.RawMessage // the data of the items on "out"
	Ports    map[string][]json.RawMessage
	ExitCode int
}

// Call drives p with c and returns its items, or its failure as the error
// the engine would report for node "n".
func Call(ctx context.Context, p partproto.Part, c Case) (Result, error) {
	rec, err := drive(ctx, p, c, false)
	if err != nil {
		return Result{}, err
	}
	res := Result{Ports: map[string][]json.RawMessage{}}
	for _, e := range rec.Items() {
		res.Ports[e.Port] = append(res.Ports[e.Port], e.Item.Data)
	}
	res.Items = res.Ports[partproto.PortOut]
	d, f := rec.Outcome()
	switch {
	case f != nil:
		res.ExitCode = f.ExitCode
		return res, f.Err("n")
	case d != nil:
		res.ExitCode = d.ExitCode
		return res, nil
	}
	return res, fmt.Errorf("part %s ended without Done or Fail", p.Describe().ID)
}

// Items wraps raw JSON values as input items.
func Items(data ...string) []core.Item {
	out := make([]core.Item, len(data))
	for i, d := range data {
		out[i] = core.Item{Data: json.RawMessage(d)}
	}
	return out
}

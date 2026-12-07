// Package fold is the reducer from a run's events to its state. It is pure:
// no clock, no I/O, and it never changes its input. The engine applies each
// event it appends through Apply, and recovery and the index replay a log
// through the same function, so the three can never disagree (engine.md §10).
package fold

import (
	"fmt"
	"iter"
	"maps"
	"math"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

// Run is a run's state after some prefix of its log. The zero value is the
// state before any event.
type Run struct {
	ID       core.RunID
	Pipeline string
	State    core.State
	Reason   string
	Error    *errs.Object
	Seq      uint64 // the last event applied

	// TokensIn and TokensOut sum every Usage event, saturating at MaxInt64.
	TokensIn, TokensOut int64
	// Budget is the budget hit that stopped the run, nil when there was none.
	Budget *event.BudgetExceeded

	// Expanded maps a node to its number of node-runs, once that is known.
	Expanded map[string]int
	// NodeRuns is every node-run by id, including skipped nodes ("<node>@1").
	NodeRuns map[string]NodeRun
}

// NodeRun is one node-run's state.
type NodeRun struct {
	Node     string
	Part     string
	Attempt  int
	Item     int // index of the input item for an each node-run, -1 otherwise
	State    core.State
	Reason   string
	ExitCode int
	ItemsOut map[string]int
	Error    *errs.Object

	// RetryAt is when a retrying attempt may start; zero for any other.
	RetryAt time.Time
	// Of is the most attempts the retry policy allowed, from RetryScheduled.
	Of int
	// TokensIn and TokensOut sum this node-run's Usage events.
	TokensIn, TokensOut int64
}

// Apply returns r after e. It fails on an event that cannot follow r: a gap
// in seq, anything before RunCreated or after RunFinished, or a node-run
// transition its state does not allow. r is not modified.
func Apply(r Run, e event.Event) (Run, error) { return apply(r, e, false) }

// ApplyInPlace is Apply for a caller that owns r and keeps no older copy of
// it: it changes r's maps instead of cloning them, so a log of n node-runs
// folds in O(n), not O(n^2). On an error r is left as it was.
func ApplyInPlace(r *Run, e event.Event) error {
	next, err := apply(*r, e, true)
	if err == nil {
		*r = next
	}
	return err
}

func apply(r Run, e event.Event, inPlace bool) (Run, error) {
	bad := func(format string, args ...any) (Run, error) {
		return r, fmt.Errorf("fold: event %d (%s): %s", e.Seq, e.Type(), fmt.Sprintf(format, args...))
	}
	if e.Seq != r.Seq+1 {
		return bad("seq follows %d", r.Seq)
	}
	_, isCreate := e.Payload.(event.RunCreated)
	switch {
	case r.Seq == 0 && !isCreate:
		return bad("the first event must be RunCreated")
	case r.Seq != 0 && isCreate:
		return bad("RunCreated again")
	case r.State.Terminal():
		return bad("the run is already %s", r.State)
	}

	out := r
	out.Seq = e.Seq
	nodeRun := func() (NodeRun, bool) { nr, ok := r.NodeRuns[e.NR]; return nr, ok }
	set := func(nr NodeRun) {
		if !inPlace {
			out.NodeRuns = maps.Clone(r.NodeRuns)
		}
		if out.NodeRuns == nil {
			out.NodeRuns = map[string]NodeRun{}
		}
		out.NodeRuns[e.NR] = nr
	}

	switch p := e.Payload.(type) {
	case event.RunCreated:
		out.ID, out.Pipeline, out.State = p.Run, p.Pipeline, core.StateWorking

	case event.NodeExpanded:
		if _, dup := r.Expanded[p.Node]; dup {
			return bad("node %q expanded twice", p.Node)
		}
		if !inPlace {
			out.Expanded = maps.Clone(r.Expanded)
		}
		if out.Expanded == nil {
			out.Expanded = map[string]int{}
		}
		out.Expanded[p.Node] = p.Count

	case event.NodeRunCreated:
		if _, dup := nodeRun(); dup || e.NR == "" {
			return bad("node-run %q already exists or has no id", e.NR)
		}
		item := -1
		if p.Item != nil {
			item = *p.Item
		}
		set(NodeRun{Node: p.Node, Part: p.Part, Attempt: p.Attempt, Item: item, State: core.StateQueued})

	case event.NodeRunStarted:
		nr, ok := nodeRun()
		if !ok || nr.State != core.StateQueued && nr.State != core.StateRetrying {
			return bad("node-run %q is %q, not queued or retrying", e.NR, nr.State)
		}
		nr.State = core.StateWorking
		set(nr)

	case event.NodeRunFinished:
		nr, ok := nodeRun()
		// A retrying attempt can finish: a cancel ends it during its backoff.
		if !ok || nr.State != core.StateQueued && nr.State != core.StateRetrying && nr.State != core.StateWorking {
			return bad("node-run %q is %q, not queued, retrying or working", e.NR, nr.State)
		}
		if !p.State.Terminal() || p.State == core.StateSkipped {
			return bad("node-run %q cannot finish as %q", e.NR, p.State)
		}
		nr.State, nr.Reason, nr.ExitCode, nr.Error = p.State, p.Reason, p.ExitCode, p.Error
		nr.ItemsOut = maps.Clone(p.ItemsOut)
		set(nr)

	case event.RetryScheduled:
		nr, ok := nodeRun()
		switch {
		case !ok:
			return bad("node-run %q does not exist", e.NR)
		case nr.State != core.StateQueued:
			return bad("node-run %q is %q, not queued", e.NR, nr.State)
		case nr.Attempt < 2:
			return bad("node-run %q is attempt %d: only a retry can be scheduled", e.NR, nr.Attempt)
		case p.Attempt != nr.Attempt:
			return bad("node-run %q is attempt %d, not %d", e.NR, nr.Attempt, p.Attempt)
		}
		nr.State, nr.RetryAt, nr.Of = core.StateRetrying, p.RetryAt, p.Of
		set(nr)

	case event.Usage:
		nr, ok := nodeRun()
		switch {
		case !ok:
			return bad("node-run %q does not exist", e.NR)
		case nr.State.Terminal():
			return bad("node-run %q is already %s", e.NR, nr.State)
		}
		in, outTok := max(p.TokensIn, 0), max(p.TokensOut, 0)
		nr.TokensIn, nr.TokensOut = satAdd(nr.TokensIn, in), satAdd(nr.TokensOut, outTok)
		out.TokensIn, out.TokensOut = satAdd(r.TokensIn, in), satAdd(r.TokensOut, outTok)
		set(nr)

	case event.BudgetExceeded:
		if r.Budget != nil {
			return bad("budget exceeded twice")
		}
		hit := p
		out.Budget = &hit

	case event.NodeRunSkipped:
		if _, dup := nodeRun(); dup || e.NR == "" {
			return bad("node-run %q already exists or has no id", e.NR)
		}
		set(NodeRun{Node: p.Node, Part: p.Part, Attempt: 1, Item: -1, State: core.StateSkipped, Reason: p.Reason})

	case event.RunFinished:
		if !p.State.Terminal() || p.State == core.StateSkipped {
			return bad("a run cannot finish as %q", p.State)
		}
		for id, nr := range r.NodeRuns {
			if !nr.State.Terminal() {
				return bad("node-run %q is still %s", id, nr.State)
			}
		}
		out.State, out.Reason, out.Error = p.State, p.Reason, p.Error

	case event.Raw:
		// A type from a newer mill: it advances seq and changes nothing.
	}
	return out, nil
}

// satAdd returns a+b for non-negative a and b, stopping at MaxInt64.
func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// Replay folds a log, one encoded event per line, from the zero state.
func Replay(lines iter.Seq[[]byte]) (Run, error) {
	var r Run
	for line := range lines {
		e, err := event.Decode(line)
		if err != nil {
			return r, err
		}
		if err = ApplyInPlace(&r, e); err != nil {
			return r, err
		}
	}
	return r, nil
}

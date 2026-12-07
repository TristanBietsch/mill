// Package event is the catalog of run events (storage.md §3): what a run's
// events.jsonl holds, one per line. The log is the truth about a run; state
// is a fold over it (package fold). Readers ignore fields and types they do
// not know.
package event

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
)

// LogV is the event-log format version, carried by RunCreated.
const LogV = 1

// Type names an event.
type Type string

// The event types of this version.
const (
	TypeRunCreated      Type = "RunCreated"
	TypeNodeExpanded    Type = "NodeExpanded"
	TypeNodeRunCreated  Type = "NodeRunCreated"
	TypeNodeRunStarted  Type = "NodeRunStarted"
	TypeNodeRunFinished Type = "NodeRunFinished"
	TypeNodeRunSkipped  Type = "NodeRunSkipped"
	TypeRunFinished     Type = "RunFinished"
	TypeRetryScheduled  Type = "RetryScheduled"
	TypeUsage           Type = "Usage"
	TypeBudgetExceeded  Type = "BudgetExceeded"
)

// Payload is an event's data. Its type is the event's type, so the two can
// never disagree. Only this package implements it.
type Payload interface {
	EventType() Type
}

// Event is one line of the log. Seq and TS are set by the store when the
// event is appended. NR is the node-run the event is about, empty for
// run-level events.
type Event struct {
	Seq     uint64
	TS      time.Time
	NR      string
	Payload Payload
}

// Type returns the payload's type.
func (e Event) Type() Type { return e.Payload.EventType() }

// RunCreated is always the first event.
type RunCreated struct {
	LogV       int        `json:"log_v"`
	Run        core.RunID `json:"run"`
	Pipeline   string     `json:"pipeline"`
	BundleHash string     `json:"bundle_hash"`
	Local      bool       `json:"local"`
}

// NodeExpanded says how many node-runs a node was expanded into: 1 for a
// batch node, the number of input items for an each node (which may be 0).
type NodeExpanded struct {
	Node  string `json:"node"`
	Count int    `json:"count"`
}

// NodeRunCreated puts a node-run in the queue. Item is the index of its
// input item for an each node, nil for a batch node.
type NodeRunCreated struct {
	Node    string `json:"node"`
	Attempt int    `json:"attempt"`
	Item    *int   `json:"item"`
	Mode    string `json:"mode"`
	Part    string `json:"part"`
}

// NodeRunStarted says a queued node-run got its slots and is working.
type NodeRunStarted struct{}

// NodeRunFinished ends a node-run that was created.
type NodeRunFinished struct {
	State      core.State     `json:"state"`
	Reason     string         `json:"reason,omitempty"`
	ExitCode   int            `json:"exit_code"`
	DurationMS int64          `json:"duration_ms"`
	ItemsOut   map[string]int `json:"items_out"`
	Error      *errs.Object   `json:"error,omitempty"`
}

// NodeRunSkipped records a node that did not run. Its NR is "<node>@1".
type NodeRunSkipped struct {
	Node   string `json:"node"`
	Part   string `json:"part"`
	Reason string `json:"reason"`
}

// RunFinished is always the last event.
type RunFinished struct {
	State      core.State   `json:"state"`
	Reason     string       `json:"reason,omitempty"`
	DurationMS int64        `json:"duration_ms"`
	Error      *errs.Object `json:"error,omitempty"`
}

// RetryScheduled says a new attempt was created to retry a failed one and
// is waiting until RetryAt. Its NR is the new attempt's id ("build@2"). The
// failed attempt is not touched: terminal states stay final.
type RetryScheduled struct {
	Attempt int       `json:"attempt"`  // the new attempt's number, >= 2
	Of      int       `json:"of"`       // the most attempts the policy allows (max + 1)
	RetryAt time.Time `json:"retry_at"` // marshalled as RFC 3339 UTC by encoding/json
	DelayMS int64     `json:"delay_ms"`
	Reason  string    `json:"reason"` // what matched, e.g. "class:rate_limited" or "exit:7"
}

// Usage is token usage a node-run reported. These are deltas: a node-run may
// report more than once, and the fold sums them.
type Usage struct {
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
	Model     string `json:"model,omitempty"`
}

// BudgetExceeded says the run went over a limit and is being stopped. It is
// run-level (no NR); RunFinished still ends the run.
type BudgetExceeded struct {
	Limit string `json:"limit"` // "max_tokens"
	Used  int64  `json:"used"`
	Max   int64  `json:"max"`
}

// Raw is an event of a type this version does not know. It is kept as read
// so a newer log can still be listed; the reducer skips it.
type Raw struct {
	Type Type
	JSON json.RawMessage
}

// EventType implements Payload.
func (RunCreated) EventType() Type { return TypeRunCreated }

// EventType implements Payload.
func (NodeExpanded) EventType() Type { return TypeNodeExpanded }

// EventType implements Payload.
func (NodeRunCreated) EventType() Type { return TypeNodeRunCreated }

// EventType implements Payload.
func (NodeRunStarted) EventType() Type { return TypeNodeRunStarted }

// EventType implements Payload.
func (NodeRunFinished) EventType() Type { return TypeNodeRunFinished }

// EventType implements Payload.
func (NodeRunSkipped) EventType() Type { return TypeNodeRunSkipped }

// EventType implements Payload.
func (RunFinished) EventType() Type { return TypeRunFinished }

// EventType implements Payload.
func (RetryScheduled) EventType() Type { return TypeRetryScheduled }

// EventType implements Payload.
func (Usage) EventType() Type { return TypeUsage }

// EventType implements Payload.
func (BudgetExceeded) EventType() Type { return TypeBudgetExceeded }

// EventType implements Payload.
func (r Raw) EventType() Type { return r.Type }

// envelope is the line format.
type envelope struct {
	Seq  uint64          `json:"seq"`
	TS   string          `json:"ts"`
	Type Type            `json:"type"`
	NR   string          `json:"nr,omitempty"`
	Data json.RawMessage `json:"data"`
}

// Encode renders e as one JSON line without the trailing newline.
func Encode(e Event) ([]byte, error) {
	var data []byte
	if r, ok := e.Payload.(Raw); ok {
		data = r.JSON
	} else {
		var err error
		if data, err = json.Marshal(e.Payload); err != nil {
			return nil, fmt.Errorf("event: marshal %s: %w", e.Type(), err)
		}
	}
	return json.Marshal(envelope{
		Seq: e.Seq, TS: e.TS.UTC().Format(time.RFC3339Nano), Type: e.Type(), NR: e.NR, Data: data,
	})
}

// Decode parses one line. An unknown type is not an error: its payload is
// Raw. Unknown fields are ignored.
func Decode(line []byte) (Event, error) {
	var env envelope
	if err := json.Unmarshal(line, &env); err != nil {
		return Event{}, fmt.Errorf("event: %w", err)
	}
	if env.Type == "" || env.Seq == 0 {
		return Event{}, fmt.Errorf("event: line has no type or seq")
	}
	ts, err := time.Parse(time.RFC3339Nano, env.TS)
	if err != nil {
		return Event{}, fmt.Errorf("event %d: bad ts: %w", env.Seq, err)
	}
	e := Event{Seq: env.Seq, TS: ts, NR: env.NR}
	switch env.Type {
	case TypeRunCreated:
		e.Payload, err = payload[RunCreated](env)
	case TypeNodeExpanded:
		e.Payload, err = payload[NodeExpanded](env)
	case TypeNodeRunCreated:
		e.Payload, err = payload[NodeRunCreated](env)
	case TypeNodeRunStarted:
		e.Payload, err = payload[NodeRunStarted](env)
	case TypeNodeRunFinished:
		e.Payload, err = payload[NodeRunFinished](env)
	case TypeNodeRunSkipped:
		e.Payload, err = payload[NodeRunSkipped](env)
	case TypeRunFinished:
		e.Payload, err = payload[RunFinished](env)
	case TypeRetryScheduled:
		e.Payload, err = payload[RetryScheduled](env)
	case TypeUsage:
		e.Payload, err = payload[Usage](env)
	case TypeBudgetExceeded:
		e.Payload, err = payload[BudgetExceeded](env)
	default:
		e.Payload = Raw{Type: env.Type, JSON: env.Data}
	}
	if err != nil {
		return Event{}, err
	}
	return e, nil
}

func payload[T Payload](env envelope) (Payload, error) {
	var p T
	if len(env.Data) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(env.Data, &p); err != nil {
		return nil, fmt.Errorf("event %d (%s): %w", env.Seq, env.Type, err)
	}
	return p, nil
}

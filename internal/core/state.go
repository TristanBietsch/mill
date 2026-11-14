package core

// State is the lifecycle state of a run or node run .
type State string

// The states.
const (
	StatePending State = "pending"
	StateQueued  State = "queued"
	StateWorking State = "working"
	// StateRetrying is a node-run whose attempt was created to retry a failed
	// one and is waiting out its backoff. It is not terminal: it starts, or is
	// cancelled, when the wait ends.
	StateRetrying  State = "retrying"
	StateDone      State = "done"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
	StateSkipped   State = "skipped"
)

// Terminal reports whether s is a final state.
func (s State) Terminal() bool {
	switch s {
	case StateDone, StateFailed, StateCancelled, StateSkipped:
		return true
	default:
		return false
	}
}

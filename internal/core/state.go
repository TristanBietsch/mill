package core

// State is the lifecycle state of a run or node run (M0 subset).
type State string

// M0 states.
const (
	StatePending   State = "pending"
	StateQueued    State = "queued"
	StateWorking   State = "working"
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

// Package core holds mill's shared value types: ids, items and states.
package core

import (
	"crypto/rand"
	"encoding/hex"
)

// RunID identifies one run: 32 lowercase hex chars, random.
type RunID string

// NodeRunID identifies one node run within a run: "<node>@<attempt>".
type NodeRunID string

// NewRunID returns a fresh random RunID from crypto/rand.
func NewRunID() RunID {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read never returns an error on supported platforms
		// (Go 1.24+ crashes the program instead); this is unreachable.
		panic("core: crypto/rand failed: " + err.Error())
	}
	return RunID(hex.EncodeToString(b[:]))
}

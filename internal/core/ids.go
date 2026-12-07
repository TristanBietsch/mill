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
	// Since Go 1.24 crypto/rand.Read never returns an error: it crashes the
	// program instead, so there is nothing to handle.
	_, _ = rand.Read(b[:])
	return RunID(hex.EncodeToString(b[:]))
}

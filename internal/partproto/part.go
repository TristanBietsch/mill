// Package partproto is the contract between the engine and parts (L1).
package partproto

import (
	"context"
	"encoding/json"
	"io"

	"github.com/TristanBietsch/mill/internal/core"
)

// Call is everything one part invocation gets. A part uses exactly Env for
// child processes and never reads the process environment.
type Call struct {
	RunID core.RunID
	Node  string
	NR    string // node-run id, "<node>@<attempt>"
	IO    string // "plain" (default) or "text"

	With  map[string]any    // evaluated `with:` values
	Input []json.RawMessage // item data

	Stdout io.Writer // log sink for the part's stdout
	Stderr io.Writer // log sink for the part's stderr
	Out    io.Writer // mill's own stdout; the stdout part only
	Env    []string  // KEY=VALUE, built by proc.StepEnv
}

// Result is what a part returns.
type Result struct {
	Items    []json.RawMessage
	ExitCode int
}

// Part is one executable step kind.
type Part interface {
	Run(ctx context.Context, c Call) (Result, error)
}

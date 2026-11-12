// Package cli is the mill command line: it parses arguments and renders
// results. Main is the only entry point; cmd/mill wires it to the process.
package cli

import (
	"fmt"
	"io"
)

// Version is the mill version. Release builds set it with
// -ldflags "-X github.com/TristanBietsch/mill/internal/surface/cli.Version=...".
var Version = "0.0.0-dev"

// Exit codes (spec §17.2). Done and failed runs are 0 and 1; 5 is invalid
// arguments or a compile or lint failure.
const (
	exitOK      = 0
	exitInvalid = 5
)

// Main runs the mill CLI and returns the process exit code. Results go to
// stdout; errors and progress go to stderr.
func Main(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, "error[M1306]: no command given\n  help: mill run <pipeline.mill.yaml>\n")
		return exitInvalid
	}
	switch args[0] {
	case "--version":
		fmt.Fprintf(stdout, "mill %s\n", Version)
		return exitOK
	case "run": // stub until Task 9 wires the local runner
		fmt.Fprint(stderr, "error: mill run is not implemented yet\n")
		return exitInvalid
	default:
		fmt.Fprintf(stderr, "error[M1306]: unknown command %q\n  help: mill run <pipeline.mill.yaml>\n", args[0])
		return exitInvalid
	}
}

// Package cli is the mill command line: it parses arguments and renders
// results. Main is the only entry point; cmd/mill wires it to the process.
package cli

import (
	"io"
	"slices"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// Version is the mill version. Release builds set it with
// -ldflags "-X github.com/TristanBietsch/mill/internal/surface/cli.Version=...".
var Version = "0.0.0-dev"

const exitOK = 0

const usage = "mill run <pipeline.mill.yaml>  ·  mill lint <pipeline.mill.yaml>  ·  mill explain <code>"

// commands lists the subcommands, for did-you-mean.
var commands = []string{"run", "lint", "explain"}

// Main runs the mill CLI and returns the process exit code. Results go to
// stdout; errors and progress go to stderr.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o := core.IO{In: stdin, Out: stdout, Err: stderr, JSON: slices.Contains(args, "--json")}
	if len(args) == 0 {
		return o.Fail(errs.New("M1308", "no command given").WithHelp(usage))
	}
	switch args[0] {
	case "--version":
		o.Text("mill %s\n", Version)
		return exitOK
	case "run":
		return runCmd(o, args[1:])
	case "lint":
		return lintCmd(o, args[1:])
	case "explain":
		return explainCmd(o, args[1:])
	default:
		return o.Fail(errs.New("M1306", "unknown command %q", args[0]).
			Suggest(errs.Nearest(args[0], commands)...).WithHelp(usage))
	}
}

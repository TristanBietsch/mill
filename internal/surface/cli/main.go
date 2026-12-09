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

const usage = "mill run|validate|render|fmt|new|edit|import|export <pipeline.mmd>  ·  mill explain <code>  ·  mill <command> --help"

// commands lists the subcommands, for did-you-mean.
var commands = []string{"run", "validate", "lint", "render", "fmt", "new", "edit", "import", "export", "explain"}

// Main runs the mill CLI and returns the process exit code. Results go to
// stdout; errors and progress go to stderr.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o := core.IO{In: stdin, Out: stdout, Err: stderr, JSON: slices.Contains(args, "--json")}
	if len(args) == 0 {
		return o.Fail(errs.New("M1308", "no command given").WithHelp(usage))
	}
	switch {
	case args[0] == "--help" || args[0] == "-h" || (args[0] == "help" && len(args) == 1):
		return help(o, "")
	case args[0] == "help":
		return help(o, args[1])
	case slices.Contains(commands, args[0]) && wantsHelp(args[1:]):
		return help(o, args[0])
	}
	switch args[0] {
	case "--version":
		o.Text("mill %s\n", Version)
		return exitOK
	case "run":
		return runCmd(o, args[1:])
	case "validate", "lint": // lint is the alias (spec §17.1)
		return lintCmd(o, args[1:])
	case "render":
		return renderCmd(o, args[1:])
	case "fmt":
		return fmtCmd(o, args[1:])
	case "new":
		return newCmd(o, args[1:])
	case "edit":
		return editCmd(o, args[1:])
	case "import":
		return importCmd(o, args[1:])
	case "export":
		return exportCmd(o, args[1:])
	case "explain":
		return explainCmd(o, args[1:])
	default:
		return o.Fail(errs.New("M1306", "unknown command %q", args[0]).
			Suggest(errs.Nearest(args[0], commands)...).WithHelp(usage))
	}
}

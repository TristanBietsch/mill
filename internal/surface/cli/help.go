package cli

import (
	"slices"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// helps is each command's --help page: its usage line, a blank line, then
// what it does (spec §17.5). lint shares validate's page.
var helps = map[string]string{
	"run": runUsage + `

Run a pipeline in this process. The pipeline is a .mmd file or a name in
.mill/pipelines or ~/.config/mill/pipelines; never stdin, which carries items.
On a terminal the diagram is drawn on stderr and repainted as nodes run.

  --input k=v        set an input (repeat for more)
  --stdin            read items from stdin, one JSON value per line
  --text             read stdin lines as text items
  --json             print the run record as JSON on stdout
  --store dir        the run store (default: the data dir)
  --budget-tokens n  replace the pipeline's token budget
  --local            run in this process (every run does, for now)
  --no-color         draw the live diagram without color
`,
	"validate": lintUsage + `

Check pipelines without running them, with every check a run makes. Exits
with the first error's code, 5 for a warning under --strict, else 0.

  -                  read the diagram from stdin (also when stdin is a pipe)
  --spec f.lua       the spec file for a diagram on stdin
  --json             one JSON document on stdout
  --strict           a warning fails with exit 5
  --fix              apply safe fixes (a typo with one close match) in place
  --code Mxxxx       with --fix: only fixes for this code
  --node n           with --fix: only fixes at this node
`,
	"render": renderUsage + `

Draw a pipeline's diagram as box-drawing text on stdout, at the terminal's
width, else $COLUMNS, else 80. Given a run id (or a unique prefix), draw the
diagram that run used with its node states. On a terminal a diagram bigger
than the screen opens in a viewport: arrows or hjkl pan, q quits.

  --width N          draw at N columns
  --no-color         no color
  --store dir        where to look for runs (default: the data dir)
`,
	"fmt": fmtUsage + `

Print a diagram in canonical form. The spec file is never touched.

  -w                 rewrite the file instead of printing it
`,
	"new": newUsage + `

Write a pair that passes validate, <name>.mmd and <name>.lua, into
.mill/pipelines (or ~/.config/mill/pipelines with --scope user). A taken
name is refused.

  --from template:<id>   start from a template: ` + templateIDs + `
  --from pipeline:<p>    start from a copy of a pipeline you have
  --scope project|user   where to write (default project)
`,
	"edit": editUsage + `

Open $VISUAL or $EDITOR (else vi) on the diagram. When the editor exits,
if you saved, the diagram and its problems are drawn on stderr.

  --spec             edit the .lua instead
`,
	"import": importUsage + `

Validate a pair and copy it into the pipelines directory, the diagram in
canonical form. A pair with errors or a taken name writes nothing.

  --spec f.lua       the spec file (default: the .lua next to the .mmd)
  --scope project|user
`,
	"export": exportUsage + `

Write a pipeline's pair, as it is, to a directory. Never overwrites.

  --dir d            where to write (default: the current directory)
`,
	"explain": explainUsage + `

Print the page for an error code: what it means and how to fix it.

  --list             every code
  --area name        with --list: one area (cli, files, lint, runs, …)
  --json             the page as JSON
`,
}

// topHelp is `mill --help`.
const topHelp = `mill: pipelines of steps, drawn as Mermaid diagrams

  mill run <pipeline>         run a pipeline
  mill validate <pipeline>    check it without running (alias: lint)
  mill render <pipeline|run>  draw it as text
  mill fmt <file.mmd>         print the diagram in canonical form
  mill new <name>             start a pipeline
  mill edit <pipeline>        edit it and see the diagram when you quit
  mill import <file.mmd>      copy a pair into the pipelines directory
  mill export <pipeline>      write a pair to a directory
  mill explain <code>         what an error code means

mill <command> --help shows a command's flags.
`

// wantsHelp reports whether args ask for help: --help or -h anywhere.
func wantsHelp(args []string) bool {
	return slices.Contains(args, "--help") || slices.Contains(args, "-h")
}

// help prints the page for cmd, or the top page for "".
func help(o core.IO, cmd string) int {
	if cmd == "" {
		o.Text("%s", topHelp)
		return exitOK
	}
	if cmd == "lint" {
		cmd = "validate"
	}
	page, ok := helps[cmd]
	if !ok {
		return o.Fail(errs.New("M1306", "unknown command %q", cmd).
			Suggest(errs.Nearest(cmd, commands)...).WithHelp(usage))
	}
	o.Text("%s", page)
	return exitOK
}

package cli

import (
	"fmt"
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const lintUsage = "mill lint <pipeline.mill.yaml>... [--json] [--strict]"

// exitLintStrict is the exit code of a warning under --strict: a user error (§17.2).
const exitLintStrict = 5

// lintFile is one file in the `mill lint --json` document.
type lintFile struct {
	File     string         `json:"file"`
	OK       bool           `json:"ok"`
	Error    *errs.Object   `json:"error"`
	Warnings []*errs.Object `json:"warnings"`
}

// lintCmd implements `mill lint` (decision F4). It returns the process exit
// code: the first failing file's error code, else 5 for a warning with
// --strict, else 0.
func lintCmd(o core.IO, args []string) int {
	var files []string
	var strict bool
	for _, a := range args {
		switch {
		case a == "--json":
		case a == "--strict":
			strict = true
		case strings.HasPrefix(a, "-") && a != "-":
			return o.Fail(errs.New("M1301", "unknown flag %q", a).
				Suggest(errs.Nearest(a, []string{"--json", "--strict"})...).WithHelp(lintUsage))
		default:
			files = append(files, a)
		}
	}
	if len(files) == 0 {
		return o.Fail(errs.New("M1308", "no pipeline file given").WithHelp(lintUsage))
	}

	code, nErr, nWarn := exitOK, 0, 0
	doc := struct {
		Files []lintFile `json:"files"`
	}{Files: []lintFile{}}
	for _, file := range files {
		warnings, err := local.Lint(file)
		row := lintFile{File: file, OK: err == nil, Warnings: []*errs.Object{}}
		for _, w := range warnings {
			nWarn++
			row.Warnings = append(row.Warnings, errs.ToObject(w))
			if !o.JSON {
				o.Warn(w)
			}
		}
		if err != nil {
			nErr++
			if code == exitOK {
				code = errs.ExitCode(err)
			}
			if e, ok := errs.As(err); ok {
				row.Error = errs.ToObject(e)
			} else {
				row.Error = errs.ToObject(errs.Internal(err))
			}
			if !o.JSON {
				o.Explain(err)
			}
		}
		doc.Files = append(doc.Files, row)
	}
	if code == exitOK && strict && nWarn > 0 {
		code = exitLintStrict
	}
	if o.JSON {
		if err := o.Line(doc); err != nil {
			return o.Fail(err)
		}
		return code
	}
	o.Note("%s · %s · %s\n", plural(len(files), "file"), plural(nErr, "error"), plural(nWarn, "warning"))
	return code
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

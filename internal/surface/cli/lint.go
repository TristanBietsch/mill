package cli

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const lintUsage = "mill validate [<pipeline|file.mmd|->...] [--spec <file.lua>] [--json] [--strict] [--fix [--code Mxxxx] [--node n]]  (alias: mill lint)"

// exitLintStrict is the exit code of a warning under --strict: a user error (§17.2).
const exitLintStrict = 5

// lintFile is one file in the `mill validate --json` document.
type lintFile struct {
	File     string         `json:"file"`
	OK       bool           `json:"ok"`
	Error    *errs.Object   `json:"error"`
	Warnings []*errs.Object `json:"warnings"`
}

// lintCmd implements `mill validate` and its alias `mill lint` (decision
// F4, spec §17.8). It returns the process exit code: the first failing
// file's error code, else 5 for a warning with --strict, else 0. A diagram
// on stdin (`-`, or no file and a pipe) is checked alone unless --spec names
// its spec file (spec §14.5).
func lintCmd(o core.IO, args []string) int {
	files, fl, err := parseArgs(args, lintUsage, []string{"--json", "--strict", "--fix"}, []string{"--spec", "--code", "--node"})
	if err != nil {
		return o.Fail(err)
	}
	if len(files) == 0 && piped(o.In) {
		files = []string{"-"}
	}
	if len(files) == 0 {
		return o.Fail(errs.New("M1308", "no pipeline file given").WithHelp(lintUsage))
	}
	var fx *fixer
	if fx, err = newFixer(o, fl, files); err != nil {
		return o.Fail(err)
	}

	code, nErr, nWarn := exitOK, 0, 0
	doc := struct {
		Files []lintFile `json:"files"`
	}{Files: []lintFile{}}
	for _, file := range files {
		warnings, err := lintOne(o.In, file, fl["--spec"], fx)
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
	if code == exitOK && fl["--strict"] != "" && nWarn > 0 {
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

// lintOne checks one argument: `-` reads the diagram from in, anything else
// is a pipeline name or a .mmd path. spec, when set, names the spec file.
// With fx, each error that has a safe fix fx wants is fixed in its file and
// the pair checked again, until none is left.
func lintOne(in io.Reader, arg, spec string, fx *fixer) ([]*errs.Error, error) {
	if arg != "-" {
		for range maxFixes {
			p, err := local.ReadPair(local.Resolve(arg), spec)
			if err != nil {
				return nil, err
			}
			_, w, err := local.Check(p)
			if e, ok := errs.As(err); !ok || !fx.apply(e) {
				return w, err
			}
		}
		return nil, errs.Internal(fmt.Errorf("validate --fix: still fixing after %d fixes", maxFixes))
	}
	src, err := io.ReadAll(in)
	if err != nil {
		return nil, errs.Wrap(err, "M2003", "cannot read stdin")
	}
	p := local.Pair{Diagram: stdinName, DiagramSrc: src}
	if spec != "" {
		if p, err = local.ReadPairSpec(p, spec); err != nil {
			return nil, err
		}
	}
	_, w, err := local.Check(p)
	return w, err
}

// maxFixes bounds --fix: each fix removes a typo, so a loop means a bug.
const maxFixes = 100

// codeRe is an error code, as --code takes it.
var codeRe = regexp.MustCompile(`^M[0-9]{4}$`)

// fixer applies the safe fixes `mill validate --fix` asks for (spec §7.8):
// all of them, or only those for --code and at --node. shortcut: every fix
// mill knows today is a typo with one close match, so all are safe; policy
// fixes (M3203, M3204) arrive with policy and must need --code and --node.
type fixer struct {
	o          core.IO
	code, node string
}

// newFixer checks the --fix flags: nil without --fix.
func newFixer(o core.IO, fl map[string]string, files []string) (*fixer, error) {
	if fl["--fix"] == "" {
		for _, f := range []string{"--code", "--node"} {
			if fl[f] != "" {
				return nil, errs.New("M1308", "%s needs --fix", f).WithHelp(lintUsage)
			}
		}
		return nil, nil
	}
	if c := fl["--code"]; c != "" && !codeRe.MatchString(c) {
		return nil, errs.New("M1305", "--code %q is not an error code", c).WithHelp("a code such as M3010")
	}
	for _, f := range files {
		if f == "-" {
			return nil, errs.New("M1308", "validate --fix needs a file to write").WithHelp(lintUsage)
		}
	}
	return &fixer{o: o, code: fl["--code"], node: fl["--node"]}, nil
}

// apply fixes e in its file when it has a fix the flags want, and says so.
// It reports whether it changed the file.
func (f *fixer) apply(e *errs.Error) bool {
	if f == nil || e.Fix == nil || (f.code != "" && e.Code != f.code) || (f.node != "" && e.Where.Node != f.node) {
		return false
	}
	w := e.Where
	src, err := os.ReadFile(w.File)
	if err != nil {
		return false
	}
	lines := strings.SplitAfter(string(src), "\n")
	if w.Line < 1 || w.Line > len(lines) || w.Col < 1 || w.Col > len(lines[w.Line-1]) {
		return false
	}
	// The text must be where the error says, give or take a quote or `["`:
	// a fix that cannot be placed exactly is not applied.
	ln, at := lines[w.Line-1], w.Col-1
	i := strings.Index(ln[at:], e.Fix.Old)
	if i < 0 || i > 2 {
		return false
	}
	lines[w.Line-1] = ln[:at+i] + e.Fix.New + ln[at+i+len(e.Fix.Old):]
	if err := writeOver(w.File, []byte(strings.Join(lines, ""))); err != nil {
		return false
	}
	f.o.Note("fixed %s %s:%d:%d: %q → %q\n", e.Code, w.File, w.Line, w.Col, e.Fix.Old, e.Fix.New)
	return true
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

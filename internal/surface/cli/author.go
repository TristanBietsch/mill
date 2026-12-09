package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/TristanBietsch/mill/internal/config"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/paths"
	"github.com/TristanBietsch/mill/internal/proc"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const (
	fmtUsage    = "mill fmt [-w] <file.mmd|->"
	newUsage    = "mill new <name> [--from template:<id>|pipeline:<p>] [--scope project|user]"
	editUsage   = "mill edit <pipeline|file.mmd> [--spec]"
	importUsage = "mill import <file.mmd> [--spec <file.lua>] [--scope project|user]"
	exportUsage = "mill export <pipeline|file.mmd> [--dir <dir>]"
)

// kebab is a pipeline name: lowercase letters and digits joined by single
// dashes (spec §7.1).
var kebab = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// fmtCmd implements `mill fmt` (spec §17.8): the diagram in canonical form
// (§7.6) on stdout, or with -w written back when it changed.
func fmtCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, fmtUsage, []string{"-w"}, nil)
	if err != nil {
		return o.Fail(err)
	}
	file, src, err := diagramArg(o, pos, fmtUsage)
	if err != nil {
		return o.Fail(err)
	}
	f, err := mermaid.Parse(file, src)
	if err != nil {
		return o.Fail(err)
	}
	out := mermaid.Print(f)
	switch {
	case fl["-w"] == "":
		o.Text("%s", out)
	case file == stdinName:
		return o.Fail(errs.New("M1308", "fmt -w needs a file to write").WithHelp(fmtUsage))
	case !bytes.Equal(out, src):
		if err := writeOver(file, out); err != nil {
			return o.Fail(err)
		}
	}
	return exitOK
}

// writeOver replaces file's content, keeping its mode: a temp file in the
// same directory renamed over it, so a failed write leaves the old file.
func writeOver(file string, b []byte) error {
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(file); err == nil {
		mode = fi.Mode().Perm()
	}
	if fi, err := os.Stat(file); err == nil && mode&0o200 == 0 && fi.Mode().IsRegular() {
		return errs.New("M2003", "cannot write %s: it is read-only", file)
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".mill-fmt-*")
	if err != nil {
		return errs.Wrap(err, "M2003", "cannot write %s", file)
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), mode), os.Rename(tmp.Name(), file)); err != nil {
		_ = os.Remove(tmp.Name())
		return errs.Wrap(err, "M2003", "cannot write %s", file)
	}
	return nil
}

// templates are the built-in pairs `mill new --from template:<id>` writes;
// each passes validate --strict. {{name}} becomes the pipeline's name.
var templates = map[string][2]string{
	"blank": {"%% mill: 1\n%% Draw the pipeline here; each node's settings are in {{name}}.lua.\nflowchart TD\n    hello[Say hello]\n",
		`-- The spec of each node in {{name}}.mmd (spec §7.3).
return {
  pipeline = {
    description = "",
  },
  nodes = {
    hello = { uses = "sh", io = "text", with = { run = "echo hello" } },
  },
}
`},
	"branch": {"%% mill: 1\n%% A check whose exit code picks the way; settings are in {{name}}.lua.\nflowchart TD\n    test{tests pass?}\n    passed[passed]\n    failed[failed]\n    test -->|true| passed\n    test -->|false| failed\n",
		`-- The spec of each node in {{name}}.mmd (spec §7.3).
return {
  pipeline = {
    description = "",
    inputs = {
      test = { type = "string", default = "true", description = "The command whose exit code picks the way" },
    },
  },
  nodes = {
    test = { uses = "check", with = { sh = "${{ inputs.test }}" } },
    passed = { uses = "map", with = { expr = "passed" } },
    failed = { uses = "map", with = { expr = "failed (exit ${{ item.exit_code }})" } },
  },
}
`},
}

// templateList is the template ids in order; templateIDs is the same for help.
var templateList = []string{"blank", "branch"}

const templateIDs = "blank, branch"

// newCmd implements `mill new <name>` (spec §17.8): a template pair in the
// pipelines directory. It never overwrites (M2205).
func newCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, newUsage, nil, []string{"--scope", "--from"})
	if err != nil {
		return o.Fail(err)
	}
	name, err := oneArg(pos, newUsage)
	if err != nil {
		return o.Fail(err)
	}
	dir, err := pipelinesDir(fl["--scope"])
	if err != nil {
		return o.Fail(err)
	}
	mmd, lua, err := newFrom(fl["--from"], name)
	if err != nil {
		return o.Fail(err)
	}
	return writePair(o, dir, name, mmd, lua, "new pipeline")
}

// newFrom is the pair `mill new` starts from: a template (blank when from
// is ""), or a copy of a pipeline, which must pass validate. A copy's
// triggers would start as manual (spec §17.8); shortcut: spec files have no
// triggers yet, so a copy is the files as they are. Rewrite pipeline.on once
// the loader reads it.
func newFrom(from, name string) (mmd, lua []byte, err error) {
	kind, id, _ := strings.Cut(from, ":")
	switch {
	case from == "":
		kind, id = "template", "blank"
	case kind == "pipeline" && id != "":
		p, err := local.ReadPair(local.Resolve(id), "")
		if err != nil {
			return nil, nil, err
		}
		if _, _, err := local.Check(p); err != nil {
			return nil, nil, err
		}
		return p.DiagramSrc, p.SpecSrc, nil
	}
	t, ok := templates[id]
	if kind != "template" || !ok {
		e := errs.New("M1305", "--from %q is not template:<id> or pipeline:<name>", from).
			WithHelp("templates: " + templateIDs)
		if kind == "template" {
			e = e.Suggest(errs.Nearest(id, templateList)...)
		}
		return nil, nil, e
	}
	fill := func(s string) []byte { return []byte(strings.ReplaceAll(s, "{{name}}", name)) }
	return fill(t[0]), fill(t[1]), nil
}

// importCmd implements `mill import <file.mmd>` (spec §17.8): validate the
// pair, then copy it into the pipelines directory, the diagram in canonical
// form. A pair with errors or a name that is taken writes nothing.
func importCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, importUsage, nil, []string{"--spec", "--scope"})
	if err != nil {
		return o.Fail(err)
	}
	file, err := oneArg(pos, importUsage)
	if err != nil {
		return o.Fail(err)
	}
	p, err := local.ReadPair(file, fl["--spec"])
	if err != nil {
		return o.Fail(err)
	}
	_, warnings, err := local.Check(p)
	if err != nil {
		return o.Fail(err)
	}
	for _, w := range warnings {
		o.Warn(w)
	}
	f, err := mermaid.Parse(p.Diagram, p.DiagramSrc)
	if err != nil {
		return o.Fail(err)
	}
	dir, err := pipelinesDir(fl["--scope"])
	if err != nil {
		return o.Fail(err)
	}
	return writePair(o, dir, strings.TrimSuffix(filepath.Base(file), ".mmd"), mermaid.Print(f), p.SpecSrc, "imported")
}

// exportCmd implements `mill export <pipeline>` (spec §17.8): write the
// pair, as it is, to --dir (default: the current directory).
func exportCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, exportUsage, nil, []string{"--dir"})
	if err != nil {
		return o.Fail(err)
	}
	arg, err := oneArg(pos, exportUsage)
	if err != nil {
		return o.Fail(err)
	}
	file := local.Resolve(arg)
	p, err := local.ReadPair(file, "")
	if err != nil {
		return o.Fail(err)
	}
	dir := fl["--dir"]
	if dir == "" {
		dir = "."
	}
	return writePair(o, dir, strings.TrimSuffix(filepath.Base(file), ".mmd"), p.DiagramSrc, p.SpecSrc, "exported")
}

func oneArg(pos []string, usage string) (string, error) {
	switch {
	case len(pos) == 0:
		return "", errs.New("M1308", "the command needs an argument").WithHelp(usage)
	case len(pos) > 1:
		return "", errs.New("M1312", "unexpected argument %q", pos[1]).WithHelp(usage)
	}
	return pos[0], nil
}

// pipelinesDir is the project's .mill/pipelines, or the user's with
// --scope user (spec §7.1).
func pipelinesDir(scope string) (string, error) {
	switch scope {
	case "", "project":
		return filepath.Join(".mill", "pipelines"), nil
	case "user":
		dir, err := paths.ConfigDir()
		if err != nil {
			return "", errs.Wrap(err, "M2003", "cannot find the config directory").WithHelp("set MILL_CONFIG_DIR")
		}
		return filepath.Join(dir, "pipelines"), nil
	}
	return "", errs.New("M1305", "--scope %q is not one of its values", scope).
		Suggest(errs.Nearest(scope, []string{"project", "user"})...).WithHelp("--scope project or --scope user")
}

// writePair writes name.mmd and name.lua into dir. A bad name is M1210; an
// existing file is M2205, and then nothing is written.
func writePair(o core.IO, dir, name string, mmd, lua []byte, what string) int {
	if !kebab.MatchString(name) {
		return o.Fail(errs.New("M1210", "pipeline name %q must be lowercase kebab-case", name).
			WithHelp("use lowercase letters, digits and dashes, e.g. issue-to-pr"))
	}
	dm, dl := filepath.Join(dir, name+".mmd"), filepath.Join(dir, name+".lua")
	taken := func(p string) int {
		return o.Fail(errs.New("M2205", "pipeline %q already exists", name).At(p, 0, 0).
			WithHelp("pick another name, or delete " + p + " first"))
	}
	for _, p := range []string{dm, dl} {
		if _, err := os.Lstat(p); err == nil {
			return taken(p)
		}
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return o.Fail(errs.Wrap(err, "M2003", "cannot create %s", dir))
	}
	var written []string
	for _, f := range []struct {
		path string
		b    []byte
	}{{dm, mmd}, {dl, lua}} {
		// O_EXCL: never through a symlink, never over a file made since the check.
		if err := writeNew(f.path, f.b); err != nil {
			for _, w := range written {
				_ = os.Remove(w)
			}
			if errors.Is(err, fs.ErrExist) {
				return taken(f.path)
			}
			return o.Fail(errs.Wrap(err, "M2003", "cannot write %s", f.path))
		}
		written = append(written, f.path)
	}
	o.Note("%s: %s + %s\n", what, dm, filepath.Base(dl))
	return exitOK
}

func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if err := errors.Join(werr, f.Close()); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// editCmd implements `mill edit` (spec §17.8): $VISUAL or $EDITOR (else vi)
// on the .mmd, or the .lua with --spec. mill draws nothing while the editor
// runs, since a full-screen editor owns the terminal; once it exits, if
// either file changed, mill draws the diagram and its problems on stderr.
func editCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, editUsage, []string{"--spec"}, nil)
	if err != nil {
		return o.Fail(err)
	}
	arg, err := oneArg(pos, editUsage)
	if err != nil {
		return o.Fail(err)
	}
	file := local.Resolve(arg)
	if _, err := local.ReadDiagram(file); err != nil {
		return o.Fail(err)
	}
	target := file
	if fl["--spec"] != "" {
		target = local.SpecPath(file)
	}
	editor := strings.Fields(config.Display("VISUAL"))
	if len(editor) == 0 {
		editor = strings.Fields(config.Display("EDITOR"))
	}
	if len(editor) == 0 {
		editor = []string{"vi"}
	}
	cmd := proc.Command(editor[0], append(editor[1:], target)...)
	// The editor gets the process's own streams. Any other stream (a test's
	// buffer) is no terminal an editor could use, and sharing it with the
	// redraws below would race.
	if f, ok := o.In.(*os.File); ok {
		cmd.Stdin = f
	}
	if f, ok := o.Out.(*os.File); ok {
		cmd.Stdout = f
	}
	if f, ok := o.Err.(*os.File); ok {
		cmd.Stderr = f
	}
	spec := local.SpecPath(file)
	before := [2]int64{mtime(file), mtime(spec)}
	// Ctrl-C belongs to the editor, which shares the terminal (as git does).
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	// Not proc.Start: the editor needs the terminal's foreground process group.
	if err := cmd.Start(); err != nil {
		return o.Fail(errs.Wrap(err, "M1313", "cannot start the editor %q", editor[0]).WithHelp("set $EDITOR"))
	}
	if err := cmd.Wait(); err != nil {
		return o.Fail(errs.Wrap(err, "M1313", "the editor %q failed", editor[0]))
	}
	if [2]int64{mtime(file), mtime(spec)} != before {
		preview(o, file)
	}
	return exitOK
}

func mtime(file string) int64 {
	fi, err := os.Stat(file)
	if err != nil {
		return 0
	}
	return fi.ModTime().UnixNano()
}

// preview draws the diagram in file and its problems on stderr.
func preview(o core.IO, file string) {
	o.Note("── %s saved\n", file)
	p, err := local.ReadPair(file, "")
	if p.DiagramSrc == nil {
		o.Explain(err)
		return
	}
	f, perr := mermaid.Parse(file, p.DiagramSrc)
	if perr != nil {
		o.Explain(perr)
		return
	}
	w, _ := width(core.IO{Out: o.Err}, "")
	if d, lerr := render.Layout(graphOf(f), w); lerr == nil {
		o.Note("%s", d.String())
	}
	if err == nil {
		var warnings []*errs.Error
		_, warnings, err = local.Check(p)
		for _, wn := range warnings {
			o.Warn(wn)
		}
	}
	if err != nil {
		o.Explain(err)
		return
	}
	o.Note("ok\n")
}

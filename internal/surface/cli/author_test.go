package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
)

const example = "../../../examples/check-and-branch.mmd"

// mainIn runs Main with stdin read from a file holding in, so it counts as
// a pipe (spec §14.5).
func mainIn(t *testing.T, in string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(p, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out, errOut bytes.Buffer
	code = Main(args, f, &out, &errOut)
	return code, out.String(), errOut.String()
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRender(t *testing.T) {
	t.Setenv("COLUMNS", "")
	code, out, stderr := runMain(t, "render", example)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(out, "tests pass?") || !strings.Contains(out, "true") {
		t.Errorf("render lacks the diamond or its port:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if utf8.RuneCountInString(l) > 80 {
			t.Errorf("line wider than 80: %q", l)
		}
	}
	// Piped and `-` draw the same text as the file (spec §14.5).
	src := read(t, example)
	if _, piped, _ := mainIn(t, src, "render"); piped != out {
		t.Errorf("piped render differs:\n%s", piped)
	}
	var o bytes.Buffer
	if code := Main([]string{"render", "-"}, strings.NewReader(src), &o, &bytes.Buffer{}); code != 0 || o.String() != out {
		t.Errorf("render - : exit %d\n%s", code, o.String())
	}
	// COLUMNS sets the width when --width is not given.
	t.Setenv("COLUMNS", "120")
	if _, wide, _ := runMain(t, "render", example); wide == "" {
		t.Error("no output at COLUMNS=120")
	}
}

func TestRender_Errors(t *testing.T) {
	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"render"}, 5, "M1308"},
		{[]string{"render", example, "extra.mmd"}, 5, "M1312"},
		{[]string{"render", example, "--width", "x"}, 5, "M1305"},
		{[]string{"render", example, "--width"}, 5, "M1308"},
		{[]string{"render", example, "--wdith=9"}, 5, "M1301"},
		{[]string{"render", filepath.Join(t.TempDir(), "nope.mmd")}, 2, "M1201"},
	}
	for _, c := range cases {
		code, _, stderr := runMain(t, c.args...)
		if code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%v: exit %d, stderr %q; want %d and %s", c.args, code, stderr, c.code, c.want)
		}
	}
	if code, _, stderr := mainIn(t, "flowchart TD\n", "render"); code != 5 || !strings.Contains(stderr, "M2110") {
		t.Errorf("bad diagram: exit %d, stderr %q", code, stderr)
	}
}

// A diagram wider than --width prints whole, with a note on stderr.
func TestRender_WiderNote(t *testing.T) {
	src := "%% mill: 1\nflowchart LR\n    a[a long label here] --> b[another long label] --> c[and a third long label]\n"
	code, out, stderr := mainIn(t, src, "render", "--width", "20")
	if code != 0 || out == "" || !strings.Contains(stderr, "wider than 20") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func TestGraphOf(t *testing.T) {
	src := "%% mill: 1\nflowchart LR\n    s([start]) --> a\n    subgraph outer [Outer]\n        b{b}\n    end\n    a -.-> b\n    b -->|yes| c(c)\n"
	f, err := mermaid.Parse("g.mmd", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	g := graphOf(f)
	if g.Dir != render.LR || len(g.Subgraphs) != 1 || g.Subgraphs[0].Title != "Outer" {
		t.Fatalf("graph = %+v", g)
	}
	shapes := map[string]render.Shape{}
	subs := map[string]string{}
	for _, n := range g.Nodes {
		shapes[n.ID], subs[n.ID] = n.Shape, n.Subgraph
	}
	if shapes["s"] != render.Stadium || shapes["b"] != render.Diamond || shapes["c"] != render.Rounded || shapes["a"] != render.Rect {
		t.Errorf("shapes = %v", shapes)
	}
	if subs["b"] != "outer" || subs["a"] != "" {
		t.Errorf("subgraphs = %v", subs)
	}
	var dotted, labeled bool
	for _, e := range g.Edges {
		dotted = dotted || e.Dotted && e.From == "a"
		labeled = labeled || e.Label == "yes"
	}
	if !dotted || !labeled {
		t.Errorf("edges = %+v", g.Edges)
	}
}

func TestValidate_Stdin(t *testing.T) {
	src := read(t, example)
	// Piped with no --spec: the diagram alone.
	if code, _, stderr := mainIn(t, src, "validate"); code != 0 || !strings.Contains(stderr, "1 file · 0 errors") {
		t.Errorf("piped: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := mainIn(t, src, "lint", "-", "--spec", "../../../examples/check-and-branch.lua"); code != 0 {
		t.Errorf("--spec: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := mainIn(t, src, "validate", "--spec", "nope.lua"); code != 2 || !strings.Contains(stderr, "M1201") {
		t.Errorf("missing spec: exit %d, stderr %q", code, stderr)
	}
	// The diagram-only checks still find a cycle.
	cyc := "%% mill: 1\nflowchart TD\n    a --> b --> a\n"
	if code, _, stderr := mainIn(t, cyc, "validate"); code != 5 || !strings.Contains(stderr, "M3020") {
		t.Errorf("cycle: exit %d, stderr %q", code, stderr)
	}
	// A subgraph is a warning in validate.
	sub := "%% mill: 1\nflowchart TD\n    subgraph s\n      a --> b\n    end\n"
	if code, _, stderr := mainIn(t, sub, "validate"); code != 0 || !strings.Contains(stderr, "warning[M3065]") {
		t.Errorf("subgraph: exit %d, stderr %q", code, stderr)
	}
}

// writeProject puts name.mmd and name.lua under .mill/pipelines in a new
// working directory.
func writeProject(t *testing.T, name, mmd, lua string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	pd := filepath.Join(".mill", "pipelines")
	if err := os.MkdirAll(pd, 0o750); err != nil {
		t.Fatal(err)
	}
	for ext, s := range map[string]string{".mmd": mmd, ".lua": lua} {
		if err := os.WriteFile(filepath.Join(pd, name+ext), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestNew(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if code, _, stderr := runMain(t, "new", "triage"); code != 0 || !strings.Contains(stderr, "new pipeline: .mill/pipelines/triage.mmd + triage.lua") {
		t.Fatalf("new: exit %d, stderr %q", code, stderr)
	}
	// The template passes validate, found by name (spec §17.8).
	if code, _, stderr := runMain(t, "validate", "triage"); code != 0 {
		t.Errorf("validate triage: exit %d\n%s", code, stderr)
	}
	if code, _, stderr := runMain(t, "new", "triage"); code != 5 || !strings.Contains(stderr, "M2205") {
		t.Errorf("taken: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "new", "Bad Name"); code != 5 || !strings.Contains(stderr, "M1210") {
		t.Errorf("bad name: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "new", "x", "--scope", "team"); code != 5 || !strings.Contains(stderr, "M1305") {
		t.Errorf("bad scope: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "new"); code != 5 || !strings.Contains(stderr, "M1308") {
		t.Errorf("no name: exit %d, stderr %q", code, stderr)
	}
	// --scope user writes to the config dir, and names resolve there too.
	t.Setenv("MILL_CONFIG_DIR", filepath.Join(dir, "cfg"))
	if code, _, stderr := runMain(t, "new", "mine", "--scope", "user"); code != 0 {
		t.Fatalf("user scope: exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "cfg", "pipelines", "mine.lua")); err != nil {
		t.Error(err)
	}
	if code, out, _ := runMain(t, "render", "mine"); code != 0 || !strings.Contains(out, "Say hello") {
		t.Errorf("render mine: exit %d\n%s", code, out)
	}
}

func TestFmt(t *testing.T) {
	writeProject(t, "p", "%% mill: 1\nflowchart TD\n  a-->b\n", "")
	file := filepath.Join(".mill", "pipelines", "p.mmd")
	code, out, _ := runMain(t, "fmt", file)
	want := "%% mill: 1\nflowchart TD\n    a[a]\n    b[b]\n    a --> b\n"
	if code != 0 || out != want {
		t.Fatalf("fmt: exit %d\n%q, want %q", code, out, want)
	}
	if code, out, _ := runMain(t, "fmt", "-w", file); code != 0 || out != "" || read(t, file) != want {
		t.Errorf("fmt -w: exit %d, stdout %q, file %q", code, out, read(t, file))
	}
	if code, _, _ := runMain(t, "fmt", "-w", file); code != 0 { // already canonical
		t.Errorf("fmt -w again: exit %d", code)
	}
	if code, out, _ := mainIn(t, "%% mill: 1\nflowchart LR\n a\n", "fmt"); code != 0 || out != "%% mill: 1\nflowchart LR\n    a[a]\n" {
		t.Errorf("fmt piped: exit %d, %q", code, out)
	}
	if code, _, stderr := mainIn(t, "%% mill: 1\nflowchart LR\n a\n", "fmt", "-w"); code != 5 || !strings.Contains(stderr, "M1308") {
		t.Errorf("fmt -w piped: exit %d, %q", code, stderr)
	}
	if code, _, stderr := mainIn(t, "%% mill: 1\nflowchart LR\n a ==> b\n", "fmt"); code != 5 || !strings.Contains(stderr, "M2111") {
		t.Errorf("fmt bad: exit %d, %q", code, stderr)
	}
}

func TestImportExport(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	mmd := "%% mill: 1\nflowchart TD\n  a-->b\n"
	lua := `return { nodes = { a = { uses = "sh", with = { run = "echo 1" } }, b = { uses = "sh", with = { run = "cat" } } } }`
	for name, s := range map[string]string{"two.mmd": mmd, "spec.lua": lua, "bad.mmd": mmd, "bad.lua": "return { nodes = {} }"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	two := filepath.Join(src, "two.mmd")
	if code, _, stderr := runMain(t, "import", two); code != 5 || !strings.Contains(stderr, "M2130") {
		t.Errorf("no spec next to it: exit %d, %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "import", two, "--spec", filepath.Join(src, "spec.lua")); code != 0 {
		t.Fatalf("import: exit %d, %q", code, stderr)
	}
	// The diagram is written canonical; the spec as is.
	if got := read(t, ".mill/pipelines/two.mmd"); got != "%% mill: 1\nflowchart TD\n    a[a]\n    b[b]\n    a --> b\n" {
		t.Errorf("imported diagram = %q", got)
	}
	if code, _, stderr := runMain(t, "import", two, "--spec", filepath.Join(src, "spec.lua")); code != 5 || !strings.Contains(stderr, "M2205") {
		t.Errorf("import again: exit %d, %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "import", filepath.Join(src, "bad.mmd")); code != 5 || !strings.Contains(stderr, "M3060") {
		t.Errorf("import invalid: exit %d, %q", code, stderr)
	}
	if _, err := os.Stat(".mill/pipelines/bad.mmd"); err == nil {
		t.Error("an invalid pair was written")
	}

	out := filepath.Join(dir, "out")
	if code, _, stderr := runMain(t, "export", "two", "--dir", out); code != 0 {
		t.Fatalf("export: exit %d, %q", code, stderr)
	}
	if read(t, filepath.Join(out, "two.lua")) != lua {
		t.Error("exported spec differs")
	}
	if code, _, stderr := runMain(t, "export", "two", "--dir", out); code != 5 || !strings.Contains(stderr, "M2205") {
		t.Errorf("export again: exit %d, %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "export", "nope"); code != 2 || !strings.Contains(stderr, "M1201") {
		t.Errorf("export missing: exit %d, %q", code, stderr)
	}
}

// A full-screen editor owns the terminal while it runs: mill draws nothing
// until it exits, then draws the saved diagram once.
func TestEdit_QuietWhileEditorRuns(t *testing.T) {
	writeProject(t, "p", "%% mill: 1\nflowchart TD\n    a\n", `return { nodes = { a = { uses = "sh", with = { run = "echo 1" } } } }`)
	// Two saves far apart: a live redraw would draw after each one.
	ed := filepath.Join(t.TempDir(), "ed")
	script := "#!/bin/sh\nprintf '    a --> b[One]\\n' >> \"$1\"\nsleep 0.3\nprintf '    b --> c[Two]\\n' >> \"$1\"\nsleep 0.3\n"
	if err := os.WriteFile(ed, []byte(script), 0o700); err != nil { //nolint:gosec // an executable test script
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", ed)
	code, _, stderr := runMain(t, "edit", "p")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if n := strings.Count(stderr, "saved"); n != 1 || !strings.Contains(stderr, "Two") {
		t.Errorf("want one redraw of the final file after the editor exits, got %d:\n%s", n, stderr)
	}
	// No save, no redraw.
	t.Setenv("EDITOR", "true")
	if code, _, stderr := runMain(t, "edit", "p"); code != 0 || stderr != "" {
		t.Errorf("no save: exit %d, stderr %q", code, stderr)
	}
}

// edit runs $EDITOR on the file and draws the diagram after it exits.
func TestEdit(t *testing.T) {
	writeProject(t, "p", "%% mill: 1\nflowchart TD\n    a\n", `return { nodes = { a = { uses = "sh", with = { run = "echo 1" } } } }`)
	// The editor saves once and exits.
	ed := filepath.Join(t.TempDir(), "ed")
	script := "#!/bin/sh\necho ran \"$1\" >&2\nprintf '    a --> b[Second]\\n' >> \"$1\"\n"
	if err := os.WriteFile(ed, []byte(script), 0o700); err != nil { //nolint:gosec // an executable test script
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", ed)
	code, _, stderr := runMain(t, "edit", "p")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "saved") || !strings.Contains(stderr, "Second") || !strings.Contains(stderr, "M3060") {
		t.Errorf("stderr lacks the redraw and the problem:\n%q", stderr)
	}

	// An editor that cannot start or fails is M1313, exit 1 (spec §17.2).
	t.Setenv("EDITOR", "/nonexistent/editor")
	if code, _, stderr := runMain(t, "edit", "p", "--spec"); code != 1 || !strings.Contains(stderr, "M1313") {
		t.Errorf("missing editor: exit %d, %q", code, stderr)
	}
	t.Setenv("EDITOR", "false")
	if code, _, stderr := runMain(t, "edit", "p"); code != 1 || !strings.Contains(stderr, "M1313") || !strings.Contains(stderr, "failed") {
		t.Errorf("failing editor: exit %d, %q", code, stderr)
	}
	if code, _, stderr := runMain(t, "edit", "nope"); code != 2 || !strings.Contains(stderr, "M1201") {
		t.Errorf("missing pipeline: exit %d, %q", code, stderr)
	}
}

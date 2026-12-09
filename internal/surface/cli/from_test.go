package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// `mill new --from pipeline:<p>` copies the pair as it is; the copy passes
// validate (spec §17.8).
func TestNew_FromPipeline(t *testing.T) {
	mmd := "%% mill: 1\n%% keep me\nflowchart LR\n    a[A] --> b[B]\n"
	lua := "-- spec\nreturn { nodes = { a = { uses = \"noop\" }, b = { uses = \"noop\" } } }\n"
	writeProject(t, "orig", mmd, lua)
	if code, _, stderr := runMain(t, "new", "copy", "--from", "pipeline:orig"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	pd := filepath.Join(".mill", "pipelines")
	if got := read(t, filepath.Join(pd, "copy.mmd")); got != mmd {
		t.Errorf("diagram not copied as is:\n%s", got)
	}
	if got := read(t, filepath.Join(pd, "copy.lua")); got != lua {
		t.Errorf("spec not copied as is:\n%s", got)
	}
	if code, _, stderr := runMain(t, "validate", "copy"); code != 0 {
		t.Errorf("validate copy: exit %d\n%s", code, stderr)
	}
	// A path works as well as a name.
	if code, _, stderr := runMain(t, "new", "copy2", "--from=pipeline:"+filepath.Join(pd, "orig.mmd")); code != 0 {
		t.Errorf("from a path: exit %d, stderr %q", code, stderr)
	}
}

func TestNew_FromTemplate(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, id := range templateList {
		name := "t-" + id
		if code, _, stderr := runMain(t, "new", name, "--from", "template:"+id); code != 0 {
			t.Fatalf("template %s: exit %d, stderr %q", id, code, stderr)
		}
		if code, _, stderr := runMain(t, "validate", "--strict", name); code != 0 {
			t.Errorf("template %s does not validate: exit %d\n%s", id, code, stderr)
		}
		if got := read(t, filepath.Join(".mill", "pipelines", name+".mmd")); strings.Contains(got, "{{name}}") {
			t.Errorf("template %s keeps {{name}}:\n%s", id, got)
		}
	}
	// No --from is the blank template.
	_, _, _ = runMain(t, "new", "plain")
	if a, b := read(t, ".mill/pipelines/plain.lua"), read(t, ".mill/pipelines/t-blank.lua"); a != strings.ReplaceAll(b, "t-blank", "plain") {
		t.Errorf("default is not template:blank")
	}
}

func TestNew_FromErrors(t *testing.T) {
	writeProject(t, "broken", "%% mill: 1\nflowchart TD\n    a[A]\n", "return { nodes = { a = { uses = \"nope\" } } }\n")
	cases := []struct {
		from, code string
		exit       int
	}{
		{"template:blnk", "M1305", 5},    // unknown template, with did-you-mean
		{"blank", "M1305", 5},            // no kind
		{"pipeline:missing", "M1201", 2}, // no such pipeline
		{"pipeline:broken", "M3010", 5},  // a copy must pass validate
	}
	for _, c := range cases {
		code, _, stderr := runMain(t, "new", "x", "--from", c.from)
		if code != c.exit || !strings.Contains(stderr, c.code) {
			t.Errorf("--from %s: exit %d, stderr %q; want %s", c.from, code, stderr, c.code)
		}
		if fileThere(filepath.Join(".mill", "pipelines", "x.mmd")) {
			t.Fatalf("--from %s wrote a file", c.from)
		}
	}
	if _, _, stderr := runMain(t, "new", "x", "--from", "template:blnk"); !strings.Contains(stderr, "blank") {
		t.Errorf("no did-you-mean: %q", stderr)
	}
}

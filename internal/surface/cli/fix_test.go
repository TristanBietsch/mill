package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

const fixMMD = "%% mill: 1\nflowchart LR\n    a[A] --> b[B]\n"

// fixLua has three typos, each with one close match: a key, a part and an
// input in an expression.
const fixLua = `return {
  pipeline = { inputs = { name = { type = "string", default = "x" } } },
  nodes = {
    a = { uses = "noop", timout = "5s" },
    b = { uses = "stdot", when = "${{ inputs.nme == 'x' }}" },
  },
}
`

// `mill validate --fix` applies every safe fix, one check at a time, says
// what it changed, and exits as validate would on the result (spec §7.8).
func TestValidate_Fix(t *testing.T) {
	writeProject(t, "p", fixMMD, fixLua)
	lua := filepath.Join(".mill", "pipelines", "p.lua")
	code, _, stderr := runMain(t, "validate", "--fix", "p")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	got := read(t, lua)
	for _, want := range []string{`timeout = "5s"`, `uses = "stdout"`, "inputs.name =="} {
		if !strings.Contains(got, want) {
			t.Errorf("not fixed: %s\n%s", want, got)
		}
	}
	for _, want := range []string{"fixed M3001", "fixed M3010", "fixed M3013", `"timout" → "timeout"`} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	// Nothing left to fix: the file stays as it is.
	if code, _, stderr := runMain(t, "validate", "--fix", "p"); code != 0 || strings.Contains(stderr, "fixed") {
		t.Errorf("second run: exit %d\n%s", code, stderr)
	}
}

// --code and --node apply only the fixes they name; the first error that
// does not match stops the run with its own code.
func TestValidate_FixFilters(t *testing.T) {
	writeProject(t, "p", fixMMD, fixLua)
	lua := filepath.Join(".mill", "pipelines", "p.lua")
	code, _, stderr := runMain(t, "validate", "--fix", "--code", "M3010", "p")
	if code != 5 || !strings.Contains(stderr, "M3001") || strings.Contains(stderr, "fixed") {
		t.Errorf("--code M3010 with M3001 first: exit %d\n%s", code, stderr)
	}
	if read(t, lua) != fixLua {
		t.Fatal("a filtered-out fix was applied")
	}
	code, _, stderr = runMain(t, "validate", "--fix", "--node", "a", "p")
	if code != 5 || !strings.Contains(stderr, "fixed M3001") || !strings.Contains(stderr, "error[M3010]") {
		t.Errorf("--node a: exit %d\n%s", code, stderr)
	}
	if got := read(t, lua); !strings.Contains(got, "timeout") || strings.Contains(got, `"stdout"`) {
		t.Errorf("--node a fixed the wrong nodes:\n%s", got)
	}
}

// A typo with two close matches is not safe: it is reported, not fixed.
func TestValidate_FixNeedsOneMatch(t *testing.T) {
	lua := "return { nodes = { a = { uses = \"noop\", mod = \"each\" } } }\n" // mode or model
	writeProject(t, "p", "%% mill: 1\nflowchart LR\n    a[A]\n", lua)
	code, _, stderr := runMain(t, "validate", "--fix", "p")
	if code != 5 || strings.Contains(stderr, "fixed") || !strings.Contains(stderr, "M3001") {
		t.Errorf("exit %d\n%s", code, stderr)
	}
}

func TestValidate_FixArgErrors(t *testing.T) {
	writeProject(t, "p", fixMMD, fixLua)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"validate", "--code", "M3001", "p"}, "M1308"},         // --code without --fix
		{[]string{"validate", "--node", "a", "p"}, "M1308"},             // --node without --fix
		{[]string{"validate", "--fix", "--code", "3001", "p"}, "M1305"}, // not a code
		{[]string{"validate", "--fix", "-"}, "M1308"},                   // stdin cannot be written
	}
	for _, c := range cases {
		code, _, stderr := runMain(t, c.args...)
		if code != 5 || !strings.Contains(stderr, c.want) {
			t.Errorf("%v: exit %d, stderr %q; want %s", c.args, code, stderr, c.want)
		}
	}
}

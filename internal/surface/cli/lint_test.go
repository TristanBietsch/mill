package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

// branchDrop is an `if` whose false port nothing reads: one M3030 warning.
const (
	branchDrop    = "%% mill: 1\nflowchart TD\n    src --> pick{pick}\n    pick -->|true| yes\n"
	branchDropLua = `return { nodes = {
  src = { uses = "sh", with = { run = "echo 1" } },
  pick = { uses = "if", with = { cond = "${{ item == 1 }}" } },
  yes = { uses = "map", with = { expr = "ok" } },
} }`
)

// TestLint_SameErrorAsRun: for every code lint can give before a run exists
// (review focus 2), lint and run report the same code, position and exit.
func TestLint_SameErrorAsRun(t *testing.T) {
	two := "%% mill: 1\nflowchart TD\n    a -->|maybe| b\n"
	cases := []struct{ code, mmd, lua string }{
		{"M3001", oneNode, oneSpec(`{ uses = "sh", cache = 3 }`)},
		{"M3010", oneNode, oneSpec(`{ uses = "http" }`)},
		{"M3011", two, `return { nodes = { a = { uses = "sh", with = { run = "echo 1" } }, b = { uses = "sh", with = { run = "cat" } } } }`},
		{"M3012", oneNode, oneSpec(`{ uses = "sh", with = { run = "echo ${{ nodes.zz.item }}" } }`)},
		{"M3013", oneNode, oneSpec(`{ uses = "sh", with = { run = "echo ${{ inputs.repo }}" } }`)},
	}
	type got struct {
		exit  int
		code  string
		where any
	}
	// errOf takes the error object from run's §29.3 line or lint's document.
	errOf := func(t *testing.T, stdout string) (code string, where any) {
		t.Helper()
		var v map[string]any
		if err := json.Unmarshal([]byte(stdout), &v); err != nil {
			t.Fatalf("stdout %q: %v", stdout, err)
		}
		if files, ok := v["files"].([]any); ok {
			v = files[0].(map[string]any)
		}
		v, _ = v["error"].(map[string]any)
		return v["code"].(string), v["where"]
	}
	check := func(t *testing.T, want string, runArgs, lintArgs []string) {
		t.Helper()
		var r, l got
		var out string
		r.exit, out, _ = runMain(t, runArgs...)
		r.code, r.where = errOf(t, out)
		l.exit, out, _ = runMain(t, lintArgs...)
		l.code, l.where = errOf(t, out)
		if r.code != want || !reflect.DeepEqual(r, l) {
			t.Errorf("run = %+v, lint = %+v, want both %s", r, l, want)
		}
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			file, _ := pipelineFile(t, c.mmd, c.lua)
			check(t, c.code, []string{"run", file, "--json"}, []string{"lint", file, "--json"})
		})
	}
	t.Run("M1201", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "nope.mmd")
		check(t, "M1201", []string{"run", file, "--json"}, []string{"lint", file, "--json"})
	})
	t.Run("M1308", func(t *testing.T) {
		check(t, "M1308", []string{"run", "--json"}, []string{"lint", "--json"})
	})
}

func TestLint_WarningExit0(t *testing.T) {
	file, _ := pipelineFile(t, branchDrop, branchDropLua)
	code, stdout, stderr := runMain(t, "lint", file)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "warning[M3030]") || !strings.Contains(stderr, `port "false" of node "pick"`) {
		t.Errorf("stderr lacks the M3030 warning:\n%s", stderr)
	}
	if !strings.HasSuffix(stderr, "1 file · 0 errors · 1 warning\n") {
		t.Errorf("stderr lacks the summary line:\n%s", stderr)
	}
}

func TestLint_StrictWarningExit5(t *testing.T) {
	file, _ := pipelineFile(t, branchDrop, branchDropLua)
	if code, _, stderr := runMain(t, "lint", "--strict", file); code != 5 {
		t.Fatalf("exit = %d, want 5; stderr:\n%s", code, stderr)
	}
	clean, _ := pipelineFile(t, oneNode, oneSpec(`{ uses = "sh", with = { run = "echo 1" } }`))
	if code, _, stderr := runMain(t, "lint", "--strict", clean); code != 0 {
		t.Fatalf("clean file: exit = %d, want 0; stderr:\n%s", code, stderr)
	}
}

func TestLint_MissingFileExit2(t *testing.T) {
	code, _, stderr := runMain(t, "lint", filepath.Join(t.TempDir(), "nope.mmd"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.HasPrefix(stderr, "error[M1201]") || !strings.HasSuffix(stderr, "1 file · 1 error · 0 warnings\n") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestLint_NoFileM1308(t *testing.T) {
	code, _, stderr := runMain(t, "lint")
	if code != 5 || !strings.HasPrefix(stderr, "error[M1308]") {
		t.Fatalf("exit = %d, stderr = %q; want 5 and M1308", code, stderr)
	}
	code, _, stderr = runMain(t, "lint", "--strcit")
	if code != 5 || !strings.HasPrefix(stderr, "error[M1301]") || !strings.Contains(stderr, "--strict") {
		t.Fatalf("exit = %d, stderr = %q; want 5, M1301 and a did-you-mean", code, stderr)
	}
}

func TestLint_JSONShape(t *testing.T) {
	warn, _ := pipelineFile(t, branchDrop, branchDropLua)
	missing := filepath.Join(t.TempDir(), "nope.mmd")
	code, stdout, stderr := runMain(t, "lint", warn, missing, "--json")
	if code != 2 {
		t.Errorf("exit = %d, want 2 (the first failing file's error)", code)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty with --json", stderr)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Errorf("stdout is not one line:\n%s", stdout)
	}
	var doc struct {
		Files []struct {
			File     string            `json:"file"`
			OK       bool              `json:"ok"`
			Error    *map[string]any   `json:"error"`
			Warnings []json.RawMessage `json:"warnings"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Files) != 2 {
		t.Fatalf("files = %d, want 2: %s", len(doc.Files), stdout)
	}
	f0, f1 := doc.Files[0], doc.Files[1]
	if f0.File != warn || !f0.OK || f0.Error != nil || len(f0.Warnings) != 1 ||
		!strings.Contains(string(f0.Warnings[0]), `"code":"M3030"`) {
		t.Errorf("file 0 = %+v", f0)
	}
	if f1.File != missing || f1.OK || f1.Error == nil || (*f1.Error)["code"] != "M1201" || len(f1.Warnings) != 0 {
		t.Errorf("file 1 = %+v", f1)
	}
	// Keys present even when empty, so scripts need no existence checks.
	if !strings.Contains(stdout, `"error":null`) || !strings.Contains(stdout, `"warnings":[]`) {
		t.Errorf("empty keys missing: %s", stdout)
	}
}

// TestLint_ExamplesClean: every shipped example lints with no error and no
// warning (open doubt 2).
func TestLint_ExamplesClean(t *testing.T) {
	files, err := filepath.Glob("../../../examples/*.mmd")
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	for _, f := range files {
		warnings, err := local.Lint(f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
		}
		for _, w := range warnings {
			t.Errorf("%s: %v", f, w)
		}
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestMainVersion(t *testing.T) {
	code, stdout, stderr := runMain(t, "--version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if want := "mill 0.0.0-dev\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestMainUnknownCommand(t *testing.T) {
	code, stdout, stderr := runMain(t, "nope")
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty (errors go to stderr)", stdout)
	}
	if want := `error[M1306]: unknown command "nope"`; !strings.HasPrefix(stderr, want) {
		t.Errorf("stderr = %q, want prefix %q", stderr, want)
	}
}

func TestMainRunNoFile(t *testing.T) {
	code, stdout, stderr := runMain(t, "run")
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.HasPrefix(stderr, "error[M1308]") {
		t.Errorf("stderr = %q, want M1308", stderr)
	}
}

// pipelineFile writes p.mmd and p.lua to a temp dir, points the data dir
// there and returns the .mmd path.
func pipelineFile(t *testing.T, mmd, lua string) (file, data string) {
	t.Helper()
	dir := t.TempDir()
	data = filepath.Join(dir, "data")
	t.Setenv("MILL_DATA_DIR", data)
	p := filepath.Join(dir, "p.mmd")
	if err := os.WriteFile(p, []byte(mmd), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "p.lua"), []byte(lua), 0o600); err != nil {
		t.Fatal(err)
	}
	return p, data
}

// oneNode is the diagram of a pipeline with one node, a.
const oneNode = "%% mill: 1\nflowchart TD\n    a\n"

// oneSpec is the spec file of oneNode with a's spec table.
func oneSpec(spec string) string { return "return { nodes = { a = " + spec + " } }\n" }

func TestMainRunExitCodes(t *testing.T) {
	ok := oneSpec(`{ uses = "sh", with = { run = "echo 1" } }`)
	failing := oneSpec(`{ uses = "sh", with = { run = "exit 4" } }`)
	typoDiagram := "%% mill: 1\nflowchart TD\n    a --> b\n"
	typo := `return { nodes = { a = { uses = "sh", with = { run = "exit 4" } }, b = { uses = "sh", with = { run = "echo ${{ nodes.aa.item }}" } } } }`
	cases := []struct {
		name, mmd, lua string
		args           []string
		want           int
		stderr         string
	}{
		{"done", oneNode, ok, nil, 0, "✓"},
		{"failed", oneNode, failing, nil, 1, "run dir: "},
		{"compile error", typoDiagram, typo, nil, 5, "error[M3012]"},
		{"unknown input", oneNode, ok, []string{"--input", "x=1"}, 5, "error[M1303]"},
		{"unknown flag", oneNode, ok, []string{"--nope"}, 5, "error[M1301]"},
		{"flag typo", oneNode, ok, []string{"--jsno"}, 5, "did you mean  --json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := pipelineFile(t, c.mmd, c.lua)
			code, _, stderr := runMain(t, append([]string{"run", p}, c.args...)...)
			if code != c.want {
				t.Errorf("exit code = %d, want %d\nstderr:\n%s", code, c.want, stderr)
			}
			if !strings.Contains(stderr, c.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, c.stderr)
			}
		})
	}
}

var (
	echoOnce sync.Once
	echoDir  string
	echoErr  error
)

// echoOnPath builds the echo agent once and sets PATH to it and /usr/bin:/bin.
func echoOnPath(t *testing.T) {
	t.Helper()
	echoOnce.Do(func() {
		echoDir, echoErr = os.MkdirTemp("", "mill-echo-agent")
		if echoErr != nil {
			return
		}
		out, err := exec.Command("go", "build", "-o", filepath.Join(echoDir, "mill-echo-agent"),
			"github.com/TristanBietsch/mill/internal/testutil/echoagent").CombinedOutput()
		if err != nil {
			echoErr = fmt.Errorf("go build echoagent: %w\n%s", err, out)
		}
	})
	if echoErr != nil {
		t.Fatal(echoErr)
	}
	t.Setenv("PATH", echoDir+string(os.PathListSeparator)+"/usr/bin:/bin") // never a dir that could hold the real claude
}

// A run that a token budget stopped exits 9 (§17.2); any other cancelled
// run exits 1.
func TestMainRunBudgetExit(t *testing.T) {
	agent := oneSpec(`{ uses = "agent", with = { agent = "echo", prompt = "a prompt that is longer than ten bytes, so the echo agent reports more than ten tokens" } }`)
	cases := []struct {
		name   string
		args   []string
		want   int
		stderr string
	}{
		{"over budget", []string{"--budget-tokens", "10"}, 9, "error[M4101]"},
		{"over budget, inline value", []string{"--budget-tokens=10"}, 9, "run dir: "},
		{"under budget", []string{"--budget-tokens", "1m"}, 0, "✓"},
		{"no budget", nil, 0, "✓"},
		{"bad value", []string{"--budget-tokens", "lots"}, 5, "error[M1305]"},
		{"zero", []string{"--budget-tokens", "0"}, 5, "error[M1305]"},
		{"missing value", []string{"--budget-tokens"}, 5, "error[M1308]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			echoOnPath(t)
			p, _ := pipelineFile(t, oneNode, agent)
			code, _, stderr := runMain(t, append([]string{"run", p}, c.args...)...)
			if code != c.want {
				t.Errorf("exit code = %d, want %d\nstderr:\n%s", code, c.want, stderr)
			}
			if !strings.Contains(stderr, c.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, c.stderr)
			}
		})
	}
}

// --local changes nothing in M1: the same exit codes and error.
func TestMainRunBudgetExit_Local(t *testing.T) {
	echoOnPath(t)
	p, _ := pipelineFile(t, oneNode, oneSpec(`{ uses = "agent", with = { agent = "echo", prompt = "a prompt that is longer than ten bytes, so the echo agent reports more than ten tokens" } }`))
	if code, _, stderr := runMain(t, "run", p, "--local", "--budget-tokens", "1k"); code != 0 {
		t.Fatalf("1k: exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	code, _, stderr := runMain(t, "run", p, "--local", "--budget-tokens", "10")
	if code != 9 || !strings.Contains(stderr, "M4101") {
		t.Errorf("exit code = %d, want 9 with M4101\nstderr:\n%s", code, stderr)
	}
}

// examples/budget-stop.mmd stops on its own budget: exit 9.
func TestMainRunBudgetStopExample(t *testing.T) {
	echoOnPath(t)
	t.Setenv("MILL_DATA_DIR", t.TempDir())
	code, _, stderr := runMain(t, "run", "../../../examples/budget-stop.mmd", "--local")
	if code != 9 || !strings.Contains(stderr, "M4101") {
		t.Errorf("exit code = %d, want 9 with M4101\nstderr:\n%s", code, stderr)
	}
}

func TestParseRun_Local(t *testing.T) {
	for _, args := range [][]string{{"--local", "p.mmd"}, {"p.mmd", "--local"}, {"p.mmd", "--input", "a=1", "--local"}} {
		f, err := parseRun(args)
		if err != nil || !f.local || f.file != "p.mmd" {
			t.Errorf("parseRun(%v) = %+v, %v; want local and the file", args, f, err)
		}
	}
	if f, err := parseRun([]string{"p.mmd"}); err != nil || f.local {
		t.Errorf("without the flag: %+v, %v", f, err)
	}
	_, err := parseRun([]string{"p.mmd", "--lokal"})
	e, ok := errs.As(err)
	if !ok || e.Code != "M1301" || len(e.Suggestions) == 0 || e.Suggestions[0] != "--local" {
		t.Errorf("--lokal: err = %v, want M1301 suggesting --local", err)
	}
}

func TestMainRunBudgetJSONRecord(t *testing.T) {
	echoOnPath(t)
	p, _ := pipelineFile(t, oneNode, oneSpec(`{ uses = "agent", with = { agent = "echo", prompt = "a prompt that is longer than ten bytes" } }`))
	code, stdout, _ := runMain(t, "run", p, "--budget-tokens", "10", "--json")
	if code != 9 {
		t.Fatalf("exit code = %d, want 9", code)
	}
	var rec struct {
		State, Reason string
		Error         struct{ Code, Class string }
	}
	if err := json.Unmarshal([]byte(stdout), &rec); err != nil {
		t.Fatalf("stdout is not one JSON record: %v\n%q", err, stdout)
	}
	if rec.State != "cancelled" || rec.Reason != "budget" || rec.Error.Code != "M4101" || rec.Error.Class != "budget" {
		t.Errorf("record = %+v", rec)
	}
}

func TestMainRunJSONRecordOnFailure(t *testing.T) {
	p, _ := pipelineFile(t, oneNode, oneSpec(`{ uses = "sh", with = { run = "exit 4" } }`))
	code, stdout, _ := runMain(t, "run", p, "--json")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	var rec struct {
		Run, Pipeline, State, Dir string
		Outputs                   map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &rec); err != nil {
		t.Fatalf("stdout is not one JSON record: %v\n%q", err, stdout)
	}
	if rec.State != "failed" || len(rec.Run) != 32 || rec.Pipeline != "p" || rec.Dir == "" {
		t.Errorf("record = %+v, want state failed, a 32-char run id, pipeline p and a dir", rec)
	}
}

func TestParseInputValue(t *testing.T) {
	cases := map[string]any{
		"2":        json.Number("2"),
		"hello":    "hello",
		`"quoted"`: "quoted",
		"true":     true,
		"1 2":      "1 2",
		"":         "",
		`{"a":1}`:  map[string]any{"a": json.Number("1")},
		"~/code/x": "~/code/x",
	}
	for in, want := range cases {
		if got := parseInputValue(in); !reflect.DeepEqual(got, want) {
			t.Errorf("parseInputValue(%q) = %#v, want %#v", in, got, want)
		}
	}
}

func TestMainNoArgs(t *testing.T) {
	code, _, stderr := runMain(t)
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if !strings.HasPrefix(stderr, "error[M1308]") {
		t.Errorf("stderr = %q, want an M1308 error", stderr)
	}
}

// Exit codes follow the error class (spec §29.6): not_found is 2, user is 5.
func TestMainExitCodeFollowsClass(t *testing.T) {
	cases := []struct {
		args []string
		want int
		code string
	}{
		{[]string{"run", filepath.Join(t.TempDir(), "nope.mmd")}, 2, "M1201"},
		{[]string{"explain", "M9999"}, 2, "M1310"},
		{[]string{"rnu"}, 5, "M1306"},
		{[]string{"run"}, 5, "M1308"},
		{[]string{"run", "a.mmd", "b.mmd"}, 5, "M1312"},
	}
	for _, c := range cases {
		code, _, stderr := runMain(t, c.args...)
		if code != c.want || !strings.HasPrefix(stderr, "error["+c.code+"]") {
			t.Errorf("%v: exit %d, want %d; stderr %q, want %s", c.args, code, c.want, stderr, c.code)
		}
	}
}

// TestNoDirectWrites keeps output in cli/core: no file of this package
// formats into a stream itself (layers.md §3 rule 7). forbidigo covers
// fmt.Print and os.Stdout; this covers writes through injected writers.
func TestNoDirectWrites(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, "fmt.Fprint") || strings.Contains(line, "io.WriteString") {
				t.Errorf("%s:%d writes to a stream directly; use core.IO", f, i+1)
			}
		}
	}
}

// A bad setting stops `mill run` before anything runs, names the variable
// and exits 5 (class user).
func TestRun_BadSettingExits5(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURRENT_AGENTS", "0")
	p, _ := pipelineFile(t, oneNode, oneSpec(`{ uses = "sh", with = { run = "echo 1" } }`))
	code, stdout, stderr := runMain(t, "run", p)
	if code != 5 || !strings.HasPrefix(stderr, "error[M8002]") || !strings.Contains(stderr, "MILL_MAX_CONCURRENT_AGENTS") {
		t.Fatalf("exit %d, stderr %q, want 5 and M8002 naming the variable", code, stderr)
	}
	if stdout != "" || strings.Contains(stderr, "run dir") {
		t.Errorf("stdout %q stderr %q, want nothing run", stdout, stderr)
	}
}

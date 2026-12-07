//go:build unix

package cmd_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
	"github.com/TristanBietsch/mill/internal/parts/builtin/cmd"
	"github.com/TristanBietsch/mill/internal/proc"
)

var env = proc.StepEnv("rid", "n", nil)

// with builds a `with` map from key, value pairs.
func with(kv ...any) map[string]any {
	m := map[string]any{}
	for len(kv) >= 2 {
		m[kv[0].(string)] = kv[1]
		kv = kv[2:]
	}
	return m
}

func call(p partproto.Part, w map[string]any, in ...string) (conformance.Result, error) {
	return conformance.Call(context.Background(), p, conformance.Case{With: w, Env: env, In: conformance.Items(in...)})
}

func wantCode(t *testing.T, err error, code, contains string) {
	t.Helper()
	e, ok := errs.As(err)
	if !ok || e.Code != code || !strings.Contains(e.Message, contains) {
		t.Fatalf("err = %v, want %s containing %q", err, code, contains)
	}
}

func TestExec_Filter(t *testing.T) {
	res, err := call(cmd.NewExec(clock.Real{}), with("argv", []any{"cat"}), `{"a":1}`, `2`)
	if err != nil || len(res.Items) != 2 || string(res.Items[0]) != `{"a":1}` {
		t.Fatalf("items %q err %v", res.Items, err)
	}
}

// An argument is passed as is: shell syntax in it is never run.
func TestExec_NoShell(t *testing.T) {
	t.Cleanup(func() { _ = exec.Command("pkill", "-KILL", "-f", "sleep 313").Run() })
	p := cmd.NewExec(clock.Real{})
	c := conformance.Case{With: with("argv", []any{"printf", "%s\n", "$(sleep 313); `id` && x"}), Env: env, IO: "text"}
	res, err := conformance.Call(context.Background(), p, c)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if len(res.Items) != 1 || json.Unmarshal(res.Items[0], &got) != nil || got != "$(sleep 313); `id` && x" {
		t.Fatalf("items %q", res.Items)
	}
}

func TestExec_ArgvRules(t *testing.T) {
	p := cmd.NewExec(clock.Real{})
	_, err := call(p, with())
	wantCode(t, err, "M5201", `"argv" is required`)
	_, err = call(p, with("argv", "ls -l"))
	wantCode(t, err, "M5201", "non-empty list")
	_, err = call(p, with("argv", []any{"echo", map[string]any{}}))
	wantCode(t, err, "M5201", "entry 2")
	// Numbers are written as text.
	res, err := call(p, with("argv", []any{"echo", int64(42)}))
	if err != nil || len(res.Items) != 1 || string(res.Items[0]) != "42" {
		t.Fatalf("items %q err %v", res.Items, err)
	}
}

func TestExec_ExitCodes(t *testing.T) {
	p := cmd.NewExec(clock.Real{})
	res, err := call(p, with("argv", []any{"sh", "-c", "exit 3"}))
	wantCode(t, err, "M5201", "exit 3")
	if res.ExitCode != 3 {
		t.Errorf("exit code %d", res.ExitCode)
	}
	if _, err = call(p, with("argv", []any{"sh", "-c", "exit 3"}, "ok_codes", []any{0, 3})); err != nil {
		t.Errorf("ok_codes: %v", err)
	}
	_, err = call(p, with("argv", []any{"no-such-program-xyz"}))
	wantCode(t, err, "M5201", "cannot start")
}

type checkItem struct {
	Passed   bool   `json:"passed"`
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output"`
}

func checkOut(t *testing.T, res conformance.Result, port string) checkItem {
	t.Helper()
	other := map[string]string{"true": "false", "false": "true"}[port]
	if len(res.Ports[port]) != 1 || len(res.Ports[other]) != 0 || len(res.Items) != 0 {
		t.Fatalf("ports = %v, want one item on %s only", res.Ports, port)
	}
	var it checkItem
	if err := json.Unmarshal(res.Ports[port][0], &it); err != nil {
		t.Fatal(err)
	}
	return it
}

func TestCheck_PassAndFail(t *testing.T) {
	p := cmd.NewCheck(clock.Real{})
	res, err := call(p, with("sh", "echo building; echo warn >&2"))
	if err != nil {
		t.Fatal(err)
	}
	if it := checkOut(t, res, "true"); !it.Passed || it.ExitCode != 0 || !strings.Contains(it.Output, "building") || !strings.Contains(it.Output, "warn") {
		t.Errorf("item %+v", it)
	}

	// A failing command is a result, not a node failure.
	res, err = call(p, with("sh", "echo FAIL: TestX; exit 2"))
	if err != nil {
		t.Fatalf("a failed check must not fail the node: %v", err)
	}
	if it := checkOut(t, res, "false"); it.Passed || it.ExitCode != 2 || !strings.Contains(it.Output, "FAIL: TestX") {
		t.Errorf("item %+v", it)
	}

	res, err = call(p, with("argv", []any{"sh", "-c", "exit 2"}, "ok_codes", []any{2}))
	if err != nil || !checkOut(t, res, "true").Passed {
		t.Errorf("ok_codes: err %v", err)
	}
}

func TestCheck_Dir(t *testing.T) {
	dir := t.TempDir()
	res, err := call(cmd.NewCheck(clock.Real{}), with("sh", "pwd", "dir", dir))
	if err != nil {
		t.Fatal(err)
	}
	if it := checkOut(t, res, "true"); !strings.Contains(it.Output, dir) {
		t.Errorf("ran in %q, want %q", it.Output, dir)
	}
	_, err = call(cmd.NewCheck(clock.Real{}), with("sh", "pwd", "dir", dir+"/nope"))
	wantCode(t, err, "M5201", "does not exist")
}

func TestCheck_ConfigRules(t *testing.T) {
	p := cmd.NewCheck(clock.Real{})
	_, err := call(p, with())
	wantCode(t, err, "M5201", `"sh" or "argv" is required`)
	_, err = call(p, with("sh", "true", "argv", []any{"true"}))
	wantCode(t, err, "M5201", "not both")
	_, err = call(p, with("argv", []any{"no-such-program-xyz"}))
	wantCode(t, err, "M5201", "cannot start")
}

func TestCheck_OutputTail(t *testing.T) {
	res, err := call(cmd.NewCheck(clock.Real{}), with("sh", "yes line | head -n 20000; echo LAST"))
	if err != nil {
		t.Fatal(err)
	}
	it := checkOut(t, res, "true")
	if len(it.Output) > 64<<10 || !strings.HasSuffix(it.Output, "LAST\n") || !strings.HasPrefix(it.Output, "line\n") {
		t.Errorf("output is %d bytes, starts %q", len(it.Output), it.Output[:10])
	}
}

// stdout and stderr both feed the check's one output buffer from two copy
// goroutines; with log sinks set, that must not race (run with -race).
func TestCheck_StdoutStderrNoRace(t *testing.T) {
	var logOut, logErr bytes.Buffer
	c := conformance.Case{
		With: with("sh", "i=0; while [ $i -lt 300 ]; do echo out; echo err >&2; i=$((i+1)); done"),
		Env:  env, LogOut: &logOut, LogErr: &logErr,
	}
	res, err := conformance.Call(context.Background(), cmd.NewCheck(clock.Real{}), c)
	if err != nil {
		t.Fatal(err)
	}
	if it := checkOut(t, res, "true"); strings.Count(it.Output, "out\n")+strings.Count(it.Output, "err\n") != 600 {
		t.Errorf("output has %d bytes, want 300 out and 300 err lines", len(it.Output))
	}
}

func TestCancelKillsGroup(t *testing.T) {
	t.Cleanup(func() { _ = exec.Command("pkill", "-KILL", "-f", "sleep 317").Run() })
	for name, c := range map[string]struct {
		part partproto.Part
		with map[string]any
	}{
		"exec":  {cmd.NewExec(clock.Real{}), with("argv", []any{"sh", "-c", "sleep 317 & sleep 317"})},
		"check": {cmd.NewCheck(clock.Real{}), with("sh", "sleep 317 & sleep 317")},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		rec := conformance.NewRecorder()
		s, err := c.part.Open(ctx, partproto.OpenRequest{With: c.with, Env: env}, rec)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { _ = s.EndOfInput(ctx); close(done) }()
		waitFor(t, "sleep 317")
		cancel()
		<-done
		if _, f := rec.Outcome(); f == nil || f.Class != errs.ClassCancelled {
			t.Errorf("%s: fail = %+v, want class cancelled", name, f)
		}
		if out, _ := exec.Command("pgrep", "-f", "sleep 317").Output(); len(out) != 0 {
			t.Errorf("%s: children left behind: %s", name, out)
		}
	}
}

// waitFor blocks until a process matching pattern exists.
func waitFor(t *testing.T, pattern string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if out, _ := exec.Command("pgrep", "-f", pattern).Output(); len(out) != 0 {
			return
		}
		<-clock.Real{}.After(10_000_000) // 10 ms
	}
	t.Fatalf("no process matching %q started", pattern)
}

func TestConformance(t *testing.T) {
	conformance.Run(t, cmd.NewExec(clock.Real{}), conformance.Case{With: with("argv", []any{"cat"}), Env: env, In: conformance.Items("1")})
	conformance.Run(t, cmd.NewCheck(clock.Real{}), conformance.Case{With: with("sh", "true"), Env: env})
}

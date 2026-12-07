//go:build unix

package sh_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
	"github.com/TristanBietsch/mill/internal/parts/builtin/sh"
	"github.com/TristanBietsch/mill/internal/proc"
)

// tcall is one invocation of the part under test.
type tcall struct {
	IO     string
	With   map[string]any
	Env    []string
	Input  []string
	Stdout io.Writer
	Stderr io.Writer
}

func call(mode, run string, input ...string) tcall {
	return tcall{IO: mode, With: map[string]any{"run": run}, Env: proc.StepEnv("rid", "n", nil), Input: input}
}

func items(res conformance.Result) []string {
	var out []string
	for _, it := range res.Items {
		out = append(out, string(it))
	}
	return out
}

func run(t *testing.T, c tcall) (conformance.Result, error) {
	t.Helper()
	return runCtx(context.Background(), c)
}

func runCtx(ctx context.Context, c tcall) (conformance.Result, error) {
	rec := conformance.NewRecorder()
	p := sh.New(clock.Real{})
	s, err := p.Open(ctx, partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: "rid", Node: "n", NodeRun: "n@1", Attempt: 1},
		With:    c.With, IO: c.IO, Env: c.Env, Stdout: c.Stdout, Stderr: c.Stderr,
	}, rec)
	if err != nil {
		return conformance.Result{}, err
	}
	defer func() { _ = s.Close() }()
	for _, it := range conformance.Items(c.Input...) {
		_ = s.Item(ctx, it)
	}
	_ = s.EndOfInput(ctx)
	var res conformance.Result
	for _, e := range rec.Items() {
		res.Items = append(res.Items, e.Item.Data)
	}
	d, f := rec.Outcome()
	if f != nil {
		res.ExitCode = f.ExitCode
		if f.Class == errs.ClassCancelled && ctx.Err() != nil {
			return res, ctx.Err()
		}
		return res, f.Err("n")
	}
	if d != nil {
		res.ExitCode = d.ExitCode
	}
	return res, nil
}

func wantItems(t *testing.T, res conformance.Result, want ...string) {
	t.Helper()
	got := items(res)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("items = %q, want %q", got, want)
	}
}

func wantM5201(t *testing.T, err error) *errs.Error {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M5201" {
		t.Fatalf("err = %v, want *errs.Error M5201", err)
	}
	return e
}

func TestShPlain(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed")
	}
	res, err := run(t, call("plain", "jq -c '{m: (.n*10)}'", `{"n":1}`, `{"n":2}`))
	if err != nil {
		t.Fatal(err)
	}
	wantItems(t, res, `{"m":10}`, `{"m":20}`)
}

func TestShDefaultIOIsPlain(t *testing.T) {
	res, err := run(t, call("", "cat", `{"n":1}`))
	if err != nil {
		t.Fatal(err)
	}
	wantItems(t, res, `{"n":1}`)
}

func TestShText(t *testing.T) {
	res, err := run(t, call("text", "tr a-z A-Z", `"a"`, `"b"`))
	if err != nil {
		t.Fatal(err)
	}
	wantItems(t, res, `"A"`, `"B"`)
}

func TestShNoTrailingNewline(t *testing.T) {
	res, err := run(t, call("plain", `printf '{"x":1}'`))
	if err != nil {
		t.Fatal(err)
	}
	wantItems(t, res, `{"x":1}`)
}

func TestShBlankLinesSkipped(t *testing.T) {
	res, err := run(t, call("plain", `printf '{"x":1}\n\n  \n{"y":2}\n'`))
	if err != nil {
		t.Fatal(err)
	}
	wantItems(t, res, `{"x":1}`, `{"y":2}`)
}

func TestShLongLine(t *testing.T) {
	// Longer than bufio.Scanner's 64 KiB default token.
	res, err := run(t, call("text", `head -c 300000 /dev/zero | tr '\0' x`))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || len(res.Items[0]) != 300002 {
		t.Fatalf("got %d items", len(res.Items))
	}
}

func TestShNonJSON(t *testing.T) {
	_, err := run(t, call("plain", "echo hello"))
	e := wantM5201(t, err)
	for _, want := range []string{"line 1", `"n"`} {
		if !strings.Contains(e.Message, want) {
			t.Errorf("message %q missing %q", e.Message, want)
		}
	}
	if !strings.Contains(strings.Join(e.Help, "; "), "io: text") {
		t.Errorf("help %q missing %q", strings.Join(e.Help, "; "), "io: text")
	}
}

// A step's output can hold secrets: the error names the line and the log
// file, never the line's text (it reaches events.jsonl and the terminal).
func TestShNonJSONKeepsOutputOutOfError(t *testing.T) {
	_, err := run(t, call("plain", `echo '{"ok":1}'; echo token=s3cr3t-value`))
	e := wantM5201(t, err)
	if !strings.Contains(e.Message, "line 2") {
		t.Errorf("message %q missing line 2", e.Message)
	}
	if all := string(errs.JSON(e)) + errs.Human(e); strings.Contains(all, "s3cr3t") {
		t.Errorf("error quotes the output: %s", all)
	}
	if !strings.Contains(strings.Join(e.Help, "; "), "logs/n@1.out.log") {
		t.Errorf("help %q does not name the log file", e.Help)
	}
}

// Captured stdout is capped: a step that never stops printing fails with a
// coded error instead of exhausting memory.
func TestShOutputCapped(t *testing.T) {
	_, err := run(t, call("text", "yes"))
	e := wantM5201(t, err)
	if !strings.Contains(e.Message, "64 MiB") {
		t.Errorf("message %q does not name the cap", e.Message)
	}
}

func TestShExitCode(t *testing.T) {
	_, err := run(t, call("plain", "exit 3"))
	e := wantM5201(t, err)
	if !strings.Contains(e.Message, "exit 3") {
		t.Errorf("message %q missing %q", e.Message, "exit 3")
	}

	c := call("plain", "exit 3")
	c.With["ok_codes"] = []any{0, 3}
	res, err := run(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", res.ExitCode)
	}

	c.With["ok_codes"] = []int{0, 3}
	if _, err := run(t, c); err != nil {
		t.Fatalf("[]int ok_codes: %v", err)
	}
}

func TestShDirTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	c := call("text", "pwd")
	c.With["dir"] = "~/"
	res, err := run(t, c)
	if err != nil {
		t.Fatal(err)
	}
	// pwd may print a symlink-resolved or logical path; compare resolved.
	if len(res.Items) != 1 {
		t.Fatalf("items = %q", items(res))
	}
	var got string
	if err := json.Unmarshal(res.Items[0], &got); err != nil {
		t.Fatal(err)
	}
	if got != home {
		t.Fatalf("pwd = %q, want %q", got, home)
	}

	c.With["dir"] = "~/no-such-dir-xyz"
	_, err = run(t, c)
	e := wantM5201(t, err)
	if !strings.Contains(e.Message, `dir "`) || !strings.Contains(e.Message, "no-such-dir-xyz") || !strings.Contains(e.Message, `" does not exist`) {
		t.Errorf("message = %q", e.Message)
	}
}

// Call.Env's HOME wins over the process HOME (R5: exactly Call.Env).
func TestShDirTildeUsesStepEnvHome(t *testing.T) {
	stepHome := t.TempDir()
	t.Setenv("HOME", t.TempDir()) // a different process HOME
	c := call("text", "pwd")
	c.Env = proc.StepEnv("rid", "n", map[string]string{"HOME": stepHome})
	c.With["dir"] = "~"
	res, err := run(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %q", items(res))
	}
	var got string
	if err := json.Unmarshal(res.Items[0], &got); err != nil {
		t.Fatal(err)
	}
	gotR, err1 := filepath.EvalSymlinks(got)
	wantR, err2 := filepath.EvalSymlinks(stepHome)
	if err1 != nil || err2 != nil || gotR != wantR {
		t.Fatalf("pwd = %q, want step-env HOME %q", got, stepHome)
	}
}

// With no HOME in Call.Env, "~" is an error, never the process HOME.
func TestShDirTildeNoStepHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // a fallback to the process env would succeed
	for _, dir := range []string{"~", "~/", "~/sub"} {
		c := call("text", "pwd")
		c.Env = []string{"PATH=/usr/bin:/bin"}
		c.With["dir"] = dir
		_, err := run(t, c)
		e := wantM5201(t, err)
		if !strings.Contains(e.Message, `cannot expand "~": HOME is not set in the step environment`) {
			t.Errorf("dir %q: message = %q", dir, e.Message)
		}
		if strings.Join(e.Help, "; ") != "pass HOME through the step environment allowlist" {
			t.Errorf("dir %q: help = %q", dir, strings.Join(e.Help, "; "))
		}
	}
}

func TestShEnvAllowlist(t *testing.T) {
	t.Setenv("SECRET_X", "1")
	res, err := run(t, call("text", "env"))
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(items(res), "\n")
	if strings.Contains(out, "SECRET_X") {
		t.Fatalf("env leaked SECRET_X:\n%s", out)
	}
	if !strings.Contains(out, "MILL_NODE_ID=n") {
		t.Fatalf("env missing MILL_NODE_ID:\n%s", out)
	}
}

func TestShNilEnvIsEmpty(t *testing.T) {
	t.Setenv("SECRET_X", "1")
	c := call("text", "/usr/bin/env")
	c.Env = nil
	res, err := run(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(items(res), "\n"), "SECRET_X") {
		t.Fatal("nil Call.Env fell back to the process environment")
	}
}

func TestShLogSinks(t *testing.T) {
	var so, se bytes.Buffer
	c := call("text", "echo out; echo err >&2")
	c.Stdout, c.Stderr = &so, &se
	if _, err := run(t, c); err != nil {
		t.Fatal(err)
	}
	if so.String() != "out\n" || se.String() != "err\n" {
		t.Fatalf("stdout %q stderr %q", so.String(), se.String())
	}
}

func TestShMissingRun(t *testing.T) {
	c := call("plain", "")
	delete(c.With, "run")
	_, err := run(t, c)
	_ = wantM5201(t, err)
}

func TestShCancel(t *testing.T) {
	t.Cleanup(func() { _ = exec.Command("pkill", "-KILL", "-f", "sleep 307").Run() })

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := runCtx(ctx, call("plain", "sleep 307 & sleep 307"))
	if err == nil {
		t.Fatal("want error on cancel")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("took %v, want < 6s", d)
	}
	if out, _ := exec.Command("pgrep", "-f", "sleep 307").Output(); len(bytes.TrimSpace(out)) != 0 {
		t.Fatalf("orphan sleep 307 left: %s", out)
	}
}

func TestConformance(t *testing.T) {
	conformance.Run(t, sh.New(clock.Real{}), conformance.Case{
		With: map[string]any{"run": "cat"}, Env: proc.StepEnv("rid", "n", nil),
		In: conformance.Items(`{"a":1}`, `2`),
	})
}

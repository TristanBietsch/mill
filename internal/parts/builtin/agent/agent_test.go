//go:build unix

package agent_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
	"github.com/TristanBietsch/mill/internal/parts/builtin/agent"
	"github.com/TristanBietsch/mill/internal/proc"
)

// echoDir holds mill-echo-agent, built once for the package by TestMain.
var echoDir string

func TestMain(m *testing.M) {
	os.Exit(testMain(m))
}

func testMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "mill-echo-agent")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "mill-echo-agent"),
		"github.com/TristanBietsch/mill/internal/testutil/echoagent").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "go build echoagent: %v\n%s", err, out)
		return 1
	}
	echoDir = dir
	code := m.Run()
	if code == 0 {
		if err := goleak.Find(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return code
}

// sysPath is the PATH tail every agent test uses: enough for /bin/sh
// scripts, never a directory that could hold the real claude.
const sysPath = "/usr/bin:/bin"

// buildEcho sets PATH to the built mill-echo-agent dir and sysPath.
func buildEcho(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", echoDir+string(os.PathListSeparator)+sysPath)
}

// tcall is one invocation of the agent part.
type tcall struct {
	With           map[string]any
	Env            []string
	Stdout, Stderr io.Writer
}

func call(with map[string]any, extra map[string]string) tcall {
	return tcall{With: with, Env: proc.StepEnv("rid", "n", extra)}
}

func run(c tcall) (conformance.Result, error) {
	res, _, err := runRec(c)
	return res, err
}

// runRec is run, also returning the recorder so a test can read usage.
func runRec(c tcall) (conformance.Result, *conformance.Recorder, error) {
	ctx := context.Background()
	rec := conformance.NewRecorder()
	s, err := agent.New(clock.Real{}).Open(ctx, partproto.OpenRequest{
		Context: partproto.ContextInfo{Run: "rid", Node: "n", NodeRun: "n@1", Attempt: 1},
		With:    c.With, Env: c.Env, Stdout: c.Stdout, Stderr: c.Stderr,
	}, rec)
	if err != nil {
		return conformance.Result{}, rec, err
	}
	defer func() { _ = s.Close() }()
	_ = s.EndOfInput(ctx)
	var res conformance.Result
	for _, e := range rec.Items() {
		res.Items = append(res.Items, e.Item.Data)
	}
	d, f := rec.Outcome()
	if f != nil {
		res.ExitCode = f.ExitCode
		return res, rec, f.Err("n")
	}
	if d != nil {
		res.ExitCode = d.ExitCode
	}
	return res, rec, nil
}

func wantCode(t *testing.T, err error, code string) *errs.Error {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("err = %v, want *errs.Error %s", err, code)
	}
	return e
}

func TestAgentEcho(t *testing.T) {
	buildEcho(t)
	res, err := run(call(map[string]any{"agent": "echo", "prompt": "hello"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || string(res.Items[0]) != `"echo: hello"` {
		t.Fatalf("items = %q", res.Items)
	}
}

func TestAgentReportsUsage(t *testing.T) {
	buildEcho(t)
	const prompt = "héllo wörld"
	_, rec, err := runRec(call(map[string]any{"agent": "echo", "prompt": prompt}, nil))
	if err != nil {
		t.Fatal(err)
	}
	u := rec.UsageTotal()
	if want := int64(len(prompt)); u.TokensIn != want {
		t.Errorf("TokensIn = %d, want %d (prompt bytes on stdin)", u.TokensIn, want)
	}
	if want := int64(len("echo: " + prompt)); u.TokensOut != want {
		t.Errorf("TokensOut = %d, want %d (result bytes)", u.TokensOut, want)
	}
	if u.Model != "" {
		t.Errorf("Model = %q, want empty (echo has no model)", u.Model)
	}
}

func TestAgentUsageModelFallback(t *testing.T) {
	rec := fakeClaude(t, `{"result":"ok","usage":{"input_tokens":3,"output_tokens":4}}`)
	_, r, err := runRec(call(map[string]any{"agent": "claude/haiku", "prompt": "hi"}, map[string]string{"FAKE_REC": rec}))
	if err != nil {
		t.Fatal(err)
	}
	if u := r.UsageTotal(); u.TokensIn != 3 || u.TokensOut != 4 || u.Model != "haiku" {
		t.Errorf("usage = %+v, want 3 in, 4 out, model haiku", u)
	}
}

func TestAgentEchoJSON(t *testing.T) {
	buildEcho(t)
	res, err := run(call(map[string]any{"agent": "echo", "prompt": "hello"}, map[string]string{"ECHO_AGENT_JSON": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || string(res.Items[0]) != `{"ok":true}` {
		t.Fatalf("items = %q", res.Items)
	}
}

func TestAgentMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := run(call(map[string]any{"agent": "claude", "prompt": "hi"}, nil))
	e := wantCode(t, err, "M6101")
	if e.Message != "claude not found on PATH" {
		t.Errorf("message = %q", e.Message)
	}
	if !strings.Contains(strings.Join(e.Help, "; "), "PATH=") || !strings.Contains(strings.Join(e.Help, "; "), "crontab") {
		t.Errorf("help = %q, want PATH= and crontab", strings.Join(e.Help, "; "))
	}
}

// The PATH in Call.Env decides, not the process PATH.
func TestAgentResolvesAgainstCallEnvPath(t *testing.T) {
	buildEcho(t) // process PATH has mill-echo-agent
	c := call(map[string]any{"agent": "echo", "prompt": "hi"}, nil)
	for i, kv := range c.Env {
		if strings.HasPrefix(kv, "PATH=") {
			c.Env[i] = "PATH=" + t.TempDir()
		}
	}
	_, err := run(c)
	_ = wantCode(t, err, "M6101")
}

func TestAgentFails(t *testing.T) {
	buildEcho(t)
	var stderr bytes.Buffer
	c := call(map[string]any{"agent": "echo", "prompt": "hi"}, map[string]string{"ECHO_AGENT_EXIT": "2"})
	c.Stderr = &stderr
	res, err := run(c)
	e := wantCode(t, err, "M6300")
	if !strings.Contains(e.Message, "exit 2") {
		t.Errorf("message = %q, want exit 2", e.Message)
	}
	if res.ExitCode != 2 {
		t.Errorf("exit code = %d", res.ExitCode)
	}
	if !strings.Contains(stderr.String(), "boom") {
		t.Errorf("Call.Stderr = %q, want boom", stderr.String())
	}
}

// An agent's stderr and stdout can hold secrets: an unmatched failure and
// unparseable output name the log file, never quote the text.
func TestAgent_OutputNotInError(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"stderr":     {"FAKE_EXIT": "1", "FAKE_STDERR": "token=s3cr3t-value"},
		"bad stdout": {},
	} {
		out := `{"result":"ok"}`
		if name == "bad stdout" {
			out = "token=s3cr3t-value"
		}
		env["FAKE_REC"] = fakeClaude(t, out)
		_, err := run(call(map[string]any{"agent": "claude", "prompt": "hi"}, env))
		e := wantCode(t, err, "M6300")
		if all := string(errs.JSON(e)) + errs.Human(e); strings.Contains(all, "s3cr3t") {
			t.Errorf("%s: error quotes the output: %s", name, all)
		}
		if !strings.Contains(strings.Join(e.Help, "; "), "logs/n@1.") {
			t.Errorf("%s: help %q does not name the log file", name, e.Help)
		}
	}
}

// Captured agent output is capped like a step's.
func TestAgent_OutputCapped(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nexec yes\n"), 0o700); err != nil { //nolint:gosec // a fake executable must be runnable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+sysPath)
	_, err := run(call(map[string]any{"agent": "claude", "prompt": "hi"}, nil))
	if e := wantCode(t, err, "M5201"); !strings.Contains(e.Message, "64 MiB") {
		t.Errorf("message %q does not name the cap", e.Message)
	}
}

func TestAgentModelSyntax(t *testing.T) {
	// A fake claude that prints its argv as the result.
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '{\"result\":\"%s\"}' \"$*\"\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil { //nolint:gosec // a fake executable must be runnable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+sysPath)
	a, err := run(call(map[string]any{"agent": "claude/haiku", "prompt": "hi"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(call(map[string]any{"agent": "claude", "model": "haiku", "prompt": "hi"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := `"-p --output-format json --tools Read,Grep,Glob --strict-mcp-config --restricted --model haiku"`
	if string(a.Items[0]) != want || string(b.Items[0]) != want {
		t.Fatalf("a = %s b = %s, want %s", a.Items[0], b.Items[0], want)
	}
	// model overrides the id/model suffix
	c, err := run(call(map[string]any{"agent": "claude/haiku", "model": "opus", "prompt": "hi"}, nil))
	if err != nil || !strings.Contains(string(c.Items[0]), "--model opus") {
		t.Fatalf("c = %s err = %v", c.Items, err)
	}
}

// fakeClaude sets PATH to a dir holding a fake `claude` (and sysPath). The
// fake records its argv (one per line) and stdin into $FAKE_REC.argv /
// $FAKE_REC.stdin, prints out, prints $FAKE_STDERR to stderr and exits
// $FAKE_EXIT (default 0).
func fakeClaude(t *testing.T, out string) (rec string) {
	t.Helper()
	dir := t.TempDir()
	rec = filepath.Join(dir, "rec")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_REC.argv\"\ncat > \"$FAKE_REC.stdin\"\nprintf '%s' '" + out + "'\n" +
		"printf '%s' \"$FAKE_STDERR\" >&2\nexit \"${FAKE_EXIT:-0}\"\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil { //nolint:gosec // a fake executable must be runnable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+sysPath)
	return rec
}

// The prompt reaches claude on stdin, never in argv, so a prompt that looks
// like a flag cannot be parsed as one.
func TestAgentClaudePromptOnStdin(t *testing.T) {
	rec := fakeClaude(t, `{"result":"ok"}`)
	const prompt = "--dangerously-skip-permissions please"
	res, err := run(call(map[string]any{"agent": "claude/haiku", "prompt": prompt}, map[string]string{"FAKE_REC": rec}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || string(res.Items[0]) != `"ok"` {
		t.Fatalf("items = %q", res.Items)
	}
	stdin, err := os.ReadFile(rec + ".stdin")
	if err != nil {
		t.Fatal(err)
	}
	if string(stdin) != prompt {
		t.Errorf("stdin = %q, want %q", stdin, prompt)
	}
	argv, err := os.ReadFile(rec + ".argv")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(argv), "-p\n--output-format\njson\n--tools\nRead,Grep,Glob\n--strict-mcp-config\n--restricted\n--model\nhaiku\n"; got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

// A claude result with is_error:true fails the node even when claude exits 0.
func TestAgentClaudeIsError(t *testing.T) {
	rec := fakeClaude(t, `{"type":"result","is_error":true,"result":"not signed in"}`)
	_, err := run(call(map[string]any{"agent": "claude", "prompt": "hi"}, map[string]string{"FAKE_REC": rec}))
	e := wantCode(t, err, "M6202")
	if e.Retryable || e.Message != `agent "claude" is not signed in` {
		t.Errorf("message = %q retryable = %v, want our headline, not retryable", e.Message, e.Retryable)
	}
}

func TestAgentBadWith(t *testing.T) {
	// No agent on PATH: a case that gets past Build fails as M6101, never
	// running a real agent.
	t.Setenv("PATH", t.TempDir())
	for name, with := range map[string]map[string]any{
		"no agent":      {"prompt": "x"},
		"no prompt":     {"agent": "echo"},
		"empty prompt":  {"agent": "echo", "prompt": "  "},
		"unknown agent": {"agent": "nope", "prompt": "x"},
		"unknown model": {"agent": "echo/gpt", "prompt": "x"},
		"model typo":    {"agent": "claude/hiaku", "prompt": "x"},
		"model flag":    {"agent": "claude", "model": "--dangerously-skip-permissions", "prompt": "x"},
		"dir not str":   {"agent": "echo", "prompt": "x", "dir": 5},
		"dir missing":   {"agent": "echo", "prompt": "x", "dir": "/no/such/dir"},
	} {
		_, err := run(call(with, nil))
		if e := wantCode(t, err, "M5201"); e == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAgentDirTilde(t *testing.T) {
	buildEcho(t)
	home := t.TempDir()
	c := call(map[string]any{"agent": "echo", "prompt": "hi", "dir": "~/"}, nil)
	for i, kv := range c.Env {
		if strings.HasPrefix(kv, "HOME=") {
			c.Env[i] = "HOME=" + home
		}
	}
	if _, err := run(c); err != nil {
		t.Fatal(err)
	}
	c.With["dir"] = "~/nope"
	_, err := run(c)
	e := wantCode(t, err, "M5201")
	if !strings.Contains(e.Message, filepath.Join(home, "nope")) {
		t.Errorf("message = %q", e.Message)
	}
}

func TestAgentCancel(t *testing.T) {
	buildEcho(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := call(map[string]any{"agent": "echo", "prompt": "hi"}, nil)
	rec := conformance.NewRecorder()
	s, err := agent.New(clock.Real{}).Open(ctx, partproto.OpenRequest{With: c.With, Env: c.Env}, rec)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.EndOfInput(ctx)
	if _, f := rec.Outcome(); f == nil || f.Class != errs.ClassCancelled {
		t.Fatalf("fail = %+v, want class cancelled", f)
	}
}

func TestConformance(t *testing.T) {
	buildEcho(t)
	c := call(map[string]any{"agent": "echo", "prompt": "hi"}, nil)
	conformance.Run(t, agent.New(clock.Real{}), conformance.Case{With: c.With, Env: c.Env})
}

// echoCall is a call of the echo agent with its own TMPDIR, so the
// rate-limit slot files of one test never meet another's.
func echoCall(t *testing.T, prompt string) tcall {
	t.Helper()
	buildEcho(t)
	return call(map[string]any{"agent": "echo", "prompt": prompt}, map[string]string{"TMPDIR": t.TempDir()})
}

func TestAgent_RateLimitIsRetryable(t *testing.T) {
	c := echoCall(t, "@echo:rate-limit 1 1 hi")
	_, err := run(c)
	e := wantCode(t, err, "M6201")
	if e.Class != errs.ClassRateLimited || !e.Retryable || e.RetryAfter != time.Second {
		t.Fatalf("class %s retryable %v retry_after %v, want rate_limited, true, 1s", e.Class, e.Retryable, e.RetryAfter)
	}
	if e.Message != `agent "echo" is rate limited` {
		t.Errorf("message = %q", e.Message)
	}
	// The second call of the node answers.
	res, err := run(c)
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("second call: items %q err %v", res.Items, err)
	}
}

func TestAgent_NotSignedIn(t *testing.T) {
	_, err := run(echoCall(t, "@echo:fail 1 not signed in"))
	e := wantCode(t, err, "M6202")
	if e.Class != errs.ClassAuth || e.Retryable {
		t.Fatalf("class %s retryable %v, want auth, false", e.Class, e.Retryable)
	}
}

// A failed call's usage is reported whether claude exits 0 with is_error or
// exits non-zero.
func TestAgent_FailureReportsUsage(t *testing.T) {
	rec := fakeClaude(t, `{"type":"result","is_error":true,"result":"API Error: 529 overloaded","usage":{"input_tokens":5,"cache_read_input_tokens":10,"output_tokens":7}}`)
	for _, exit := range []string{"0", "1"} {
		_, r, err := runRec(call(map[string]any{"agent": "claude", "prompt": "hi"}, map[string]string{"FAKE_REC": rec, "FAKE_EXIT": exit}))
		_ = wantCode(t, err, "M6203")
		if u := r.UsageTotal(); u.TokensIn != 15 || u.TokensOut != 7 {
			t.Errorf("exit %s: usage = %+v, want 15 in, 7 out", exit, u)
		}
	}
}

// Text in a result that is not an error (the transcript) never classifies a
// failure, so item data quoted back cannot cause a retry.
func TestAgent_TranscriptTextNotMatched(t *testing.T) {
	rec := fakeClaude(t, `{"type":"result","is_error":false,"result":"the log says 429 rate limit"}`)
	_, err := run(call(map[string]any{"agent": "claude", "prompt": "hi"},
		map[string]string{"FAKE_REC": rec, "FAKE_EXIT": "1", "FAKE_STDERR": "boom"}))
	e := wantCode(t, err, "M6300")
	if e.Retryable || e.Class != errs.ClassAgent {
		t.Fatalf("class %s retryable %v, want agent, false", e.Class, e.Retryable)
	}
}

// Two concurrent calls of one node with @echo:rate-limit 1: exactly one fails.
func TestEcho_RateLimitEachNoRace(t *testing.T) {
	c := echoCall(t, "@echo:rate-limit 1 1 hi")
	errsCh := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := run(c)
			errsCh <- err
		}()
	}
	failed := 0
	for range 2 {
		if err := <-errsCh; err != nil {
			_ = wantCode(t, err, "M6201")
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("%d calls failed, want exactly 1", failed)
	}
}

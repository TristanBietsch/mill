package local_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

// buildEchoAgent builds the echo agent as mill-echo-agent and returns its dir.
func buildEchoAgent(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	cmd := exec.Command("go", "build", "-o", filepath.Join(bin, "mill-echo-agent"),
		"github.com/TristanBietsch/mill/internal/testutil/echoagent")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build echo agent: %v\n%s", err, out)
	}
	return bin
}

func write(t *testing.T, name, src string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func code(t *testing.T, err error) string {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *errs.Error", err)
	}
	return e.Code
}

func TestLocal_RegistersBuiltins(t *testing.T) {
	t.Setenv("PATH", buildEchoAgent(t)+string(os.PathListSeparator)+"/usr/bin:/bin") // never a dir that could hold the real claude
	file := write(t, "all.mill.yaml", `mill: 1
name: all
nodes:
  a:
    uses: sh
    with: {run: "echo '\"hi\"'"}
  b:
    uses: agent
    in: [a]
    with: {agent: echo, prompt: "say hi"}
  c:
    uses: stdout
    in: [b]
outputs:
  said: ${{ nodes.b.item }}
`)
	var out, prog bytes.Buffer
	res, err := local.Run(context.Background(), local.Options{
		File: file, StoreRoot: t.TempDir(), Out: &out, Progress: &prog,
	})
	if err != nil {
		t.Fatalf("Run: %v\nprogress:\n%s", err, prog.String())
	}
	if res.State != "done" || res.RunID == "" || res.Dir == "" {
		t.Fatalf("result = %+v", res)
	}
	if got := res.Outputs["said"]; !strings.HasPrefix(got.(string), "echo: ") {
		t.Errorf("outputs = %#v", res.Outputs)
	}
	if !strings.Contains(out.String(), "echo: ") {
		t.Errorf("stdout node wrote %q", out.String())
	}
}

func TestLocal_UnknownPartFailsAtCompile(t *testing.T) {
	file := write(t, "http.mill.yaml", "mill: 1\nname: h\nnodes:\n  a:\n    uses: http\n")
	root := t.TempDir()
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: root})
	if code(t, err) != "M3010" {
		t.Fatalf("err = %v", err)
	}
	if res.RunID != "" {
		t.Errorf("compile failure created run %q", res.RunID)
	}
	if _, serr := os.Stat(filepath.Join(root, "runs")); serr == nil {
		t.Error("compile failure created a run dir")
	}
}

func TestLocal_UnknownInput(t *testing.T) {
	file := write(t, "in.mill.yaml", `mill: 1
name: in
inputs:
  repo: {type: string}
  count: {type: number}
nodes:
  a:
    uses: sh
    with: {run: "echo 1"}
`)
	cases := []struct{ given, help string }{
		{"rep", "repo"},
		{"countt", "count"},
		{"qqqqqqq", "declared inputs: repo, count"},
	}
	for _, c := range cases {
		root := t.TempDir()
		_, err := local.Run(context.Background(), local.Options{
			File: file, StoreRoot: root, Inputs: map[string]any{c.given: 1},
		})
		if code(t, err) != "M1303" {
			t.Fatalf("%s: err = %v", c.given, err)
		}
		var e *errs.Error
		_ = errors.As(err, &e)
		if got := strings.Join(append(e.Suggestions, e.Help...), "; "); got != c.help {
			t.Errorf("%s: suggestions and help = %q, want %q", c.given, got, c.help)
		}
		if _, serr := os.Stat(filepath.Join(root, "runs")); serr == nil {
			t.Errorf("%s: unknown input created a run dir", c.given)
		}
	}
}

func TestLocal_FailedAndCancelled(t *testing.T) {
	file := write(t, "fail.mill.yaml", "mill: 1\nname: f\nnodes:\n  a:\n    uses: sh\n    with: {run: \"exit 2\"}\n")
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir()})
	if err == nil || res.State != "failed" || res.Dir == "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slow := write(t, "slow.mill.yaml", "mill: 1\nname: s\nnodes:\n  a:\n    uses: sh\n    with: {run: \"echo 1\"}\n")
	res, err = local.Run(ctx, local.Options{File: slow, StoreRoot: t.TempDir()})
	if !errors.Is(err, context.Canceled) || res.State != "cancelled" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestLocal_MissingFile(t *testing.T) {
	_, err := local.Run(context.Background(), local.Options{File: "/nonexistent/x.mill.yaml", StoreRoot: t.TempDir()})
	if code(t, err) != "M1201" {
		t.Fatalf("err = %v", err)
	}
}

// With one node slot, two independent nodes never overlap. The sleep only
// makes an overlap visible when the cap is missing; it forces no order.
func TestLocal_MaxNodesFromEnv(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURRENT_NODES", "1")
	log := filepath.Join(t.TempDir(), "log")
	step := `{run: "echo start >> ` + log + `; sleep 0.3; echo end >> ` + log + `"}`
	file := write(t, "two.mill.yaml", "mill: 1\nname: two\nnodes:\n  a:\n    uses: sh\n    with: "+step+
		"\n  b:\n    uses: sh\n    with: "+step+"\n")
	var prog bytes.Buffer
	if _, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir(), Progress: &prog}); err != nil {
		t.Fatalf("Run: %v\n%s", err, prog.String())
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(strings.Fields(string(got)), " "); s != "start end start end" {
		t.Fatalf("log = %q, want start end start end", s)
	}
}

func TestLocal_BadSettingStopsRun(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURRENT_AGENTS", "abc")
	file := write(t, "ok.mill.yaml", "mill: 1\nname: ok\nnodes:\n  a:\n    uses: sh\n    with: {run: \"echo 1\"}\n")
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir()})
	if code(t, err) != "M8002" || res.Dir != "" {
		t.Fatalf("res = %+v err = %v, want M8002 and no run dir", res, err)
	}
}

func TestLocal_SettingWarning(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURENT_AGENTS", "2")
	file := write(t, "ok.mill.yaml", "mill: 1\nname: ok\nnodes:\n  a:\n    uses: sh\n    with: {run: \"echo 1\"}\n")
	var prog bytes.Buffer
	if _, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir(), Progress: &prog}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prog.String(), "did you mean MILL_MAX_CONCURRENT_AGENTS") {
		t.Fatalf("progress = %q", prog.String())
	}
}

// TestLogs_ByteFaithful (invariant 5, the byte-faithful half): a step's
// logs/<nr>.out.log and .err.log hold exactly the bytes it wrote: NUL, 0xff,
// an ANSI colour sequence and invalid UTF-8 survive untouched.
func TestLogs_ByteFaithful(t *testing.T) {
	want := "\x00\xff \x1b[31mred\x1b[0m \xc3\x28 \xe2\x82\n"
	raw := filepath.Join(t.TempDir(), "raw.bin")
	if err := os.WriteFile(raw, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	// The step prints the raw bytes to both streams, then one JSON item.
	file := write(t, "logs.mill.yaml", "mill: 1\nname: logs\nnodes:\n  a:\n    uses: sh\n    io: text\n    with:\n      run: |\n"+
		"        cat '"+raw+"' >&2\n        cat '"+raw+"'\n")
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, name := range []string{"a@1.out.log", "a@1.err.log"} {
		got, err := os.ReadFile(filepath.Join(res.Dir, "logs", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, []byte(want)) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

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

// write writes name.mmd and name.lua into a new temp dir and returns the
// .mmd path.
func write(t *testing.T, name, mmd, lua string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p+".mmd", []byte(mmd), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".lua", []byte(lua), 0o600); err != nil {
		t.Fatal(err)
	}
	return p + ".mmd"
}

// one is a one-node pipeline: node a with the given spec table.
func one(t *testing.T, name, spec string) string {
	t.Helper()
	return write(t, name, "%% mill: 1\nflowchart TD\n    a\n", "return { nodes = { a = "+spec+" } }\n")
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
	file := write(t, "all", "%% mill: 1\nflowchart TD\n    a --> b --> c\n", `return {
  pipeline = { outputs = { said = "${{ nodes.b.item }}" } },
  nodes = {
    a = { uses = "sh", with = { run = [[echo '"hi"']] } },
    b = { uses = "agent", with = { agent = "echo", prompt = "say hi" } },
    c = { uses = "stdout" },
  },
}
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
	file := one(t, "http", `{ uses = "http" }`)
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
	file := write(t, "in", "%% mill: 1\nflowchart TD\n    a\n", `return {
  pipeline = { inputs = { repo = { type = "string" }, count = { type = "number" } } },
  nodes = { a = { uses = "sh", with = { run = "echo 1" } } },
}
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
	file := one(t, "fail", `{ uses = "sh", with = { run = "exit 2" } }`)
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir()})
	if err == nil || res.State != "failed" || res.Dir == "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slow := one(t, "slow", `{ uses = "sh", with = { run = "echo 1" } }`)
	res, err = local.Run(ctx, local.Options{File: slow, StoreRoot: t.TempDir()})
	if !errors.Is(err, context.Canceled) || res.State != "cancelled" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestLocal_MissingFile(t *testing.T) {
	_, err := local.Run(context.Background(), local.Options{File: "/nonexistent/x.mmd", StoreRoot: t.TempDir()})
	if code(t, err) != "M1201" {
		t.Fatalf("err = %v", err)
	}
}

// With one node slot, two independent nodes never overlap. The sleep only
// makes an overlap visible when the cap is missing; it forces no order.
func TestLocal_MaxNodesFromEnv(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURRENT_NODES", "1")
	log := filepath.Join(t.TempDir(), "log")
	step := `{ uses = "sh", with = { run = "echo start >> ` + log + `; sleep 0.3; echo end >> ` + log + `" } }`
	file := write(t, "two", "%% mill: 1\nflowchart TD\n    start([start]) --> a\n    start --> b\n",
		"return { nodes = { a = "+step+", b = "+step+" } }\n")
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
	file := one(t, "ok", `{ uses = "sh", with = { run = "echo 1" } }`)
	res, err := local.Run(context.Background(), local.Options{File: file, StoreRoot: t.TempDir()})
	if code(t, err) != "M8002" || res.Dir != "" {
		t.Fatalf("res = %+v err = %v, want M8002 and no run dir", res, err)
	}
}

func TestLocal_SettingWarning(t *testing.T) {
	t.Setenv("MILL_MAX_CONCURENT_AGENTS", "2")
	file := one(t, "ok", `{ uses = "sh", with = { run = "echo 1" } }`)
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
	file := one(t, "logs", `{ uses = "sh", io = "text", with = { run = "cat '`+raw+`' >&2; cat '`+raw+`'" } }`)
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

// Package agent is the built-in part that runs a headless agent CLI.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/TristanBietsch/mill/internal/agents"
	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/proc"
)

// stderrTail is how many trailing stderr lines a failure error quotes.
const stderrTail = 20

type part struct{ clk clock.Clock }

// New returns the agent part. It runs the agent CLI headless with exactly
// Call.Env, resolving the executable against the PATH in Call.Env.
//
// with: agent (string "id" or "id/model", required), model (string, optional,
// overrides), prompt (string, required), dir (string, optional, leading "~/"
// expanded against HOME from Call.Env).
//
// Output is one item: the agent's final text as a JSON string, or the JSON
// value itself when the text is an object or array.
func New(clk clock.Clock) partproto.Part { return &part{clk: clk} }

func (p *part) Run(ctx context.Context, c partproto.Call) (partproto.Result, error) {
	fail := func(msg, help string) error {
		return &errs.Error{Code: "M5201", Message: fmt.Sprintf("node %q: %s", c.Node, msg), Help: help}
	}

	spec, ok := c.With["agent"].(string)
	if !ok || strings.TrimSpace(spec) == "" {
		return partproto.Result{}, fail(`"agent" is required and must be a non-empty string`, "")
	}
	prompt, ok := c.With["prompt"].(string)
	if !ok || strings.TrimSpace(prompt) == "" {
		return partproto.Result{}, fail(`"prompt" is required and must be a non-empty string`, "")
	}
	id, model, _ := strings.Cut(spec, "/")
	if m, set := c.With["model"]; set && m != nil {
		ms, isStr := m.(string)
		if !isStr {
			return partproto.Result{}, fail(`"model" must be a string`, "")
		}
		if ms != "" {
			model = ms
		}
	}
	entry, ok := agents.Get(id)
	if !ok {
		return partproto.Result{}, fail(fmt.Sprintf("unknown agent %q", id), "known agents: "+strings.Join(agents.IDs(), ", "))
	}
	argv, stdin, err := agents.Build(entry, model, prompt)
	if err != nil {
		return partproto.Result{}, fail(err.Error(), "")
	}

	dir := ""
	if d, set := c.With["dir"]; set && d != nil {
		ds, isStr := d.(string)
		if !isStr {
			return partproto.Result{}, fail(`"dir" must be a string`, "")
		}
		var ok bool
		if dir, ok = expandTilde(ds, c.Env); !ok {
			return partproto.Result{}, fail(`cannot expand "~": HOME is not set in the step environment`, "pass HOME through the step environment allowlist")
		}
		if dir != "" {
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return partproto.Result{}, fail(fmt.Sprintf("dir %q does not exist", dir), "create the directory or fix `dir:` in the node")
			}
		}
	}

	exe, found := lookPath(argv[0], c.Env)
	if !found {
		return partproto.Result{}, &errs.Error{
			Code:    "M6101",
			Message: argv[0] + " not found on PATH",
			Help:    "set PATH in your crontab (PATH=/opt/homebrew/bin:/usr/bin:/bin) or in the step environment",
		}
	}

	var stdout, stderr bytes.Buffer
	cmd := proc.Command(exe, argv[1:]...)
	cmd.Dir = dir
	// A nil Env would inherit the process environment; Call.Env is exact.
	cmd.Env = append([]string{}, c.Env...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout = tee(&stdout, c.Stdout)
	cmd.Stderr = tee(&stderr, c.Stderr)

	waitErr := proc.Start(ctx, cmd, p.clk)
	if ctx.Err() != nil {
		return partproto.Result{}, ctx.Err()
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if !errors.As(waitErr, &ee) {
			return partproto.Result{}, &errs.Error{
				Code:    "M6300",
				Message: fmt.Sprintf("agent %q cannot start: %v", id, waitErr),
			}
		}
		code := ee.ExitCode()
		what := fmt.Sprintf("exit %d", code)
		if code < 0 {
			what = "killed by signal (" + ee.Error() + ")"
		}
		return partproto.Result{ExitCode: code}, &errs.Error{
			Code:    "M6300",
			Message: fmt.Sprintf("agent %q failed: %s\n%s", id, what, lastLines(stderr.String(), stderrTail)),
			Help:    "run the agent by hand to check it is installed and signed in",
		}
	}

	text, _, err := agents.ParseOutput(entry, stdout.Bytes())
	if err != nil {
		return partproto.Result{}, err
	}
	return partproto.Result{Items: []json.RawMessage{toItem(text)}}, nil
}

// toItem is the text as a JSON string, or the value itself when the text is a
// JSON object or array.
func toItem(text string) json.RawMessage {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var buf bytes.Buffer
		if json.Compact(&buf, []byte(t)) == nil {
			return buf.Bytes()
		}
	}
	b, _ := json.Marshal(text)
	return b
}

func tee(buf *bytes.Buffer, sink io.Writer) io.Writer {
	if sink == nil {
		return buf
	}
	return io.MultiWriter(buf, sink)
}

// lastLines is the last n non-empty-trailing lines of s.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	if len(lines) == 1 && lines[0] == "" {
		return "(no stderr output)"
	}
	return "stderr (last lines):\n" + strings.Join(lines, "\n")
}

// lookPath resolves name against the PATH in env, never the process PATH. A
// name with a slash is used as is.
func lookPath(name string, env []string) (string, bool) {
	if strings.Contains(name, "/") {
		return name, isExec(name)
	}
	pathVar := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathVar = v
		}
	}
	for _, d := range filepath.SplitList(pathVar) {
		if d == "" {
			continue
		}
		if p := filepath.Join(d, name); isExec(p) {
			return p, true
		}
	}
	return "", false
}

func isExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// expandTilde expands a leading "~" against HOME from env only; the process
// environment is never consulted. ok is false when dir needs HOME and env has
// none.
func expandTilde(dir string, env []string) (string, bool) {
	if dir != "~" && !strings.HasPrefix(dir, "~/") {
		return dir, true
	}
	home := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok {
			home = v
		}
	}
	if home == "" {
		return dir, false
	}
	return filepath.Join(home, strings.TrimPrefix(dir, "~")), true
}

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
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/agents"
	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/internal/cmdio"
	"github.com/TristanBietsch/mill/internal/proc"
)

// stderrTail is how much trailing stderr Normalize reads.
const stderrTail = 32 << 10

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
func New(clk clock.Clock) partproto.Part {
	p := &part{clk: clk}
	return partproto.Batch(partproto.Manifest{ID: "agent", Flags: partproto.Flags{Agent: true}}, p.run)
}

func (p *part) run(ctx context.Context, c *partproto.NodeCtx, _ []core.Item) error {
	fail := func(msg, help string) error {
		return errs.New("M5201", "node %q: %s", c.Req.Context.Node, msg).InNode(c.Req.Context.Node).WithHelp(help)
	}

	spec, ok := c.Req.With["agent"].(string)
	if !ok || strings.TrimSpace(spec) == "" {
		return fail(`"agent" is required and must be a non-empty string`, "")
	}
	prompt, ok := c.Req.With["prompt"].(string)
	if !ok || strings.TrimSpace(prompt) == "" {
		return fail(`"prompt" is required and must be a non-empty string`, "")
	}
	id, model, _ := strings.Cut(spec, "/")
	if m, set := c.Req.With["model"]; set && m != nil {
		ms, isStr := m.(string)
		if !isStr {
			return fail(`"model" must be a string`, "")
		}
		if ms != "" {
			model = ms
		}
	}
	entry, ok := agents.Get(id)
	if !ok {
		return fail(fmt.Sprintf("unknown agent %q", id), "known agents: "+strings.Join(agents.IDs(), ", "))
	}
	argv, stdin, err := agents.Build(entry, model, prompt)
	if err != nil {
		return fail(err.Error(), "")
	}

	dir := ""
	if d, set := c.Req.With["dir"]; set && d != nil {
		ds, isStr := d.(string)
		if !isStr {
			return fail(`"dir" must be a string`, "")
		}
		var ok bool
		if dir, ok = proc.ExpandTilde(ds, c.Req.Env); !ok {
			return fail(`cannot expand "~": HOME is not set in the step environment`, "pass HOME through the step environment allowlist")
		}
		if dir != "" {
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return fail(fmt.Sprintf("dir %q does not exist", dir), "create the directory or fix `dir:` in the node")
			}
		}
	}

	exe, found := lookPath(argv[0], c.Req.Env)
	if !found {
		return errs.New("M6101", "%s not found on PATH", argv[0]).InNode(c.Req.Context.Node).
			WithHelp("set PATH in your crontab (PATH=/opt/homebrew/bin:/usr/bin:/bin) or in the step environment")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stdout, stderr := &cmdio.Capture{OnFull: cancel}, &cmdio.Capture{OnFull: cancel}
	cmd := proc.Command(exe, argv[1:]...)
	cmd.Dir = dir
	// A nil Env would inherit the process environment; Call.Env is exact.
	cmd.Env = append([]string{}, c.Req.Env...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout = tee(stdout, c.Req.Stdout)
	cmd.Stderr = tee(stderr, c.Req.Stderr)

	waitErr := proc.Start(ctx, cmd, p.clk)
	if stdout.Full() || stderr.Full() {
		return cmdio.TooMuch(c)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if !errors.As(waitErr, &ee) {
			return errs.Wrap(waitErr, "M6300", "agent %q cannot start", id).InNode(c.Req.Context.Node)
		}
		code := ee.ExitCode()
		what := fmt.Sprintf("exit %d", code)
		if code < 0 {
			what = "killed by signal (" + ee.Error() + ")"
		}
		c.SetExitCode(code)
		// A failed call's tokens still count. Only the agent's own error
		// text is classified, never the transcript (it can quote item data).
		usage, errText := agents.FailureInfo(entry, stdout.Bytes())
		report(c, usage, model)
		return agents.Normalize(entry, what, errText+"\n"+lastBytes(string(stderr.Bytes()), stderrTail)).
			InNode(c.Req.Context.Node).WithHelp(cmdio.SeeLog(c, "err"))
	}

	text, usage, err := agents.ParseOutput(entry, stdout.Bytes())
	report(c, usage, model)
	if e, ok := errs.As(err); ok {
		return e.WithHelp(cmdio.SeeLog(c, "out"))
	}
	if err != nil {
		return err
	}
	return c.Emit(toItem(text))
}

// report sends usage, naming the requested model when the agent did not.
func report(c *partproto.NodeCtx, u core.Usage, model string) {
	if u.Model == "" {
		u.Model = model
	}
	c.Out.Usage(u)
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

func tee(buf *cmdio.Capture, sink io.Writer) io.Writer {
	if sink == nil {
		return buf
	}
	return io.MultiWriter(buf, sink)
}

// lastBytes is at most the last n bytes of s, starting on a rune boundary.
func lastBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// lookPath resolves name against the PATH in env, never the process PATH. A
// name with a slash is used as is.
func lookPath(name string, env []string) (string, bool) {
	if strings.Contains(name, "/") {
		return name, isExec(name)
	}
	pathVar, _ := proc.EnvLookup(env, "PATH")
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

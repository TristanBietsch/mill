// Package cmdio runs a command for the exec-style parts (sh, exec, check):
// the shared `with` fields, items on stdin, stdout lines back as items, and
// exit-code handling.
package cmdio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/proc"
)

// Fail builds the M5201 error for the node c runs for.
func Fail(c *partproto.NodeCtx, help, format string, args ...any) *errs.Error {
	node := c.Req.Context.Node
	return errs.New("M5201", "node %q: %s", node, fmt.Sprintf(format, args...)).InNode(node).WithHelp(help)
}

// TooMuch is the M5201 error for a command whose output passed MaxCapture.
func TooMuch(c *partproto.NodeCtx) error {
	return Fail(c, "write large output to a file and emit its path instead", "%s", ErrCaptureFull)
}

// SeeLog is the help line that points at the node-run's log file for
// stream ("out" or "err"). Errors name the log instead of quoting output,
// which can hold secrets (spec §29.1).
func SeeLog(c *partproto.NodeCtx, stream string) string {
	return "see logs/" + c.Req.Context.NodeRun + "." + stream + ".log in the run directory"
}

// Options are the `with` fields every exec-style part shares.
type Options struct {
	Dir     string       // resolved working directory, "" for the current one
	OKCodes map[int]bool // exit codes that count as success
}

// ParseOptions reads dir (a leading "~/" is expanded against HOME from the
// step environment) and ok_codes (default [0]).
func ParseOptions(c *partproto.NodeCtx) (Options, error) {
	o := Options{}
	var err error
	if o.OKCodes, err = parseOKCodes(c.Req.With["ok_codes"]); err != nil {
		return o, Fail(c, "", "%s", err.Error())
	}
	d, set := c.Req.With["dir"]
	if !set || d == nil {
		return o, nil
	}
	ds, isStr := d.(string)
	if !isStr {
		return o, Fail(c, "", `"dir" must be a string`)
	}
	dir, ok := proc.ExpandTilde(ds, c.Req.Env)
	if !ok {
		return o, Fail(c, "pass HOME through the step environment allowlist", `cannot expand "~": HOME is not set in the step environment`)
	}
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return o, Fail(c, "create the directory or fix `dir:` in the node", "dir %q does not exist", dir)
		}
	}
	o.Dir = dir
	return o, nil
}

// Exec runs argv in o.Dir with exactly the step environment and waits. It
// returns the exit code; err is non-nil when the command could not start,
// was killed by a signal, or ctx was cancelled (then err is ctx.Err()).
// A non-zero exit is not an error here.
func Exec(ctx context.Context, clk clock.Clock, c *partproto.NodeCtx, o Options, argv []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	cmd := proc.Command(argv[0], argv[1:]...)
	cmd.Dir = o.Dir
	// A nil Env would inherit the process environment; the step env is exact.
	cmd.Env = append([]string{}, c.Req.Env...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	waitErr := proc.Start(ctx, cmd, clk)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if waitErr == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if !errors.As(waitErr, &ee) {
		return 0, Fail(c, "", "cannot start: %s", waitErr.Error())
	}
	code := ee.ExitCode()
	if code < 0 {
		c.SetExitCode(code)
		return code, Fail(c, "", "killed by signal (%s)", ee.Error())
	}
	return code, nil
}

// Filter runs argv as a filter over the node's items, the way sh and exec
// do: input items go to stdin (one JSON value per line, or raw text lines
// with io: text), each stdout line becomes an output item, stdout and
// stderr are copied to the node-run's logs, and an exit code outside
// o.OKCodes fails the node.
func Filter(ctx context.Context, clk clock.Clock, c *partproto.NodeCtx, o Options, argv []string, in []core.Item) error {
	text := false
	switch c.Req.IO {
	case "", "plain":
	case "text":
		text = true
	default:
		return Fail(c, `use "io: plain" or "io: text"`, "io %q is not supported", c.Req.IO)
	}

	var stdin bytes.Buffer
	for _, it := range in {
		if text {
			var s string
			if json.Unmarshal(it.Data, &s) == nil {
				stdin.WriteString(s)
			} else {
				stdin.Write(it.Data)
			}
		} else if err := json.Compact(&stdin, it.Data); err != nil {
			return Fail(c, "", "input item is not valid JSON")
		}
		stdin.WriteByte('\n')
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stdout := &Capture{OnFull: cancel}
	var out io.Writer = stdout
	if c.Req.Stdout != nil {
		out = io.MultiWriter(stdout, c.Req.Stdout)
	}
	code, err := Exec(ctx, clk, c, o, argv, &stdin, out, c.Req.Stderr)
	if stdout.Full() {
		return TooMuch(c)
	}
	if err != nil {
		return err
	}
	c.SetExitCode(code)
	if !o.OKCodes[code] {
		return Fail(c, "allow it with `ok_codes:` in the node, or fix the command", "exit %d", code)
	}

	items, bad := parseItems(stdout.Bytes(), text)
	if bad > 0 {
		return Fail(c, `add "io: text" to the node to treat each output line as a string`,
			"line %d of output is not JSON", bad).WithHelp(SeeLog(c, "out"))
	}
	for _, it := range items {
		if err := c.Emit(it); err != nil {
			return err
		}
	}
	return nil
}

// parseItems turns output lines into items. Blank lines are skipped; a final
// line without "\n" still counts. On a non-JSON line it returns that line's
// 1-based number.
func parseItems(out []byte, text bool) (items []json.RawMessage, lineNo int) {
	r := bufio.NewReader(bytes.NewReader(out))
	for n := 1; ; n++ {
		line, err := r.ReadBytes('\n') // no length cap
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			if len(bytes.TrimSpace(line)) > 0 {
				item, perr := parseLine(line, text)
				if perr != nil {
					return nil, n
				}
				items = append(items, item)
			}
		}
		if err != nil { // io.EOF: bytes.Reader has no other error
			return items, 0
		}
	}
}

func parseLine(line []byte, text bool) (json.RawMessage, error) {
	if text {
		return json.Marshal(string(line))
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, line); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseOKCodes(v any) (map[int]bool, error) {
	codes := map[int]bool{0: true}
	if v == nil {
		return codes, nil
	}
	codes = map[int]bool{}
	bad := errors.New(`"ok_codes" must be a list of integers`)
	switch l := v.(type) {
	case []int:
		for _, n := range l {
			codes[n] = true
		}
	case []any:
		for _, e := range l {
			switch n := e.(type) {
			case int:
				codes[n] = true
			case int64:
				codes[int(n)] = true
			case float64:
				if n != float64(int(n)) {
					return nil, bad
				}
				codes[int(n)] = true
			default:
				return nil, bad
			}
		}
	default:
		return nil, bad
	}
	return codes, nil
}

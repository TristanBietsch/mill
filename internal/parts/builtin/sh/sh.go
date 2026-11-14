// Package sh is the built-in part that runs a shell command per node.
package sh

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
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/proc"
)

// previewBytes is how much of an offending output line an error quotes.
const previewBytes = 80

type part struct{ clk clock.Clock }

// New returns the sh part. It runs `/bin/sh -c <run>` in `dir` with exactly
// Call.Env, feeds the input items on stdin and turns stdout lines into items.
//
// with: run (string, required), dir (string, optional, leading "~/" expanded
// against HOME from Call.Env), ok_codes ([]int, default [0]).
func New(clk clock.Clock) partproto.Part {
	p := &part{clk: clk}
	return partproto.Batch(partproto.Manifest{ID: "sh"}, p.run)
}

func (p *part) run(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error {
	fail := func(msg, help string) error {
		return errs.New("M5201", "node %q: %s", c.Req.Context.Node, msg).InNode(c.Req.Context.Node).WithHelp(help)
	}

	run, ok := c.Req.With["run"].(string)
	if !ok || strings.TrimSpace(run) == "" {
		return fail(`"run" is required and must be a non-empty string`, "")
	}
	okCodes, err := parseOKCodes(c.Req.With["ok_codes"])
	if err != nil {
		return fail(err.Error(), "")
	}
	text := false
	switch c.Req.IO {
	case "", "plain":
	case "text":
		text = true
	default:
		return fail(fmt.Sprintf("io %q is not supported by sh in M0", c.Req.IO), `use "io: plain" or "io: text"`)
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
			return fail("input item is not valid JSON", "")
		}
		stdin.WriteByte('\n')
	}

	var stdout bytes.Buffer
	cmd := proc.Command("/bin/sh", "-c", run)
	cmd.Dir = dir
	// A nil Env would inherit the process environment; Call.Env is exact.
	cmd.Env = append([]string{}, c.Req.Env...)
	cmd.Stdin = &stdin
	if c.Req.Stdout != nil {
		cmd.Stdout = io.MultiWriter(&stdout, c.Req.Stdout)
	} else {
		cmd.Stdout = &stdout
	}
	cmd.Stderr = c.Req.Stderr

	waitErr := proc.Start(ctx, cmd, p.clk)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	code := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if !errors.As(waitErr, &ee) {
			return fail("cannot start: "+waitErr.Error(), "")
		}
		code = ee.ExitCode()
		if code < 0 {
			c.SetExitCode(code)
			return fail("killed by signal ("+ee.Error()+")", "")
		}
	}
	if !okCodes[code] {
		c.SetExitCode(code)
		return fail(fmt.Sprintf("exit %d", code), "allow it with `ok_codes:` in the node, or fix the command")
	}

	items, bad, badLine := parseItems(stdout.Bytes(), text)
	if badLine != nil {
		c.SetExitCode(code)
		return fail(
			fmt.Sprintf("line %d of output is not JSON: %q", bad, preview(badLine)),
			`add "io: text" to the node to treat each output line as a string`)
	}
	c.SetExitCode(code)
	for _, it := range items {
		if err := c.Emit(it); err != nil {
			return err
		}
	}
	return nil
}

// parseItems turns output lines into items. Blank lines are skipped; a final
// line without "\n" still counts. On a non-JSON line it returns that line's
// 1-based number and the line itself as the error payload.
func parseItems(out []byte, text bool) (items []json.RawMessage, lineNo int, badLine []byte) {
	r := bufio.NewReader(bytes.NewReader(out))
	for n := 1; ; n++ {
		line, err := r.ReadBytes('\n') // no length cap
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			if len(bytes.TrimSpace(line)) > 0 {
				item, perr := parseLine(line, text)
				if perr != nil {
					return nil, n, line
				}
				items = append(items, item)
			}
		}
		if err != nil { // io.EOF: bytes.Reader has no other error
			return items, 0, nil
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

// preview is the first previewBytes bytes of line, cut on a rune boundary.
func preview(line []byte) string {
	if len(line) <= previewBytes {
		return string(line)
	}
	cut := line[:previewBytes]
	// Drop a rune the cut split in half (at most UTFMax-1 trailing bytes).
	for i := 0; i < utf8.UTFMax && len(cut) > 0; i++ {
		if r, size := utf8.DecodeLastRune(cut); r != utf8.RuneError || size > 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return string(cut)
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

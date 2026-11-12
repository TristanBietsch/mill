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
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/clock"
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
func New(clk clock.Clock) partproto.Part { return &part{clk: clk} }

func (p *part) Run(ctx context.Context, c partproto.Call) (partproto.Result, error) {
	fail := func(msg, help string) error {
		return &errs.Error{Code: "M5201", Message: fmt.Sprintf("node %q: %s", c.Node, msg), Help: help}
	}

	run, ok := c.With["run"].(string)
	if !ok || strings.TrimSpace(run) == "" {
		return partproto.Result{}, fail(`"run" is required and must be a non-empty string`, "")
	}
	okCodes, err := parseOKCodes(c.With["ok_codes"])
	if err != nil {
		return partproto.Result{}, fail(err.Error(), "")
	}
	text := false
	switch c.IO {
	case "", "plain":
	case "text":
		text = true
	default:
		return partproto.Result{}, fail(fmt.Sprintf("io %q is not supported by sh in M0", c.IO), `use "io: plain" or "io: text"`)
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

	var stdin bytes.Buffer
	for _, it := range c.Input {
		if text {
			var s string
			if json.Unmarshal(it, &s) == nil {
				stdin.WriteString(s)
			} else {
				stdin.Write(it)
			}
		} else if err := json.Compact(&stdin, it); err != nil {
			return partproto.Result{}, fail("input item is not valid JSON", "")
		}
		stdin.WriteByte('\n')
	}

	var stdout bytes.Buffer
	cmd := proc.Command("/bin/sh", "-c", run)
	cmd.Dir = dir
	// A nil Env would inherit the process environment; Call.Env is exact.
	cmd.Env = append([]string{}, c.Env...)
	cmd.Stdin = &stdin
	if c.Stdout != nil {
		cmd.Stdout = io.MultiWriter(&stdout, c.Stdout)
	} else {
		cmd.Stdout = &stdout
	}
	cmd.Stderr = c.Stderr

	waitErr := proc.Start(ctx, cmd, p.clk)
	if ctx.Err() != nil {
		return partproto.Result{}, ctx.Err()
	}
	code := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if !errors.As(waitErr, &ee) {
			return partproto.Result{}, fail("cannot start: "+waitErr.Error(), "")
		}
		code = ee.ExitCode()
		if code < 0 {
			return partproto.Result{ExitCode: code}, fail("killed by signal ("+ee.Error()+")", "")
		}
	}
	if !okCodes[code] {
		return partproto.Result{ExitCode: code}, fail(fmt.Sprintf("exit %d", code), "allow it with `ok_codes:` in the node, or fix the command")
	}

	items, bad, badLine := parseItems(stdout.Bytes(), text)
	if badLine != nil {
		return partproto.Result{ExitCode: code}, fail(
			fmt.Sprintf("line %d of output is not JSON: %q", bad, preview(badLine)),
			`add "io: text" to the node to treat each output line as a string`)
	}
	return partproto.Result{Items: items, ExitCode: code}, nil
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

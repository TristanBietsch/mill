// Package cmd holds the built-in parts that run a program without a shell:
// exec and check.
package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/internal/cmdio"
)

// outputTail is how much of a checked command's output its item keeps.
const outputTail = 64 << 10

// NewExec returns the exec part: like sh, but the command is an argv list
// and no shell reads it, so a templated argument can never become shell
// syntax.
//
// with: argv (list, required; numbers and booleans are written as text),
// dir, ok_codes ([]int, default [0]).
func NewExec(clk clock.Clock) partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "exec"},
		func(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error {
			argv, err := parseArgv(c, c.Req.With["argv"])
			if err != nil {
				return err
			}
			if argv == nil {
				return cmdio.Fail(c, `argv: ["git", "status"]`, `"argv" is required`)
			}
			o, err := cmdio.ParseOptions(c)
			if err != nil {
				return err
			}
			return cmdio.Filter(ctx, clk, c, o, argv, in)
		})
}

// NewCheck returns the check part: it runs a command as a pass/fail test
// and emits one item, {passed, exit_code, output}, on the "true" port when
// the exit code is in ok_codes and on "false" otherwise. Only a command
// that cannot run at all fails the node.
//
// with: sh (string) or argv (list), exactly one; dir; ok_codes ([]int,
// default [0]). The command gets no stdin.
func NewCheck(clk clock.Clock) partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "check", Out: []string{"true", "false"}},
		func(ctx context.Context, c *partproto.NodeCtx, _ []core.Item) error {
			argv, err := parseArgv(c, c.Req.With["argv"])
			if err != nil {
				return err
			}
			script, hasSh := c.Req.With["sh"].(string)
			hasSh = hasSh && strings.TrimSpace(script) != ""
			switch {
			case hasSh && argv != nil:
				return cmdio.Fail(c, "", `set "sh" or "argv", not both`)
			case hasSh:
				argv = []string{"/bin/sh", "-c", script}
			case argv == nil:
				return cmdio.Fail(c, "sh: make check", `"sh" or "argv" is required`)
			}
			o, err := cmdio.ParseOptions(c)
			if err != nil {
				return err
			}

			// stdout and stderr share buf from two copy goroutines: Capture locks.
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			buf := &cmdio.Capture{OnFull: cancel}
			var out, errOut io.Writer = buf, buf
			if c.Req.Stdout != nil {
				out = io.MultiWriter(buf, c.Req.Stdout)
			}
			if c.Req.Stderr != nil {
				errOut = io.MultiWriter(buf, c.Req.Stderr)
			}
			code, err := cmdio.Exec(ctx, clk, c, o, argv, nil, out, errOut)
			if buf.Full() {
				return cmdio.TooMuch(c)
			}
			if err != nil {
				return err
			}
			c.SetExitCode(code)
			passed := o.OKCodes[code]
			return c.EmitTo(fmt.Sprint(passed), map[string]any{
				"passed": passed, "exit_code": code, "output": tail(string(buf.Bytes()), outputTail),
			})
		})
}

// parseArgv reads an argv list. It returns nil when v is unset.
func parseArgv(c *partproto.NodeCtx, v any) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, cmdio.Fail(c, `argv: ["git", "status"]`, `"argv" must be a non-empty list`)
	}
	argv := make([]string, len(list))
	for i, e := range list {
		switch x := e.(type) {
		case string:
			argv[i] = x
		case int, int64, float64, bool:
			argv[i] = fmt.Sprint(x)
		default:
			return nil, cmdio.Fail(c, "", `"argv" entry %d must be text or a number`, i+1)
		}
	}
	if strings.TrimSpace(argv[0]) == "" {
		return nil, cmdio.Fail(c, "", `"argv" must start with the program to run`)
	}
	return argv, nil
}

// tail is the last n bytes of s, cut forward to a line start when it can.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)-1 {
		return s[i+1:]
	}
	return strings.ToValidUTF8(s, "")
}

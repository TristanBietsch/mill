// Package sh is the built-in part that runs a shell command.
package sh

import (
	"context"
	"strings"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/internal/cmdio"
)

// New returns the sh part. It runs `/bin/sh -c <run>` in `dir` with exactly
// the step environment, feeds the input items on stdin and turns stdout
// lines into items.
//
// with: run (string, required), dir (string, optional, leading "~/" expanded
// against HOME from the step environment), ok_codes ([]int, default [0]).
func New(clk clock.Clock) partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "sh"},
		func(ctx context.Context, c *partproto.NodeCtx, in []core.Item) error {
			run, ok := c.Req.With["run"].(string)
			if !ok || strings.TrimSpace(run) == "" {
				return cmdio.Fail(c, "", `"run" is required and must be a non-empty string`)
			}
			o, err := cmdio.ParseOptions(c)
			if err != nil {
				return err
			}
			return cmdio.Filter(ctx, clk, c, o, []string{"/bin/sh", "-c", run}, in)
		})
}

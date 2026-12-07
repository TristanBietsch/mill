// Package stdout is the built-in part that prints items to mill's stdout.
package stdout

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// New returns the stdout part: one compact JSON line per input item on
// mill's stdout; the items pass through unchanged.
func New() partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "stdout", Flags: partproto.Flags{Idempotent: true}}, run)
}

func run(_ context.Context, c *partproto.NodeCtx, in []core.Item) error {
	node := c.Req.Context.Node
	if c.Req.Host.Out == nil {
		return errs.New("M5201", "node %q: stdout part has no output stream", node).InNode(node)
	}
	var buf bytes.Buffer
	for i, it := range in {
		if err := json.Compact(&buf, it.Data); err != nil {
			return errs.New("M5201", "node %q: item %d is not valid JSON", node, i+1).InNode(node)
		}
		buf.WriteByte('\n')
	}
	if _, err := c.Req.Host.Out.Write(buf.Bytes()); err != nil {
		return errs.Wrap(err, "M5201", "node %q: cannot write to stdout", node).InNode(node)
	}
	for _, it := range in {
		if err := c.EmitItem(partproto.PortOut, it); err != nil {
			return err
		}
	}
	return nil
}

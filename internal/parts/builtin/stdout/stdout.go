// Package stdout is the built-in part that prints items to mill's stdout.
package stdout

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

type part struct{}

// New returns the stdout part: one compact JSON line per input item on
// Call.Out; the items pass through unchanged.
func New() partproto.Part { return part{} }

func (part) Run(_ context.Context, c partproto.Call) (partproto.Result, error) {
	if c.Out == nil {
		return partproto.Result{}, &errs.Error{Code: "M5201", Message: "node " + quote(c.Node) + ": stdout part has no output stream"}
	}
	var buf bytes.Buffer
	for i, it := range c.Input {
		if err := json.Compact(&buf, it); err != nil {
			return partproto.Result{}, &errs.Error{Code: "M5201", Message: "node " + quote(c.Node) + ": item " + strconv.Itoa(i+1) + " is not valid JSON"}
		}
		buf.WriteByte('\n')
	}
	if _, err := c.Out.Write(buf.Bytes()); err != nil {
		return partproto.Result{}, err
	}
	return partproto.Result{Items: c.Input}, nil
}

func quote(s string) string { return `"` + s + `"` }

// Package data holds the built-in parts that work on items with
// expressions and never start a process: map, filter, if, assert, fail and
// noop. Their expression fields are evaluated once per item by the host.
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// previewBytes is how much of an item an error quotes.
const previewBytes = 200

func failf(c *partproto.NodeCtx, format string, args ...any) *errs.Error {
	node := c.Req.Context.Node
	return errs.New("M5201", "node %q: %s", node, fmt.Sprintf(format, args...)).InNode(node)
}

// eval evaluates a required per-item field.
func eval(c *partproto.NodeCtx, field string, it core.Item) (any, error) {
	if c.Req.Host.Expr == nil || c.Req.Host.Expr.Source(field) == "" {
		return nil, failf(c, "%q is required", field)
	}
	return c.Req.Host.Expr.Eval(field, it)
}

// test evaluates a required per-item field that must be true or false.
func test(c *partproto.NodeCtx, field string, it core.Item) (bool, error) {
	v, err := eval(c, field, it)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, failf(c, "%q must be true or false, got %s", field, typeName(v)).
			WithHelp("compare it: ${{ item.count > 0 }}")
	}
	return b, nil
}

func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "text"
	case int64, float64, json.Number:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

// NewMap returns the map part: each item becomes the value of `expr`.
// Files and the workspace of the item travel with the new value.
//
// with: expr (required; a value or a mapping of values, with ${{ item }}).
func NewMap() partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "map", PerItem: []string{"expr"}, Flags: partproto.Flags{Idempotent: true, Light: true}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			v, err := eval(c, "expr", it)
			if err != nil {
				return err
			}
			data, err := json.Marshal(v)
			if err != nil {
				return failf(c, `"expr" gave a value that is not JSON: %v`, err)
			}
			return c.Out.Item(partproto.PortOut, core.Item{Data: data, Files: it.Files, WS: it.WS})
		})
}

// NewFilter returns the filter part: it keeps the items `where` is true for.
//
// with: where (required, true or false).
func NewFilter() partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "filter", PerItem: []string{"where"}, Flags: partproto.Flags{Idempotent: true, Light: true}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			keep, err := test(c, "where", it)
			if err != nil || !keep {
				return err
			}
			return c.EmitItem(partproto.PortOut, it)
		})
}

// NewIf returns the if part: each item leaves on the "true" or the "false"
// port, by `cond`.
//
// with: cond (required, true or false).
func NewIf() partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "if", Out: []string{"true", "false"}, PerItem: []string{"cond"}, Flags: partproto.Flags{Idempotent: true, Light: true}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			ok, err := test(c, "cond", it)
			if err != nil {
				return err
			}
			return c.EmitItem(fmt.Sprint(ok), it)
		})
}

// NewAssert returns the assert part: items `that` holds for pass through on
// "out". For the others, `else` decides: fail (the default) fails the node
// with M5203, route sends the item to the "else" port, drop discards it.
//
// with: that (required, true or false), else (fail | route | drop).
func NewAssert() partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "assert", Out: []string{partproto.PortOut, "else"}, PerItem: []string{"that"}, Flags: partproto.Flags{Idempotent: true, Light: true}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			mode := "fail"
			if v, set := c.Req.With["else"]; set && v != nil {
				s, ok := v.(string)
				if !ok || s != "fail" && s != "route" && s != "drop" {
					return failf(c, `"else" must be fail, route or drop`)
				}
				mode = s
			}
			ok, err := test(c, "that", it)
			if err != nil {
				return err
			}
			switch {
			case ok:
				return c.EmitItem(partproto.PortOut, it)
			case mode == "route":
				return c.EmitItem("else", it)
			case mode == "drop":
				return nil
			}
			node := c.Req.Context.Node
			return errs.Wrap(fmt.Errorf("item: %s", preview(it.Data)), "M5203",
				"node %q: assertion failed: %s", node, oneLine(c.Req.Host.Expr.Source("that"))).InNode(node).
				WithHelp(`to keep going, set ["else"] = "route" (items go to the else port) or "drop"`)
		})
}

// NewFail returns the fail part: it fails the node, with `message`.
//
// with: message (string, optional).
func NewFail() partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: "fail", Flags: partproto.Flags{Light: true, Silent: true}},
		func(_ context.Context, c *partproto.NodeCtx, _ []core.Item) error {
			msg, _ := c.Req.With["message"].(string)
			if strings.TrimSpace(msg) == "" {
				msg = "failed on purpose"
			}
			return failf(c, "%s", oneLine(msg))
		})
}

// NewNoop returns the noop part: items pass through unchanged.
func NewNoop() partproto.Part {
	return partproto.Each(partproto.Manifest{ID: "noop", Flags: partproto.Flags{Idempotent: true, Light: true}},
		func(_ context.Context, c *partproto.NodeCtx, it core.Item) error {
			return c.EmitItem(partproto.PortOut, it)
		})
}

// oneLine keeps a headline on one line and under the length rule.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = strings.ToValidUTF8(s[:60], "") + "…"
	}
	return s
}

func preview(data []byte) string {
	if len(data) <= previewBytes {
		return string(data)
	}
	return strings.ToValidUTF8(string(data[:previewBytes]), "") + "…"
}

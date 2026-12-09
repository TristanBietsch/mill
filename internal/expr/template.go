package expr

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"
)

// Vars is the data a Template is evaluated against. Now is supplied by the
// caller (this package never reads the clock).
type Vars struct {
	Inputs map[string]any
	Item   any
	Items  []any
	Nodes  map[string]NodeVars
	Now    time.Time
}

// NodeVars is what nodes.<id> exposes to expressions.
type NodeVars struct {
	Item     any
	Items    []any
	State    string
	ExitCode int
}

// Refs lists the nodes and inputs a template references (sorted, unique).
type Refs struct {
	Nodes, Inputs []string
	// Item reports a use of the `item` variable.
	Item bool
}

type tplSeg struct {
	lit  string
	expr string // CEL source, for error messages
	prog cel.Program
	// isExpr distinguishes an empty-literal from an expression.
	isExpr bool
}

// Template is a compiled string containing zero or more ${{ }} expressions.
type Template struct {
	segs []tplSeg
	refs Refs
}

// Compile scans, parses and type-checks s. Errors are M3101 and carry the
// position inside s (Line/Col relative to s, and the byte offset in the
// message).
func (e *Env) Compile(s string) (*Template, error) {
	usesItem := false
	segs, err := Scan(s)
	if err != nil {
		return nil, err
	}
	t := &Template{}
	nodes, inputs := map[string]bool{}, map[string]bool{}
	for _, sg := range segs {
		if !sg.IsExpr {
			t.segs = append(t.segs, tplSeg{lit: sg.Lit})
			continue
		}
		// Offset of the first byte of the trimmed expression inside s.
		base := sg.Offset + len(open)
		if sg.Expr != "" {
			base += strings.Index(s[base:], sg.Expr)
		}
		if sg.Expr == "" {
			return nil, posError(s, sg.Offset, "empty ${{ }} expression")
		}
		checked, iss := e.env.Compile(sg.Expr)
		if iss != nil && iss.Err() != nil {
			first := iss.Errors()[0]
			off := base + exprOffset(sg.Expr, first.Location.Line(), first.Location.Column())
			pe := posError(s, off, "%s", first.Message)
			if strings.Contains(first.Message, errDefaultArg) {
				pe = pe.WithHelp("use: x != null ? x : fallback")
			}
			return nil, pe
		}
		prog, err := e.env.Program(checked, cel.CostLimit(costLimit))
		if err != nil {
			return nil, posError(s, base, "%v", err)
		}
		if bad, ok := collectRefs(checked.NativeRep().Expr(), nodes, inputs, &usesItem); !ok {
			loc := checked.NativeRep().SourceInfo().GetStartLocation(bad)
			off := base + exprOffset(sg.Expr, loc.Line(), loc.Column())
			return nil, posError(s, off, `reference nodes by a literal id (nodes.<id> or nodes["<id>"]) so mill can order steps`)
		}
		t.segs = append(t.segs, tplSeg{expr: sg.Expr, prog: prog, isExpr: true})
	}
	t.refs = Refs{Nodes: sortedKeys(nodes), Inputs: sortedKeys(inputs), Item: usesItem}
	return t, nil
}

// exprOffset converts a CEL location (1-based line, 0-based rune column) in
// src to a byte offset.
func exprOffset(src string, line, col int) int {
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return len(src)
		}
		off += i + 1
	}
	for n := 0; n < col && off < len(src); n++ {
		_, w := utf8.DecodeRuneInString(src[off:])
		off += w
	}
	return off
}

// collectRefs records the nodes and inputs referenced by root: nodes.<id>,
// nodes["id"], inputs.<k> and inputs["k"] (string-literal keys only). Bare
// inputs is allowed and adds nothing. A bare nodes, or nodes[<non-literal>],
// cannot be turned into dependency edges: ok is false and bad is the id of the
// offending identifier.
func collectRefs(root ast.Expr, nodes, inputs map[string]bool, usesItem *bool) (bad int64, ok bool) {
	ok = true
	handled := map[int64]bool{} // identifier ids already accounted for
	record := func(base string, key string) {
		switch base {
		case "nodes":
			nodes[key] = true
		case "inputs":
			inputs[key] = true
		}
	}
	ast.PreOrderVisit(root, ast.NewExprVisitor(func(e ast.Expr) {
		switch e.Kind() {
		case ast.SelectKind:
			sel := e.AsSelect()
			op := sel.Operand()
			if op.Kind() == ast.IdentKind {
				handled[op.ID()] = true
				record(op.AsIdent(), sel.FieldName())
			}
		case ast.CallKind:
			c := e.AsCall()
			if c.FunctionName() != operators.Index || len(c.Args()) != 2 {
				return
			}
			target, key := c.Args()[0], c.Args()[1]
			if target.Kind() != ast.IdentKind || key.Kind() != ast.LiteralKind {
				return
			}
			if k, isStr := key.AsLiteral().(types.String); isStr {
				handled[target.ID()] = true
				record(target.AsIdent(), string(k))
			}
		case ast.IdentKind:
			if e.AsIdent() == "item" {
				*usesItem = true
			}
			if e.AsIdent() == "nodes" && !handled[e.ID()] && ok {
				bad, ok = e.ID(), false
			}
		default:
		}
	}))
	return bad, ok
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// String returns the template's text with each expression as ${{ expr }}:
// the source as written, up to spaces inside the braces.
func (t *Template) String() string {
	var b strings.Builder
	for _, s := range t.segs {
		if s.isExpr {
			b.WriteString(open + " " + s.expr + " }}")
		} else {
			b.WriteString(s.lit)
		}
	}
	return b.String()
}

// Refs returns the nodes and inputs referenced by the template.
func (t *Template) Refs() Refs { return t.refs }

// IsLiteral reports whether the template contains no expressions.
func (t *Template) IsLiteral() bool {
	for _, s := range t.segs {
		if s.isExpr {
			return false
		}
	}
	return true
}

// Eval renders the template. A template that is exactly one ${{ }} returns
// the expression's native Go value; otherwise the segments are concatenated,
// non-strings rendered as compact JSON.
func (t *Template) Eval(v Vars) (any, error) {
	if t.IsLiteral() {
		var b strings.Builder
		for _, s := range t.segs {
			b.WriteString(s.lit)
		}
		return b.String(), nil
	}
	act := activation(v)
	if len(t.segs) == 1 {
		return evalSeg(t.segs[0], act)
	}
	var b strings.Builder
	for _, s := range t.segs {
		if !s.isExpr {
			b.WriteString(s.lit)
			continue
		}
		val, err := evalSeg(s, act)
		if err != nil {
			return nil, err
		}
		if str, ok := val.(string); ok {
			b.WriteString(str)
			continue
		}
		j, err := compactJSON(val)
		if err != nil {
			return nil, evalError(s.expr, err)
		}
		b.WriteString(j)
	}
	return b.String(), nil
}

func evalSeg(s tplSeg, act map[string]any) (any, error) {
	out, _, err := s.prog.Eval(act)
	if err != nil {
		return nil, evalError(s.expr, err)
	}
	g, err := toGo(out)
	if err != nil {
		return nil, evalError(s.expr, err)
	}
	return g, nil
}

func evalError(expr string, err error) *errs.Error {
	return errs.New(codeExpr, "expression ${{ %s }} failed: %v", expr, err)
}

func activation(v Vars) map[string]any {
	inputs := v.Inputs
	if inputs == nil {
		inputs = map[string]any{}
	}
	items := v.Items
	if items == nil {
		items = []any{}
	}
	nodes := make(map[string]any, len(v.Nodes))
	for id, n := range v.Nodes {
		nitems := n.Items
		if nitems == nil {
			nitems = []any{}
		}
		nodes[id] = map[string]any{
			"item":      n.Item,
			"items":     nitems,
			"state":     n.State,
			"exit_code": int64(n.ExitCode),
		}
	}
	return map[string]any{
		"inputs": inputs,
		"item":   v.Item,
		"items":  items,
		"nodes":  nodes,
		"now":    v.Now,
	}
}

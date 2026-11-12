package expr

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common"
	"github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
)

// costLimit bounds the work of any one expression evaluation.
const costLimit = 1_000_000

// Env is the CEL environment shared by all templates.
type Env struct {
	env *cel.Env
}

// NewEnv declares the variables inputs, item, items, nodes, now and the
// helpers json, default, trim and lines.
func NewEnv() (*Env, error) {
	env, err := cel.NewEnv(
		cel.Variable("inputs", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("item", cel.DynType),
		cel.Variable("items", cel.ListType(cel.DynType)),
		cel.Variable("nodes", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("now", cel.TimestampType),
		cel.Function("json",
			cel.Overload("json_dyn", []*cel.Type{cel.DynType}, cel.StringType,
				cel.UnaryBinding(jsonFn))),
		cel.Function("trim",
			cel.Overload("trim_string", []*cel.Type{cel.StringType}, cel.StringType,
				cel.UnaryBinding(func(v ref.Val) ref.Val {
					return types.String(strings.TrimSpace(string(v.(types.String))))
				}))),
		cel.Function("lines",
			cel.Overload("lines_string", []*cel.Type{cel.StringType}, cel.ListType(cel.StringType),
				cel.UnaryBinding(func(v ref.Val) ref.Val {
					return types.DefaultTypeAdapter.NativeToValue(splitLines(string(v.(types.String))))
				}))),
		// default(a, b) is a macro, not a function, so that an absent map key
		// (default(inputs.missing, "d")) is tolerated: it expands to
		// has(a) ? a : b when a is a field selection, and to a otherwise.
		cel.Macros(cel.GlobalMacro("default", 2, expandDefault)),
	)
	if err != nil {
		return nil, fmt.Errorf("expr: build CEL environment: %w", err)
	}
	return &Env{env: env}, nil
}

// errDefaultArg is the macro error text for a default() whose first argument
// is not a field selection; Compile attaches the help line.
const errDefaultArg = "default() needs a field selection like inputs.x as its first argument"

// expandDefault rewrites default(a.b.c, d) into
// has(a.b) && has(a.b.c) ? a.b.c : d, guarding every selection level so a
// missing parent yields d rather than "no such key". The first argument must
// be a chain of field selections rooted at an identifier.
func expandDefault(eh cel.MacroExprFactory, _ ast.Expr, args []ast.Expr) (ast.Expr, *common.Error) {
	a, d := args[0], args[1]
	var fields []string
	root := a
	for root.Kind() == ast.SelectKind {
		sel := root.AsSelect()
		if sel.IsTestOnly() {
			break
		}
		fields = append([]string{sel.FieldName()}, fields...)
		root = sel.Operand()
	}
	if root.Kind() != ast.IdentKind || len(fields) == 0 {
		return nil, eh.NewError(a.ID(), errDefaultArg)
	}
	var guard ast.Expr
	path := eh.NewIdent(root.AsIdent())
	for _, f := range fields {
		test := eh.NewPresenceTest(eh.Copy(path), f)
		path = eh.NewSelect(path, f)
		if guard == nil {
			guard = test
		} else {
			guard = eh.NewCall(operators.LogicalAnd, guard, test)
		}
	}
	return eh.NewCall(operators.Conditional, guard, path, d), nil
}

func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return []string{}
	}
	out := strings.Split(s, "\n")
	for i, l := range out {
		out[i] = strings.TrimSuffix(l, "\r")
	}
	return out
}

func jsonFn(v ref.Val) ref.Val {
	g, err := toGo(v)
	if err != nil {
		return types.NewErr("json: %v", err)
	}
	s, err := compactJSON(g)
	if err != nil {
		return types.NewErr("json: %v", err)
	}
	return types.String(s)
}

// compactJSON marshals v on one line without HTML escaping.
func compactJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// toGo converts a CEL value to plain Go: map[string]any, []any, string,
// int64, uint64, float64, bool, nil.
func toGo(v ref.Val) (any, error) {
	switch x := v.(type) {
	case types.Bool:
		return bool(x), nil
	case types.Int:
		return int64(x), nil
	case types.Uint:
		return uint64(x), nil
	case types.Double:
		return float64(x), nil
	case types.String:
		return string(x), nil
	case types.Bytes:
		return base64.StdEncoding.EncodeToString(x), nil
	case types.Timestamp:
		return x.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), nil
	case types.Duration:
		return x.String(), nil
	}
	if v == types.NullValue {
		return nil, nil
	}
	if l, ok := v.(traits.Lister); ok {
		out := []any{}
		for it := l.Iterator(); it.HasNext() == types.True; {
			e, err := toGo(it.Next())
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	}
	if m, ok := v.(traits.Mapper); ok {
		out := map[string]any{}
		for it := m.Iterator(); it.HasNext() == types.True; {
			k := it.Next()
			e, err := toGo(m.Get(k))
			if err != nil {
				return nil, err
			}
			out[fmt.Sprint(k.Value())] = e
		}
		return out, nil
	}
	if types.IsError(v) {
		return nil, v.Value().(error)
	}
	return nil, fmt.Errorf("unsupported value of type %s", v.Type().TypeName())
}

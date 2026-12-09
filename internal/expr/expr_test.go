package expr_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
)

func mustCompile(t *testing.T, s string) *expr.Template {
	t.Helper()
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := env.Compile(s)
	if err != nil {
		t.Fatalf("compile %q: %v", s, err)
	}
	return tpl
}

func TestScan(t *testing.T) {
	segs, err := expr.Scan("a ${{ x }} b")
	if err != nil {
		t.Fatal(err)
	}
	want := []expr.Segment{
		{Lit: "a ", Offset: 0},
		{Expr: "x", IsExpr: true, Offset: 2},
		{Lit: " b", Offset: 10},
	}
	if !reflect.DeepEqual(segs, want) {
		t.Errorf("got %+v want %+v", segs, want)
	}

	segs, err = expr.Scan(`${{ "}}" + y }}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || !segs[0].IsExpr || segs[0].Expr != `"}}" + y` {
		t.Errorf("got %+v", segs)
	}

	for _, in := range []string{`${{ x`, `${{ "}} }}`, `${{ 'a }}`} {
		_, err = expr.Scan(in)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != "M3101" {
			t.Errorf("%q: want M3101, got %v", in, err)
		}
	}
}

func TestScanStringForms(t *testing.T) {
	for _, in := range []string{
		`${{ 'a}}b' }}`,
		`${{ "a\"}}b" }}`,
		`${{ r"}}\" }}`,
		`${{ """}}""" }}`,
	} {
		segs, err := expr.Scan(in)
		if err != nil || len(segs) != 1 || !segs[0].IsExpr {
			t.Errorf("%q: segs=%+v err=%v", in, segs, err)
		}
	}
}

func TestEvalTyped(t *testing.T) {
	got, err := mustCompile(t, "${{ inputs.n + 1 }}").Eval(expr.Vars{Inputs: map[string]any{"n": int64(2)}})
	if err != nil {
		t.Fatal(err)
	}
	if got != int64(3) {
		t.Errorf("got %#v", got)
	}

	got, err = mustCompile(t, "${{ nodes.a.item }}").Eval(expr.Vars{
		Nodes: map[string]expr.NodeVars{"a": {Item: map[string]any{"k": "v"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]any{"k": "v"}) {
		t.Errorf("got %#v", got)
	}
}

func TestEvalInterpolated(t *testing.T) {
	got, err := mustCompile(t, "n=${{ inputs.n }} m=${{ inputs.m }}").Eval(expr.Vars{
		Inputs: map[string]any{"n": int64(2), "m": map[string]any{"x": int64(1)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != `n=2 m={"x":1}` {
		t.Errorf("got %#v", got)
	}
}

func TestEvalLiteralAndNodeFields(t *testing.T) {
	tpl := mustCompile(t, "plain")
	if !tpl.IsLiteral() {
		t.Error("want literal")
	}
	got, err := tpl.Eval(expr.Vars{})
	if err != nil || got != "plain" {
		t.Errorf("got %#v %v", got, err)
	}
	if mustCompile(t, "${{ 1 }}").IsLiteral() {
		t.Error("want non-literal")
	}

	v := expr.Vars{
		Nodes: map[string]expr.NodeVars{"a": {Items: []any{"x"}, State: "done", ExitCode: 3}},
		Now:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	for src, want := range map[string]any{
		"${{ nodes.a.state }}":     "done",
		"${{ nodes.a.exit_code }}": int64(3),
		"${{ nodes.a.items[0] }}":  "x",
		"${{ now.getFullYear() }}": int64(2026),
		"${{ [1, 2.5, true] }}":    []any{int64(1), 2.5, true},
	} {
		got, err := mustCompile(t, src).Eval(v)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %#v (%v) want %#v", src, got, err, want)
		}
	}

	// null renders as JSON null when interpolated, native nil when alone.
	got, err = mustCompile(t, "${{ null }}").Eval(expr.Vars{})
	if err != nil || got != nil {
		t.Errorf("got %#v %v", got, err)
	}
	got, _ = mustCompile(t, "x=${{ null }}").Eval(expr.Vars{})
	if got != "x=null" {
		t.Errorf("got %#v", got)
	}
}

func TestHelpers(t *testing.T) {
	got, err := mustCompile(t, "${{ json(items) }}").Eval(expr.Vars{Items: []any{1, "a"}})
	if err != nil || got != `[1,"a"]` {
		t.Errorf("json: got %#v %v", got, err)
	}

	got, err = mustCompile(t, `${{ default(inputs.missing, "d") }}`).Eval(expr.Vars{Inputs: map[string]any{}})
	if err != nil || got != "d" {
		t.Errorf("default absent: got %#v %v", got, err)
	}
	got, err = mustCompile(t, `${{ default(inputs.k, "d") }}`).Eval(expr.Vars{Inputs: map[string]any{"k": "v"}})
	if err != nil || got != "v" {
		t.Errorf("default present: got %#v %v", got, err)
	}

	got, err = mustCompile(t, `${{ lines("a\nb") }}`).Eval(expr.Vars{})
	if err != nil || !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Errorf("lines: got %#v %v", got, err)
	}

	got, err = mustCompile(t, `${{ trim("  hi \n") }}`).Eval(expr.Vars{})
	if err != nil || got != "hi" {
		t.Errorf("trim: got %#v %v", got, err)
	}
}

func TestRefs(t *testing.T) {
	r := mustCompile(t, "${{ nodes.plan.item.x + nodes.review.items[0] }} ${{ inputs.repo }} ${{ nodes.plan.state }}").Refs()
	want := expr.Refs{Nodes: []string{"plan", "review"}, Inputs: []string{"repo"}}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("got %+v", r)
	}

	r = mustCompile(t, `${{ default(inputs.b, inputs.a) }}`).Refs()
	if !reflect.DeepEqual(r.Inputs, []string{"a", "b"}) {
		t.Errorf("got %+v", r)
	}
}

func TestCompileError(t *testing.T) {
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.Compile("${{ 1 + }}")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M3101" {
		t.Fatalf("got %v", err)
	}

	// offset is exposed: error in 2nd expression of a longer string
	_, err = env.Compile("abc ${{ 1 }} ${{ 1 + }}")
	if !errors.As(err, &e) || e.Code != "M3101" || e.Where.Line != 1 || e.Where.Col < 15 {
		t.Errorf("got %+v", e)
	}

	// type-check failure is also M3101
	_, err = env.Compile("${{ nosuchvar + 1 }}")
	if !errors.As(err, &e) || e.Code != "M3101" {
		t.Errorf("got %v", err)
	}

	// unterminated
	_, err = env.Compile("${{ x")
	if !errors.As(err, &e) || e.Code != "M3101" {
		t.Errorf("got %v", err)
	}
}

func TestEvalError(t *testing.T) {
	_, err := mustCompile(t, "${{ inputs.missing }}").Eval(expr.Vars{})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M3101" {
		t.Errorf("got %v", err)
	}
}

func compileErr(t *testing.T, src string) *errs.Error {
	t.Helper()
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.Compile(src)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M3101" {
		t.Fatalf("%s: want M3101, got %v", src, err)
	}
	return e
}

func TestDefaultNested(t *testing.T) {
	src := `${{ default(inputs.a.b, "d") }}`
	cases := []struct {
		name   string
		inputs map[string]any
		want   any
	}{
		{"parent missing", map[string]any{}, "d"},
		{"child missing", map[string]any{"a": map[string]any{}}, "d"},
		{"present", map[string]any{"a": map[string]any{"b": "v"}}, "v"},
	}
	for _, c := range cases {
		got, err := mustCompile(t, src).Eval(expr.Vars{Inputs: c.inputs})
		if err != nil || got != c.want {
			t.Errorf("%s: got %#v %v want %#v", c.name, got, err, c.want)
		}
	}
	got, err := mustCompile(t, `${{ default(inputs.a.b.c, "d") }}`).Eval(expr.Vars{
		Inputs: map[string]any{"a": map[string]any{}},
	})
	if err != nil || got != "d" {
		t.Errorf("three deep: got %#v %v", got, err)
	}
}

func TestDefaultPresentNullKeyIsNull(t *testing.T) {
	// Deliberate: a key that is present but null is not absent.
	got, err := mustCompile(t, `${{ default(inputs.a, "d") }}`).Eval(expr.Vars{
		Inputs: map[string]any{"a": nil},
	})
	if err != nil || got != nil {
		t.Errorf("got %#v %v want nil", got, err)
	}
}

func TestDefaultNeedsSelection(t *testing.T) {
	for _, src := range []string{
		`${{ default(item, "d") }}`,
		`${{ default(inputs["k"], "d") }}`,
		`${{ default("x", "d") }}`,
		`${{ default(items[0], "d") }}`,
	} {
		e := compileErr(t, src)
		if !strings.Contains(e.Message, "default() needs a field selection like inputs.x as its first argument") {
			t.Errorf("%s: message %q", src, e.Message)
		}
		if strings.Join(e.Help, "; ") != "use: x != null ? x : fallback" {
			t.Errorf("%s: help %q", src, strings.Join(e.Help, "; "))
		}
	}
}

func TestRefsLiteralKeys(t *testing.T) {
	r := mustCompile(t, `${{ nodes["a"].item + nodes.b.x }}`).Refs()
	if !reflect.DeepEqual(r.Nodes, []string{"a", "b"}) {
		t.Errorf("nodes: got %+v", r)
	}
	r = mustCompile(t, `${{ inputs["k"] + inputs.j }}`).Refs()
	if !reflect.DeepEqual(r.Inputs, []string{"j", "k"}) {
		t.Errorf("inputs: got %+v", r)
	}
	// bare inputs is allowed and adds no refs.
	r = mustCompile(t, `${{ json(inputs) }}`).Refs()
	if len(r.Inputs) != 0 || len(r.Nodes) != 0 {
		t.Errorf("bare inputs: got %+v", r)
	}
	// dynamic inputs key is allowed, no refs.
	r = mustCompile(t, `${{ inputs[item] }}`).Refs()
	if len(r.Inputs) != 0 {
		t.Errorf("dynamic inputs key: got %+v", r)
	}
}

func TestRefsRejectNonLiteralNodes(t *testing.T) {
	for _, src := range []string{
		`${{ json(nodes) }}`,
		`${{ nodes }}`,
		`${{ nodes[inputs.x] }}`,
		`${{ nodes[item].state }}`,
		`${{ "a" in nodes }}`,
	} {
		e := compileErr(t, src)
		if !strings.Contains(e.Message, `reference nodes by a literal id (nodes.<id> or nodes["<id>"]) so mill can order steps`) {
			t.Errorf("%s: message %q", src, e.Message)
		}
	}
}

func TestScanNestedBraces(t *testing.T) {
	segs, err := expr.Scan(`${{ {"a": {"b": 1}} }}`)
	if err != nil || len(segs) != 1 || !segs[0].IsExpr || segs[0].Expr != `{"a": {"b": 1}}` {
		t.Errorf("segs=%+v err=%v", segs, err)
	}
	got, err := mustCompile(t, `${{ {"a": {"b": 1}} }}`).Eval(expr.Vars{})
	want := map[string]any{"a": map[string]any{"b": int64(1)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v %v", got, err)
	}
	// braces inside strings do not count; two expressions still split.
	segs, err = expr.Scan(`${{ "{" }}x${{ {"a": 1} }}`)
	if err != nil || len(segs) != 3 {
		t.Errorf("segs=%+v err=%v", segs, err)
	}
	// unbalanced open brace never closes.
	if _, err = expr.Scan(`${{ { }}`); err == nil {
		t.Error("want unterminated error")
	}
}

func TestCostLimit(t *testing.T) {
	big := make([]any, 1000)
	for i := range big {
		big[i] = int64(i)
	}
	_, err := mustCompile(t, `${{ items.map(a, items.map(b, items.map(c, a + b + c))) }}`).Eval(expr.Vars{Items: big})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M3101" || !strings.Contains(e.Message, "cost limit") {
		t.Errorf("got %v", err)
	}
}

func TestTemplateString(t *testing.T) {
	if got := mustCompile(t, "a ${{1+1}} b").String(); got != "a ${{ 1+1 }} b" {
		t.Errorf("String = %q", got)
	}
}

// An error on a later line of a multi-line expression lands on that line.
func TestCompileErrorMultiline(t *testing.T) {
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.Compile("${{ 1 +\n  é + }}")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != "M3101" || e.Where.Line != 2 {
		t.Errorf("got %+v", e)
	}
}

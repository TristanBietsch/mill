package expr_test

import (
	"errors"
	"reflect"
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
	if !errors.As(err, &e) || e.Code != "M3101" || e.Line != 1 || e.Col < 15 {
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

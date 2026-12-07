package pipeline_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

type fakeParts map[string]partproto.Manifest

func (f fakeParts) Manifest(id string) (partproto.Manifest, bool) { m, ok := f[id]; return m, ok }

func (f fakeParts) IDs() []string {
	ids := make([]string, 0, len(f))
	for id := range f {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

var parts = fakeParts{
	"sh": {ID: "sh"}, "agent": {ID: "agent", Flags: partproto.Flags{Agent: true}}, "stdout": {ID: "stdout"},
	"if":    {ID: "if", Out: []string{"true", "false"}, PerItem: []string{"cond"}},
	"map":   {ID: "map", PerItem: []string{"expr"}},
	"check": {ID: "check", Out: []string{"true", "false"}},
}

// ins renders a node's inputs as "a b.true".
func ins(n *pipeline.Node) string {
	s := make([]string, len(n.In))
	for i, r := range n.In {
		s[i] = r.String()
	}
	return strings.Join(s, " ")
}

func parse(t *testing.T, src string) *pipeline.Spec {
	t.Helper()
	s, err := pipeline.Parse("t.mill.yaml", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return s
}

func compile(s *pipeline.Spec) (*pipeline.Graph, error) {
	env, err := expr.NewEnv()
	if err != nil {
		return nil, err
	}
	return pipeline.Compile(s, env, parts)
}

func mustCompile(t *testing.T, src string) *pipeline.Graph {
	t.Helper()
	g, err := compile(parse(t, src))
	if err != nil {
		t.Fatalf("compile: %v", errs.Human(err))
	}
	return g
}

func asErr(t *testing.T, err error) *errs.Error {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("want *errs.Error, got %T: %v", err, err)
	}
	return e
}

func compileErr(t *testing.T, src string) *errs.Error {
	t.Helper()
	_, err := compile(parse(t, src))
	if err == nil {
		t.Fatal("want compile error, got nil")
	}
	return asErr(t, err)
}

func node(g *pipeline.Graph, id string) *pipeline.Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

func ids(g *pipeline.Graph) []string {
	var out []string
	for _, n := range g.Nodes {
		out = append(out, n.ID)
	}
	return out
}

func TestParseOrder(t *testing.T) {
	s := parse(t, `mill: 1
name: order
inputs:
  z: {type: string}
  a: {type: string}
nodes:
  b: {uses: sh}
  a: {uses: sh}
outputs:
  y: "1"
  x: "2"
`)
	if s.Nodes[0].ID != "b" || s.Nodes[1].ID != "a" {
		t.Errorf("node order: %+v", s.Nodes)
	}
	if s.Inputs[0].Name != "z" || s.Inputs[1].Name != "a" {
		t.Errorf("input order: %+v", s.Inputs)
	}
	if s.Outputs[0].Name != "y" || s.Outputs[1].Name != "x" {
		t.Errorf("output order: %+v", s.Outputs)
	}
	if s.Nodes[0].Pos != (pipeline.Pos{Line: 7, Col: 3}) {
		t.Errorf("node b pos: %+v", s.Nodes[0].Pos)
	}
	if s.Mill != 1 || s.Name != "order" || s.Path != "t.mill.yaml" {
		t.Errorf("header: %+v", s)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name, src, code, msg string
		line                 int
	}{
		{"bad indentation", "mill: 1\nname: x\nnodes:\n  a:\n\tuses: sh\n", "M2101", "", 5},
		{"yaml syntax", "mill: 1\nnodes: [\n", "M2101", "", 0},
		{"mill 2", "mill: 2\nname: x\nnodes:\n  a: {uses: sh}\n", "M3001", "unsupported mill version 2", 1},
		{"mill missing", "name: x\nnodes:\n  a: {uses: sh}\n", "M3002", `missing required key "mill"`, 0},
		{"mill not int", "mill: one\nnodes:\n  a: {uses: sh}\n", "M3001", "unsupported mill version one", 1},
		{"nodes missing", "mill: 1\nname: x\n", "M3002", `missing required key "nodes"`, 0},
		{"top-level unknown", "mill: 1\nname: x\ntags: [a]\nnodes:\n  a: {uses: sh}\n", "M3001", `unknown key "tags"`, 3},
		{"node unknown key", "mill: 1\nname: x\nnodes:\n  a:\n    uses: sh\n    cache: 3\n", "M3001", `unknown key "cache"`, 6},
		{"missing uses", "mill: 1\nname: x\nnodes:\n  a:\n    with: {run: x}\n", "M3002", `node "a" is missing required key "uses"`, 4},
		{"duplicate node", "mill: 1\nname: x\nnodes:\n  a: {uses: sh}\n  a: {uses: sh}\n", "M2101", `duplicate key "a"`, 5},
		{"with not map", "mill: 1\nname: x\nnodes:\n  a:\n    uses: sh\n    with: [1]\n", "M2101", "`with` must be a mapping", 6},
		{"in wrong type", "mill: 1\nname: x\nnodes:\n  a:\n    uses: sh\n    in: {x: 1}\n", "M2101", "`in` must be a node id or a list of node ids", 6},
		{"input unknown key", "mill: 1\nname: x\ninputs:\n  r:\n    kind: string\nnodes:\n  a: {uses: sh}\n", "M3001", `unknown key "kind"`, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := pipeline.Parse("p.mill.yaml", []byte(c.src))
			if err == nil {
				t.Fatal("want error")
			}
			e := asErr(t, err)
			if e.Code != c.code {
				t.Errorf("code %s, want %s (%s)", e.Code, c.code, e.Message)
			}
			if c.msg != "" && e.Message != c.msg {
				t.Errorf("message %q, want %q", e.Message, c.msg)
			}
			if c.line != 0 && e.Where.Line != c.line {
				t.Errorf("line %d, want %d", e.Where.Line, c.line)
			}
			if e.Where.File != "p.mill.yaml" {
				t.Errorf("file %q", e.Where.File)
			}
			if c.line != 0 && e.Where.Source == "" {
				t.Error("want Source line")
			}
		})
	}
}

func TestPrimaryUpstream(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  plan: {uses: sh}
  review:
    uses: agent
    with: {prompt: "${{ nodes.plan.item }}"}
  pr:
    uses: sh
    with:
      run: "echo ${{ nodes.review.item }} ${{ nodes.plan.item }}"
`)
	pr := node(g, "pr")
	if ins(pr) != "review" {
		t.Errorf("pr.In = %v", pr.In)
	}
	if !reflect.DeepEqual(pr.After, []string{"plan", "review"}) {
		t.Errorf("pr.After = %v", pr.After)
	}
	if pr.Source || node(g, "review").Source || !node(g, "plan").Source {
		t.Error("only plan is a source")
	}
	if ins(node(g, "review")) != "plan" {
		t.Errorf("review.In = %v", node(g, "review").In)
	}
}

func TestExplicitIn(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  a: {uses: sh}
  b: {uses: sh}
  c:
    uses: sh
    in: [a, b]
    with: {run: "echo ${{ nodes.a.item }}"}
  d:
    uses: sh
    in: a
`)
	if got := ins(node(g, "c")); got != "a b" {
		t.Errorf("c.In = %v", got)
	}
	if got := node(g, "c").After; !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("c.After = %v", got)
	}
	if got := ins(node(g, "d")); got != "a" {
		t.Errorf("d.In (scalar form) = %v", got)
	}
	if node(g, "c").Source || node(g, "d").Source {
		t.Error("nodes with in: are not sources")
	}
}

func TestAmbiguous(t *testing.T) {
	e := compileErr(t, `mill: 1
name: t
nodes:
  a: {uses: sh}
  b: {uses: sh}
  c:
    uses: sh
    with: {run: "echo ${{ nodes.a.item }} ${{ nodes.b.item }}"}
`)
	if e.Code != "M3021" || strings.Join(e.Help, "; ") != "in: [a, b]" {
		t.Errorf("got %s help %q", e.Code, strings.Join(e.Help, "; "))
	}
	if e.Where.Line != 6 || e.Where.File != "t.mill.yaml" {
		t.Errorf("pos %s:%d", e.Where.File, e.Where.Line)
	}
}

func TestCycle(t *testing.T) {
	e := compileErr(t, `mill: 1
name: t
nodes:
  a:
    uses: sh
    with: {x: "${{ nodes.b.item }}"}
  b:
    uses: sh
    with: {x: "${{ nodes.a.item }}"}
`)
	if e.Code != "M3020" || !strings.Contains(e.Message, "a → b → a") {
		t.Errorf("got %s: %s", e.Code, e.Message)
	}
	e = compileErr(t, "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n    with: {x: \"${{ nodes.a.item }}\"}\n")
	if e.Code != "M3020" || !strings.Contains(e.Message, "a → a") {
		t.Errorf("self cycle: %s: %s", e.Code, e.Message)
	}
}

func TestUnknownRefs(t *testing.T) {
	src := `mill: 1
name: t
inputs:
  repo: {type: string}
nodes:
  plan: {uses: sh}
  show:
    uses: sh
    with:
      run: echo ${{ nodes.plann.item }}
`
	e := compileErr(t, src)
	if e.Code != "M3012" {
		t.Fatalf("code %s", e.Code)
	}
	if e.Where.Line != 10 || e.Where.Col != 27 || e.Where.Span != 5 {
		t.Errorf("pos %d:%d span %d, want 10:27 span 5 (under plann)", e.Where.Line, e.Where.Col, e.Where.Span)
	}
	if strings.Join(e.Suggestions, "; ") != "nodes.plan" {
		t.Errorf("suggestions %q", strings.Join(e.Suggestions, "; "))
	}
	if !strings.Contains(e.Where.Source, "plann") || e.Where.File != "t.mill.yaml" {
		t.Errorf("source %q file %q", e.Where.Source, e.Where.File)
	}

	e = compileErr(t, strings.Replace(src, "nodes.plann.item", "inputs.rep", 1))
	if e.Code != "M3013" || strings.Join(e.Suggestions, "; ") != "inputs.repo" || e.Where.Line != 10 {
		t.Errorf("inputs: %s %q line %d", e.Code, strings.Join(e.Suggestions, "; "), e.Where.Line)
	}

	e = compileErr(t, strings.Replace(src, "nodes.plann.item", `nodes["zzzzzz"].item`, 1))
	if e.Code != "M3012" || strings.Join(e.Help, "; ") == "" || len(e.Suggestions) != 0 {
		t.Errorf("far name: %s help %q", e.Code, strings.Join(e.Help, "; "))
	}

	// Unknown ids in outputs and in `in:` too.
	e = compileErr(t, "mill: 1\nname: t\nnodes:\n  a: {uses: sh}\noutputs:\n  x: ${{ nodes.b.item }}\n")
	if e.Code != "M3012" || e.Where.Line != 6 {
		t.Errorf("outputs: %s line %d", e.Code, e.Where.Line)
	}
	e = compileErr(t, "mill: 1\nname: t\nnodes:\n  aa: {uses: sh}\n  b:\n    uses: sh\n    in: [ab]\n")
	if e.Code != "M3012" || e.Where.Line != 7 || strings.Join(e.Suggestions, "; ") != "aa" {
		t.Errorf("in: %s line %d suggestions %q", e.Code, e.Where.Line, strings.Join(e.Suggestions, "; "))
	}
}

func TestUnknownPart(t *testing.T) {
	e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a:\n    uses: http\n")
	if e.Code != "M3010" || e.Message != `unknown part "http"` || !strings.Contains(strings.Join(e.Help, " "), "parts: agent, check, if, map, sh, stdout") {
		t.Errorf("got %s: %s", e.Code, e.Message)
	}
	if e.Where.Line != 5 || e.Where.Col != 11 || e.Where.Span != 4 {
		t.Errorf("pos %d:%d span %d, want 5:11 span 4", e.Where.Line, e.Where.Col, e.Where.Span)
	}
}

// TestSpans pins the caret span (bytes from Col) of each code that has one.
func TestSpans(t *testing.T) {
	const head = "mill: 1\nname: t\ninputs:\n  repo: {type: string}\nnodes:\n  test: {uses: if}\n"
	for _, c := range []struct {
		name, src, code string
		col, span       int
	}{
		{"M3001 key", "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n    cache: 3\n", "M3001", 5, 5},
		{"M3010 part id", "mill: 1\nname: t\nnodes:\n  a:\n    uses: http\n", "M3010", 11, 4},
		{"M3011 port", head + "  b:\n    uses: sh\n    in: test.maybe\n", "M3011", 14, 5},
		{"M3011 no out port", head + "  b:\n    uses: sh\n    in: test\n", "M3011", 9, 4},
		{"M3012 name", head + "  b:\n    uses: sh\n    with:\n      run: echo ${{ nodes.plann.item }}\n", "M3012", 27, 5},
		{"M3012 in", head + "  b:\n    uses: sh\n    in: [tes]\n", "M3012", 10, 3},
		{"M3013 name", head + "  b:\n    uses: sh\n    with:\n      run: echo ${{ inputs.rpo }}\n", "M3013", 28, 3},
	} {
		spec, err := pipeline.Parse("t.mill.yaml", []byte(c.src))
		if err == nil {
			_, err = compile(spec)
		}
		e := asErr(t, err)
		if e.Code != c.code || e.Where.Col != c.col || e.Where.Span != c.span {
			t.Errorf("%s: %s col %d span %d, want %s col %d span %d (%s)", c.name, e.Code, e.Where.Col, e.Where.Span, c.code, c.col, c.span, e.Message)
		}
	}
}

func TestSources(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  second: {uses: sh}
  first: {uses: sh}
`)
	if !reflect.DeepEqual(ids(g), []string{"second", "first"}) {
		t.Errorf("order %v", ids(g))
	}
	for _, n := range g.Nodes {
		if !n.Source || len(n.In) != 0 || len(n.After) != 0 {
			t.Errorf("%s: %+v", n.ID, n)
		}
	}
}

func TestTopoTieBreak(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  c:
    uses: sh
    with: {x: "${{ nodes.a.item }}"}
  b: {uses: sh}
  a: {uses: sh}
  d:
    uses: sh
    with: {x: "${{ nodes.c.item }}"}
`)
	// ready initially: b, a (file order b before a); after a: c; then d.
	if got := ids(g); !reflect.DeepEqual(got, []string{"b", "a", "c", "d"}) {
		t.Errorf("order %v", got)
	}
}

func TestInputsAndLiterals(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "hello.mill.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := pipeline.Parse("hello.mill.yaml", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Inputs) != 3 {
		t.Fatalf("inputs %+v", s.Inputs)
	}
	who, times, ratio := s.Inputs[0], s.Inputs[1], s.Inputs[2]
	if who.Type != "string" || who.Default != "mill" || !who.HasDefault || who.Description != "Whom to greet" {
		t.Errorf("who %+v", who)
	}
	if v, ok := times.Default.(int64); !ok || v != 2 {
		t.Errorf("times default %#v, want int64(2)", times.Default)
	}
	if v, ok := ratio.Default.(float64); !ok || v != 1.5 {
		t.Errorf("ratio default %#v, want float64(1.5)", ratio.Default)
	}
	g, err := compile(s)
	if err != nil {
		t.Fatal(errs.Human(err))
	}
	if g.Name != "hello" || len(g.Outputs) != 1 || g.Outputs[0].Name != "greeting" {
		t.Errorf("graph %+v", g)
	}
	if !reflect.DeepEqual(ids(g), []string{"greet", "show"}) {
		t.Errorf("order %v", ids(g))
	}
	if g.Nodes[0].IO != "plain" {
		t.Errorf("io %q", g.Nodes[0].IO)
	}
}

func TestWithTree(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  a:
    uses: sh
    with:
      n: 3
      f: 2.5
      ok: true
      nothing: null
      list: [1, "x ${{ inputs.k }}"]
      deep: {s: "lit"}
inputs:
  k: {type: string}
`)
	w, ok := node(g, "a").With.(map[string]any)
	if !ok {
		t.Fatalf("With is %T", node(g, "a").With)
	}
	if w["n"] != int64(3) || w["f"] != 2.5 || w["ok"] != true || w["nothing"] != nil {
		t.Errorf("scalars %#v", w)
	}
	l := w["list"].([]any)
	if l[0] != int64(1) {
		t.Errorf("list[0] %#v", l[0])
	}
	if tpl, ok := l[1].(*expr.Template); !ok || tpl.IsLiteral() {
		t.Errorf("list[1] %#v", l[1])
	}
	if tpl, ok := w["deep"].(map[string]any)["s"].(*expr.Template); !ok || !tpl.IsLiteral() {
		t.Errorf("deep.s %#v", w["deep"])
	}
}

func TestExprErrorPositions(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "bad-expr.mill.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quotedOnly := strings.Replace(string(data), "      plain: x ${{ 1 + }} y\n", "", 1)
	for _, c := range []struct {
		name string
		src  string
		line int
	}{
		{"plain", string(data), 7},
		{"quoted", quotedOnly, 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := compileErr(t, c.src)
			if e.Code != "M3101" {
				t.Fatalf("code %s: %s", e.Code, e.Message)
			}
			if e.Where.File != "t.mill.yaml" || e.Where.Line != c.line {
				t.Errorf("pos %s:%d:%d, want line %d", e.Where.File, e.Where.Line, e.Where.Col, c.line)
			}
			if strings.Contains(e.Message, "(offset") {
				t.Errorf("message keeps relative offset: %q", e.Message)
			}
			if !strings.Contains(e.Where.Source, "${{ 1 + }}") {
				t.Fatalf("source %q", e.Where.Source)
			}
			// the error lands inside the expression: after `${{`, no later than `}}`.
			lo := strings.Index(e.Where.Source, "${{") + 1
			hi := strings.Index(e.Where.Source, "}}") + 1
			if e.Where.Col < lo || e.Where.Col > hi {
				t.Errorf("col %d outside [%d,%d] in %q", e.Where.Col, lo, hi, e.Where.Source)
			}
		})
	}
}

func TestBlockScalarPosition(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "block-error.mill.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e := compileErr(t, string(data))
	if e.Code != "M3012" {
		t.Fatalf("code %s", e.Code)
	}
	// `        echo ${{ nodes.nope.item }}` is file line 9; `nope` is at col 24.
	if e.Where.Line != 9 || e.Where.Col != 24 || e.Where.Span != 4 {
		t.Errorf("pos %d:%d span %d, want 9:24 span 4", e.Where.Line, e.Where.Col, e.Where.Span)
	}
	if e.Where.Source != "        echo ${{ nodes.nope.item }}" {
		t.Errorf("source %q", e.Where.Source)
	}
}

func TestBlockScalarExprError(t *testing.T) {
	e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n    with:\n      run: |\n        echo one\n        echo ${{ 1 + }}\n")
	if e.Code != "M3101" || e.Where.Line != 9 {
		t.Fatalf("got %s line %d: %s", e.Code, e.Where.Line, e.Message)
	}
	// The error points inside the expression on the file line.
	if e.Where.Col < 14 || e.Where.Col > len(e.Where.Source) {
		t.Errorf("col %d in %q", e.Where.Col, e.Where.Source)
	}
}

func TestBundleHash(t *testing.T) {
	src := []byte("mill: 1\nname: t\nnodes:\n  a: {uses: sh}\n")
	s, err := pipeline.Parse("/x/y.mill.yaml", src)
	if err != nil {
		t.Fatal(err)
	}
	g, err := compile(s)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(src)
	all := sha256.Sum256([]byte("mill-bundle-v1\n/x/y.mill.yaml\n" + hex.EncodeToString(sum[:])))
	want := "sha256:" + hex.EncodeToString(all[:])
	if g.BundleHash != want {
		t.Errorf("hash %s want %s", g.BundleHash, want)
	}
}

func TestNameRequired(t *testing.T) {
	_, err := pipeline.Parse("/x/demo.mill.yaml", []byte("mill: 1\nnodes:\n  a: {uses: sh}\n"))
	if err == nil {
		t.Fatal("want error for missing name (no file-stem fallback)")
	}
	e := asErr(t, err)
	if e.Code != "M3002" || e.Message != `missing required key "name"` {
		t.Errorf("got %s: %s", e.Code, e.Message)
	}
	if e.Where.Line != 1 || e.Where.Col != 1 || e.Where.File != "/x/demo.mill.yaml" {
		t.Errorf("pos %s:%d:%d, want 1:1", e.Where.File, e.Where.Line, e.Where.Col)
	}
	if strings.Join(e.Help, "; ") != "add: name: <kebab-case-id>" {
		t.Errorf("help %q", strings.Join(e.Help, "; "))
	}
}

func TestNameNotKebab(t *testing.T) {
	for _, bad := range []string{"Issue-To-PR", "issue_to_pr", "issue--pr", "-issue", "issue-", "has space", `""`} {
		t.Run(bad, func(t *testing.T) {
			src := "mill: 1\nname: " + bad + "\nnodes:\n  a: {uses: sh}\n"
			_, err := pipeline.Parse("p.mill.yaml", []byte(src))
			if err == nil {
				t.Fatal("want error")
			}
			e := asErr(t, err)
			val := strings.Trim(bad, `"`)
			if e.Code != "M1210" || e.Message != `pipeline name "`+val+`" must be lowercase kebab-case` {
				t.Errorf("got %s: %s", e.Code, e.Message)
			}
			if e.Where.Line != 2 || e.Where.Col != 7 || e.Where.File != "p.mill.yaml" {
				t.Errorf("pos %s:%d:%d, want 2:7", e.Where.File, e.Where.Line, e.Where.Col)
			}
			if strings.Join(e.Help, "; ") != "use lowercase letters, digits and dashes, e.g. issue-to-pr" {
				t.Errorf("help %q", strings.Join(e.Help, "; "))
			}
			if e.Where.Source != "name: "+bad {
				t.Errorf("source %q", e.Where.Source)
			}
		})
	}
}

func TestNameValid(t *testing.T) {
	for _, name := range []string{"issue-to-pr", "a", "v2-build", "123"} {
		g := mustCompile(t, "mill: 1\nname: "+name+"\nnodes:\n  a: {uses: sh}\n")
		if g.Name != name {
			t.Errorf("graph name %q, want %q", g.Name, name)
		}
	}
}

func TestExprErrorPositionsShifted(t *testing.T) {
	// An escape in a quoted scalar and a folded plain scalar both shift
	// offsets inside the string; the error still lands on the right file line.
	cases := []struct {
		name, with string
		line, col  int
	}{
		{"escape", `      x: "abc\n ${{ 1 + }}"`, 7, 24},
		{"multiline plain", "      x: plain one\n        two ${{ 1 + }}", 8, 20},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n    with:\n"+c.with+"\n")
			if e.Code != "M3101" || e.Where.Line != c.line || e.Where.Col != c.col {
				t.Errorf("got %s %d:%d, want %d:%d", e.Code, e.Where.Line, e.Where.Col, c.line, c.col)
			}
			if !strings.Contains(e.Where.Source, "${{ 1 + }}") {
				t.Errorf("source %q", e.Where.Source)
			}
		})
	}
}

func TestBareNodesRefMapped(t *testing.T) {
	e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n    with:\n      x: ${{ nodes }}\n")
	if e.Code != "M3101" || e.Where.Line != 7 || e.Where.File != "t.mill.yaml" {
		t.Errorf("got %s %s:%d", e.Code, e.Where.File, e.Where.Line)
	}
}

func TestCompile_PortRefs(t *testing.T) {
	const src = `mill: 1
name: t
nodes:
  a: {uses: sh}
  test:
    uses: if
    in: a
    with: {cond: "${{ item.ok }}"}
  yes: {uses: sh, in: test.true}
  both: {uses: sh, in: [test.false, a]}
`
	g := mustCompile(t, src)
	if ins(node(g, "yes")) != "test.true" || ins(node(g, "both")) != "test.false a" {
		t.Errorf("yes.In = %q, both.In = %q", ins(node(g, "yes")), ins(node(g, "both")))
	}
	if got := node(g, "test").Ports; !reflect.DeepEqual(got, []string{"true", "false"}) {
		t.Errorf("test.Ports = %v", got)
	}
	if got := node(g, "a").Ports; !reflect.DeepEqual(got, []string{"out"}) {
		t.Errorf("a.Ports = %v, want the default", got)
	}

	// An unknown port, and a bare reference to a part with no "out".
	e := compileErr(t, strings.Replace(src, "in: test.true", "in: test.maybe", 1))
	if e.Code != "M3011" || e.Where.Line != 9 || !strings.Contains(e.Message, `no port "maybe"`) ||
		strings.Join(e.Help, "") != "in: test.true  ·  in: test.false" {
		t.Errorf("unknown port: %s line %d %q help %q", e.Code, e.Where.Line, e.Message, e.Help)
	}
	e = compileErr(t, strings.Replace(src, "in: test.true", "in: test", 1))
	if e.Code != "M3011" || !strings.Contains(e.Message, `no "out" port`) {
		t.Errorf("bare ref: %s %q", e.Code, e.Message)
	}
	// A port on a part that only has "out".
	e = compileErr(t, strings.Replace(src, "in: test.true", "in: a.true", 1))
	if e.Code != "M3011" || strings.Join(e.Help, "") != "in: a.out" {
		t.Errorf("port on a plain part: %s help %q", e.Code, e.Help)
	}
	// "out" may be named.
	if g := mustCompile(t, strings.Replace(src, "in: test.true", "in: a.out", 1)); ins(node(g, "yes")) != "a.out" {
		t.Errorf("explicit out: %q", ins(node(g, "yes")))
	}
}

func TestCompile_PerItemFieldsAreSplitOff(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  a: {uses: sh}
  b: {uses: sh}
  m:
    uses: map
    in: a
    with:
      expr: {n: "${{ item.n * 2 }}", from: "${{ nodes.b.item }}"}
      note: "${{ size(items) }}"
`)
	m := node(g, "m")
	with, _ := m.With.(map[string]any)
	if _, inWith := with["expr"]; inWith || with["note"] == nil {
		t.Errorf("With = %v: expr must be split off, note kept", with)
	}
	if _, ok := m.PerItem["expr"].(map[string]any); !ok {
		t.Errorf("PerItem = %v, want the compiled expr tree", m.PerItem)
	}
	if m.PerItemSrc["expr"] != `{"from":"${{ nodes.b.item }}","n":"${{ item.n * 2 }}"}` {
		t.Errorf("PerItemSrc = %q", m.PerItemSrc["expr"])
	}
	// A reference inside a per-item field still orders the nodes.
	if !reflect.DeepEqual(m.After, []string{"a", "b"}) {
		t.Errorf("After = %v, want a and b", m.After)
	}
	// And is still checked.
	e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a: {uses: sh}\n  m:\n    uses: map\n    in: a\n    with:\n      expr: ${{ nodes.nope.item }}\n")
	if e.Code != "M3012" || e.Where.Line != 9 {
		t.Errorf("unknown node in a per-item field: %s line %d", e.Code, e.Where.Line)
	}
}

func TestParse_NodeIDRule(t *testing.T) {
	for _, id := range []string{"a.b", "a b", "-a", "a/b", "é"} {
		_, err := pipeline.Parse("t.mill.yaml", []byte("mill: 1\nname: t\nnodes:\n  \""+id+"\": {uses: sh}\n"))
		e, ok := errs.As(err)
		if !ok || e.Code != "M1210" || e.Where.Line != 4 {
			t.Errorf("%q: err = %v, want M1210 at line 4", id, err)
		}
	}
	for _, id := range []string{"a", "A1", "hand-back", "give_up", "9lives"} {
		if _, err := pipeline.Parse("t.mill.yaml", []byte("mill: 1\nname: t\nnodes:\n  "+id+": {uses: sh}\n")); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestParse_NodeKeys(t *testing.T) {
	g := mustCompile(t, `mill: 1
name: t
nodes:
  a: {uses: sh}
  b:
    uses: sh
    in: a
    mode: each
    concurrency: 2
    when: ${{ size(items) > 0 }}
    on_error: continue
    needs: [c]
  c: {uses: sh}
  d: {uses: sh, in: a, mode: each}
  e: {uses: map, with: {expr: 1}, when: "${{ nodes.a.state == 'done' }}"}
`)
	b := node(g, "b")
	if b.Mode != pipeline.ModeEach || b.Concurrency != 2 || b.When == nil || b.OnError != pipeline.OnErrorContinue {
		t.Errorf("b = %+v", b)
	}
	// needs orders the node and does not feed it.
	if !reflect.DeepEqual(b.After, []string{"a", "c"}) || ins(b) != "a" {
		t.Errorf("b.After = %v, In = %q", b.After, ins(b))
	}
	if a := node(g, "a"); a.Mode != pipeline.ModeBatch || a.Concurrency != 0 || a.When != nil || a.OnError != pipeline.OnErrorFail || a.Light {
		t.Errorf("defaults: %+v", a)
	}
	if d := node(g, "d"); d.Concurrency != pipeline.DefaultConcurrency {
		t.Errorf("each without concurrency = %d", d.Concurrency)
	}
	// A reference in `when` is a reference like any other: it can name the input.
	if e := node(g, "e"); ins(e) != "a" || e.Source {
		t.Errorf("e.In = %q source %v, want a from its when", ins(e), e.Source)
	}
}

func TestParse_NodeKeyErrors(t *testing.T) {
	const head = "mill: 1\nname: t\nnodes:\n  a: {uses: sh}\n  b:\n    uses: sh\n    in: a\n"
	cases := []struct {
		name, body, code, want string
		line                   int
	}{
		{"mode", "    mode: stream\n", "M3201", "`mode` must be batch or each", 8},
		{"concurrency zero", "    mode: each\n    concurrency: 0\n", "M3201", "whole number from 1 to 1024", 9},
		{"concurrency text", "    mode: each\n    concurrency: many\n", "M3201", "whole number", 9},
		{"concurrency without each", "    concurrency: 2\n", "M3201", "needs `mode: each`", 8},
		{"on_error", "    on_error: route\n", "M3201", "fail or continue", 8},
		{"needs unknown", "    needs: [zz]\n", "M3012", `unknown node "zz"`, 8},
		{"when unknown node", "    when: ${{ nodes.zz.item }}\n", "M3012", `unknown node "zz"`, 8},
		{"when syntax", "    when: ${{ 1 + }}\n", "M3101", "", 8},
		{"when reads item", "    when: ${{ item.ok }}\n", "M3101", "cannot read `item`", 8},
		{"no error port", "  c: {uses: sh, in: b.error}\n", "M3011", `no port "error"`, 8},
		{"still unknown", "    cache: {ttl: 2}\n", "M3001", `unknown key "cache"`, 8},
	}
	for _, c := range cases {
		spec, err := pipeline.Parse("t.mill.yaml", []byte(head+c.body))
		if err == nil {
			_, err = compile(spec)
		}
		e, ok := errs.As(err)
		if !ok || e.Code != c.code || !strings.Contains(e.Message, c.want) || e.Where.Line != c.line {
			t.Errorf("%s: err = %v (line %d), want %s %q at line %d", c.name, err, lineOf(err), c.code, c.want, c.line)
		}
	}
	if _, err := pipeline.Parse("t.mill.yaml", []byte("mill: 1\nname: t\npolicy: {fail_fast: false}\nnodes:\n  a: {uses: sh}\n")); err == nil {
		t.Error("policy accepted; it is not in this version")
	}
}

func lineOf(err error) int {
	if e, ok := errs.As(err); ok {
		return e.Where.Line
	}
	return 0
}

// A cycle through `when` or `needs` is still a cycle.
func TestCompile_WhenAndNeedsCycles(t *testing.T) {
	e := compileErr(t, "mill: 1\nname: t\nnodes:\n  a: {uses: sh, when: \"${{ nodes.b.state == 'done' }}\"}\n  b: {uses: sh, in: a}\n")
	if e.Code != "M3020" {
		t.Errorf("when cycle: %v", e)
	}
	e = compileErr(t, "mill: 1\nname: t\nnodes:\n  a: {uses: sh, needs: b}\n  b: {uses: sh, needs: [a]}\n")
	if e.Code != "M3020" {
		t.Errorf("needs cycle: %v", e)
	}
}

const retryHead = "mill: 1\nname: t\nnodes:\n  a:\n    uses: sh\n"

// valueCases runs src through Parse and Compile and checks code, a message
// fragment and the line, and the headline rules.
func valueCases(t *testing.T, cases []struct {
	name, src, code, want string
	line                  int
}) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec, err := pipeline.Parse("t.mill.yaml", []byte(c.src))
			if err == nil {
				_, err = compile(spec)
			}
			e, ok := errs.As(err)
			if !ok {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
			if e.Code != c.code || !strings.Contains(e.Message, c.want) || e.Where.Line != c.line {
				t.Errorf("got %s %q at line %d, want %s %q at line %d", e.Code, e.Message, e.Where.Line, c.code, c.want, c.line)
			}
			if e.Where.Col == 0 || e.Where.Source == "" {
				t.Errorf("want a column and source line, got col %d src %q", e.Where.Col, e.Where.Source)
			}
			if len(e.Message) >= 100 || strings.HasSuffix(e.Message, ".") ||
				e.Message[0] >= 'A' && e.Message[0] <= 'Z' {
				t.Errorf("headline breaks the rules: %q", e.Message)
			}
		})
	}
}

func TestParse_Retry(t *testing.T) {
	def := retry.DefaultPolicy()
	t.Run("absent", func(t *testing.T) {
		g := mustCompile(t, retryHead)
		if got := node(g, "a").Retry; !reflect.DeepEqual(got, def) || !got.Default {
			t.Errorf("Retry = %+v, want the default policy", got)
		}
	})
	t.Run("full", func(t *testing.T) {
		g := mustCompile(t, retryHead+"    retry:\n      max: 5\n      backoff: fixed(10ms)\n      on: [exit:7, class:transient, code:M4201]\n")
		want := retry.Policy{
			Max:     5,
			Backoff: retry.Backoff{Kind: retry.KindFixed, Initial: 10 * time.Millisecond},
			On: []retry.Matcher{
				{Kind: retry.MatchExit, Value: "7"}, {Kind: retry.MatchClass, Value: "transient"}, {Kind: retry.MatchCode, Value: "M4201"},
			},
		}
		if got := node(g, "a").Retry; !reflect.DeepEqual(got, want) {
			t.Errorf("Retry = %+v, want %+v", got, want)
		}
	})
	t.Run("exp backoff", func(t *testing.T) {
		g := mustCompile(t, retryHead+"    retry: {backoff: \"exp(2s, x2, max 5m)\"}\n")
		if got := node(g, "a").Retry; got.Backoff != def.Backoff || got.Max != 2 || got.Default {
			t.Errorf("Retry = %+v", got)
		}
	})
	t.Run("explicit empty", func(t *testing.T) {
		g := mustCompile(t, retryHead+"    retry: {}\n")
		want := def
		want.Default = false
		if got := node(g, "a").Retry; !reflect.DeepEqual(got, want) {
			t.Errorf("Retry = %+v, want %+v", got, want)
		}
	})
	t.Run("max zero", func(t *testing.T) {
		g := mustCompile(t, retryHead+"    retry: {max: 0}\n")
		if got := node(g, "a").Retry; got.Max != 0 || got.Default {
			t.Errorf("Retry = %+v, want Max 0 and not default", got)
		}
	})
	t.Run("on string", func(t *testing.T) {
		g := mustCompile(t, retryHead+"    retry: {on: exit:7}\n")
		if got := node(g, "a").Retry.On; !reflect.DeepEqual(got, []retry.Matcher{{Kind: retry.MatchExit, Value: "7"}}) {
			t.Errorf("On = %+v", got)
		}
	})
	t.Run("on empty", func(t *testing.T) {
		for _, on := range []string{"[]", `""`, "null"} {
			g := mustCompile(t, retryHead+"    retry: {on: "+on+"}\n")
			if got := node(g, "a").Retry.On; !reflect.DeepEqual(got, def.On) {
				t.Errorf("on: %s gave %+v, want the default matchers", on, got)
			}
		}
	})
	valueCases(t, []struct {
		name, src, code, want string
		line                  int
	}{
		{"not a mapping", retryHead + "    retry: 3\n", "M3201", "`retry` must be a mapping", 6},
		{"unknown key", retryHead + "    retry:\n      max: 1\n      jitter: no\n", "M3001", `unknown key "jitter"`, 8},
		{"max negative", retryHead + "    retry: {max: -1}\n", "M3201", "`retry.max` must be a whole number from 0 to 20", 6},
		{"max too big", retryHead + "    retry: {max: 21}\n", "M3201", "from 0 to 20", 6},
		{"max text", retryHead + "    retry: {max: two}\n", "M3201", "whole number", 6},
		{"max fraction", retryHead + "    retry: {max: 1.5}\n", "M3201", "whole number", 6},
		{"backoff kind", retryHead + "    retry:\n      max: 1\n      backoff: wobble(2s)\n", "M3201", "`retry.backoff` is not valid", 8},
		{"backoff not text", retryHead + "    retry:\n      backoff: [1]\n", "M3201", "`retry.backoff` must be text", 7},
		{"matcher bad", retryHead + "    retry:\n      on:\n        - exit:7\n        - nope:1\n", "M3201", "`retry.on` entry is not valid", 9},
		{"matcher string bad", retryHead + "    retry: {on: class:weird}\n", "M3201", "`retry.on` entry is not valid", 6},
		{"on mapping", retryHead + "    retry:\n      on: {a: 1}\n", "M3201", "`retry.on` must be", 7},
		{"on entry not text", retryHead + "    retry:\n      on: [[1]]\n", "M3201", "`retry.on` entries must be text", 7},
	})
	e := asErr(t, func() error {
		_, err := pipeline.Parse("t.mill.yaml", []byte(retryHead+"    retry: {wait: 1}\n"))
		return err
	}())
	if e.Code != "M3001" || len(e.Help) == 0 || !strings.Contains(e.Help[0], "max, backoff, on") {
		t.Errorf("unknown retry key: %+v", e)
	}
}

// Item data in a check's `sh` is shell injection: refused, pointing at `exec`.
func TestCompile_CheckShItem(t *testing.T) {
	const head = "mill: 1\nname: t\ninputs:\n  x: {}\nnodes:\n  a: {uses: sh}\n  c:\n    uses: check\n    in: a\n    with:\n"
	spec, err := pipeline.Parse("t.mill.yaml", []byte(head+"      sh: grep ${{ item.title }} f.txt\n"))
	if err == nil {
		_, err = compile(spec)
	}
	e, ok := errs.As(err)
	if !ok || e.Code != "M3101" || e.Where.Line != 11 || len(e.Help) == 0 || !strings.Contains(e.Help[0], "exec") {
		t.Fatalf("err = %v, want M3101 at line 11 naming exec", err)
	}
	for _, sh := range []string{"grep ${{ inputs.x }} f.txt", "make check"} {
		mustCompile(t, head+"      sh: "+sh+"\n")
	}
}

func TestParse_Timeout(t *testing.T) {
	cases := []struct {
		name, src string
		want      time.Duration
	}{
		{"default sh", "    uses: sh\n", pipeline.DefaultTimeout},
		{"default agent", "    uses: agent\n", pipeline.DefaultAgentTimeout},
		{"explicit", "    uses: sh\n    timeout: 90s\n", 90 * time.Second},
		{"explicit agent", "    uses: agent\n    timeout: 10m\n", 10 * time.Minute},
		{"max", "    uses: sh\n    timeout: 24h\n", 24 * time.Hour},
		{"compound", "    uses: sh\n    timeout: 1h30m\n", 90 * time.Minute},
	}
	for _, c := range cases {
		g := mustCompile(t, "mill: 1\nname: t\nnodes:\n  a:\n"+c.src)
		if got := node(g, "a").Timeout; got != c.want {
			t.Errorf("%s: Timeout = %v, want %v", c.name, got, c.want)
		}
	}
	if pipeline.DefaultTimeout != 30*time.Minute || pipeline.DefaultAgentTimeout != 2*time.Hour {
		t.Error("default timeouts changed")
	}
	bad := func(name, v string) struct {
		name, src, code, want string
		line                  int
	} {
		return struct {
			name, src, code, want string
			line                  int
		}{name, retryHead + "    timeout: " + v + "\n", "M3201", "`timeout` must be a duration above 0 and up to 24h", 6}
	}
	valueCases(t, []struct {
		name, src, code, want string
		line                  int
	}{
		bad("word", "soon"), bad("zero", "0s"), bad("bare zero", "0"), bad("negative", "-1s"),
		bad("too long", "25h"), bad("no unit", "30"), bad("list", "[1h]"), bad("null", "null"),
	})
}

func TestParse_Budget(t *testing.T) {
	const tail = "nodes:\n  a: {uses: sh}\n"
	good := []struct {
		name, v string
		want    int64
	}{
		{"int", "max_tokens: 500000", 500000},
		{"underscores", "max_tokens: 2_000_000", 2_000_000},
		{"k", `max_tokens: "500k"`, 500_000},
		{"m", "max_tokens: 2m", 2_000_000},
		{"string digits", `max_tokens: "1500"`, 1500},
	}
	for _, c := range good {
		g := mustCompile(t, "mill: 1\nname: t\nbudget:\n  "+c.v+"\n"+tail)
		if got := g.Budget; got != (budget.Limits{MaxTokens: c.want}) {
			t.Errorf("%s: Budget = %+v, want %d tokens", c.name, got, c.want)
		}
	}
	if g := mustCompile(t, "mill: 1\nname: t\n"+tail); g.Budget != (budget.Limits{}) {
		t.Errorf("absent: Budget = %+v", g.Budget)
	}
	if g := mustCompile(t, "mill: 1\nname: t\nbudget: {}\n"+tail); g.Budget != (budget.Limits{}) {
		t.Errorf("empty: Budget = %+v", g.Budget)
	}
	const head = "mill: 1\nname: t\nbudget:\n"
	valueCases(t, []struct {
		name, src, code, want string
		line                  int
	}{
		{"zero", head + "  max_tokens: 0\n" + tail, "M3201", "`budget.max_tokens` must be a whole number above 0", 4},
		{"negative", head + "  max_tokens: -5\n" + tail, "M3201", "above 0", 4},
		{"fraction", head + "  max_tokens: 1.5\n" + tail, "M3201", "`budget.max_tokens`", 4},
		{"bad count", head + "  max_tokens: lots\n" + tail, "M3201", "`budget.max_tokens` is not valid", 4},
		{"bad suffix", head + "  max_tokens: \"5g\"\n" + tail, "M3201", "is not valid", 4},
		{"list", head + "  max_tokens: [1]\n" + tail, "M3201", "`budget.max_tokens` must be", 4},
		{"not a mapping", "mill: 1\nname: t\nbudget: 5\n" + tail, "M3201", "`budget` must be a mapping", 3},
		{"null", "mill: 1\nname: t\nbudget:\n" + tail, "M3201", "`budget` must be a mapping", 3},
		{"huge", head + "  max_tokens: 99999999999999999999\n" + tail, "M3201", "`budget.max_tokens`", 4},
	})
	for _, k := range []string{"max_wall", "max_nodes", "max_cost_usd", "max_agents"} {
		_, err := pipeline.Parse("t.mill.yaml", []byte(head+"  "+k+": 5\n"+tail))
		e, ok := errs.As(err)
		if !ok || e.Code != "M3001" || e.Message != "unknown key "+`"`+k+`"` || e.Where.Line != 4 ||
			len(e.Help) == 0 || !strings.Contains(e.Help[0], "max_tokens") {
			t.Errorf("%s: err = %v", k, err)
		}
	}
}

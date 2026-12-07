package pipeline_test

import (
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

var branchParts = fakeParts{
	"sh":     {ID: "sh", Out: []string{"out", "error"}},
	"if":     {ID: "if", Out: []string{"true", "false"}, PerItem: []string{"cond"}},
	"check":  {ID: "check", Out: []string{"true", "false"}},
	"assert": {ID: "assert", Out: []string{"out", "else"}, PerItem: []string{"that"}},
	"two":    {ID: "two", Out: []string{"out", "error", "extra"}},
}

func unconnected(t *testing.T, src string) []*errs.Error {
	t.Helper()
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	g, err := pipeline.Compile(parse(t, "mill: 1\nname: t\nnodes:\n"+src), env, branchParts)
	if err != nil {
		t.Fatalf("compile: %v", errs.Human(err))
	}
	return pipeline.Unconnected(g)
}

func TestUnconnected_Table(t *testing.T) {
	for _, c := range []struct {
		name, nodes string
		want        string // "node.port ..." in order
	}{
		{"if reads only true", "  t: {uses: if}\n  a: {uses: sh, in: t.true}\n", "t.false"},
		{"if reads both", "  t: {uses: if}\n  a: {uses: sh, in: t.true}\n  b: {uses: sh, in: t.false}\n", ""},
		{"nodes.x.items in with", "  t: {uses: if}\n  a: {uses: sh, with: {run: 'echo ${{ nodes.t.items }}'}}\n", ""},
		{"nodes.x.items in when", "  t: {uses: if}\n  a: {uses: sh, when: '${{ nodes.t.items }}'}\n", ""},
		{"nodes.x.items in outputs", "  t: {uses: if}\noutputs:\n  o: '${{ nodes.t.items }}'\n", ""},
		{"nodes.x.items in a nested with list", "  t: {uses: if}\n  a: {uses: sh, with: {env: [{k: '${{ nodes.t.items }}'}]}}\n", ""},
		{"needs only", "  t: {uses: if}\n  a: {uses: sh, needs: [t]}\n", "t.false t.true"},
		{"sh error port unread", "  a: {uses: sh}\n", ""},
		{"error port never warns, others do", "  a: {uses: two}\n", "a.extra a.out"},
		{"one port part", "  a: {uses: sh}\n  b: {uses: sh, in: a}\n", ""},
		{"assert else route unread", "  a: {uses: assert, with: {that: 'true', else: route}}\n  b: {uses: sh, in: a}\n", "a.else"},
		{"assert else route read", "  a: {uses: assert, with: {that: 'true', else: route}}\n  b: {uses: sh, in: a.else}\n  c: {uses: sh, in: a}\n", ""},
		{"assert else fail", "  a: {uses: assert, with: {that: 'true', else: fail}}\n  b: {uses: sh, in: a}\n", ""},
		{"assert no else", "  a: {uses: assert, with: {that: 'true'}}\n  b: {uses: sh, in: a}\n", ""},
		{"assert out unread, else routed and read", "  a: {uses: assert, with: {that: 'true', else: route}}\n  b: {uses: sh, in: a.else}\n", "a.out"},
		{"check false unread", "  t: {uses: check}\n  a: {uses: sh, in: t.true}\n", "t.false"},
		{"two nodes sorted by position", "  z: {uses: if}\n  a: {uses: check}\n", "z.false z.true a.false a.true"},
	} {
		var got []string
		for _, e := range unconnected(t, c.nodes) {
			if e.Code != "M3030" {
				t.Errorf("%s: code %s", c.name, e.Code)
			}
			got = append(got, e.Where.Node+"."+strings.Fields(strings.ReplaceAll(e.Message, `"`, ""))[1])
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUnconnected_Where(t *testing.T) {
	ws := unconnected(t, "  plan: {uses: if}\n  a: {uses: sh, in: plan.true}\n")
	if len(ws) != 1 {
		t.Fatalf("got %d warnings", len(ws))
	}
	e := ws[0]
	if e.Message != `port "false" of node "plan" is not read by any node` || e.Class != errs.ClassUser {
		t.Errorf("message %q class %s", e.Message, e.Class)
	}
	w := e.Where
	if w.File != "t.mill.yaml" || w.Line != 4 || w.Col != 3 || w.Span != 4 || w.Source != "  plan: {uses: if}" {
		t.Errorf("where %+v", w)
	}
	if got := errs.Warning(e); !strings.HasPrefix(got, "warning[M3030]: ") || !strings.Contains(got, "\n   │   ^^^^\n") {
		t.Errorf("rendering:\n%s", got)
	}
}

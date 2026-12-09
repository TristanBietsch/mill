package pipeline_test

import (
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

// branchParts adds to mmParts a part with an error port and one with a
// third port.
var branchParts = func() fakeParts {
	p := fakeParts{
		"esh": {ID: "esh", Out: []string{"out", "error"}},
		"two": {ID: "two", Out: []string{"out", "error", "extra"}},
	}
	for k, v := range mmParts {
		p[k] = v
	}
	return p
}()

func unconnected(t *testing.T, body, lua string) []*errs.Error {
	t.Helper()
	g, err := compilePair(t, "p.mmd", []byte(mmHead+body), []byte(lua), branchParts)
	if err != nil {
		t.Fatalf("compile: %v", errs.Human(err))
	}
	return pipeline.Unconnected(g)
}

func TestUnconnected_Table(t *testing.T) {
	const assertRoute = `a = { uses = "assert", with = { that = "true", ["else"] = "route" } }`
	for _, c := range []struct {
		name, body, nodes string
		outputs           string
		want              string // "node.port ..." in order
	}{
		{"if reads only true", "    t{t} -->|true| a[a]\n", `t = { uses = "if" }, a = { uses = "sh" }`, "", "t.false"},
		{"if reads both", "    t{t} -->|true| a[a]\n    t -->|false| b[b]\n",
			`t = { uses = "if" }, a = { uses = "sh" }, b = { uses = "sh" }`, "", ""},
		{"nodes.x.items in with", "    s[s] --> a[a]\n    t{t} -.-> a\n",
			`s = { uses = "sh" }, t = { uses = "if" }, a = { uses = "sh", with = { run = "echo ${{ nodes.t.items }}" } }`, "", ""},
		{"nodes.x.items in when", "    s[s] --> a[a]\n    t{t} -.-> a\n",
			`s = { uses = "sh" }, t = { uses = "if" }, a = { uses = "sh", when = "${{ size(nodes.t.items) > 0 }}" }`, "", ""},
		{"nodes.x.items in outputs", "    t{t}\n", `t = { uses = "if" }`, `o = "${{ nodes.t.items }}"`, ""},
		{"nodes.x.items in a nested with list", "    s[s] --> a[a]\n    t{t} -.-> a\n",
			`s = { uses = "sh" }, t = { uses = "if" }, a = { uses = "sh", with = { env = { { k = "${{ nodes.t.items }}" } } } }`, "", ""},
		{"nodes.x.items in a per-item field", "    s[s] --> a[a]\n    t{t} -.-> a\n",
			`s = { uses = "sh" }, t = { uses = "if" }, a = { uses = "map", with = { expr = "${{ nodes.t.items }}" } }`, "", ""},
		{"dotted edge only", "    s[s] --> a[a]\n    t{t} -.-> a\n", `s = { uses = "sh" }, t = { uses = "if" }, a = { uses = "sh" }`, "", "t.false t.true"},
		{"error port unread", "    a{a}\n", `a = { uses = "esh" }`, "", ""},
		{"error port never warns, others do", "    a{a}\n", `a = { uses = "two" }`, "", "a.extra a.out"},
		{"one port part", "    a[a] --> b[b]\n", `a = { uses = "sh" }, b = { uses = "sh" }`, "", ""},
		{"assert else route unread", "    a{a} -->|out| b[b]\n", assertRoute + `, b = { uses = "sh" }`, "", "a.else"},
		{"assert else route read", "    a{a} -->|else| b[b]\n    a -->|out| c[c]\n",
			assertRoute + `, b = { uses = "sh" }, c = { uses = "sh" }`, "", ""},
		{"assert else fail", "    a{a} -->|out| b[b]\n",
			`a = { uses = "assert", with = { that = "true", ["else"] = "fail" } }, b = { uses = "sh" }`, "", ""},
		{"assert no else", "    a{a} -->|out| b[b]\n", `a = { uses = "assert", with = { that = "true" } }, b = { uses = "sh" }`, "", ""},
		{"assert out unread, else routed and read", "    a{a} -->|else| b[b]\n", assertRoute + `, b = { uses = "sh" }`, "", "a.out"},
		{"check false unread", "    t{t} -->|true| a[a]\n", `t = { uses = "check" }, a = { uses = "sh" }`, "", "t.false"},
		// z runs first (a waits for it), but the warnings follow the diagram.
		{"sorted by position", "    s[s] --> a{a}\n    z{z} -.-> a\n",
			`s = { uses = "sh" }, a = { uses = "check" }, z = { uses = "if" }`, "", "a.false a.true z.false z.true"},
	} {
		var got []string
		lua := "return { pipeline = { outputs = { " + c.outputs + " } }, nodes = { " + c.nodes + " } }"
		for _, e := range unconnected(t, c.body, lua) {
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
	ws := unconnected(t, "    plan{plan} -->|true| a[a]\n", `return { nodes = { plan = { uses = "if" }, a = { uses = "sh" } } }`)
	if len(ws) != 1 {
		t.Fatalf("got %d warnings", len(ws))
	}
	e := ws[0]
	if e.Message != `port "false" of node "plan" is not read by any node` || e.Class != errs.ClassUser {
		t.Errorf("message %q class %s", e.Message, e.Class)
	}
	w := e.Where
	if w.File != "p.mmd" || w.Line != 3 || w.Col != 5 || w.Span != 4 || w.Source != "    plan{plan} -->|true| a[a]" {
		t.Errorf("where %+v", w)
	}
	if got := errs.Warning(e); !strings.HasPrefix(got, "warning[M3030]: ") || !strings.Contains(got, "\n   │     ^^^^\n") {
		t.Errorf("rendering:\n%s", got)
	}
}

// A Graph built by hand has no source lines: the warning has none either.
func TestUnconnected_NoSource(t *testing.T) {
	g := &pipeline.Graph{File: "x", Nodes: []*pipeline.Node{{ID: "t", Uses: "if", Ports: []string{"true", "false"}, Pos: pipeline.Pos{Line: 9, Col: 1}}}}
	ws := pipeline.Unconnected(g)
	if len(ws) != 2 || ws[0].Where.Source != "" {
		t.Errorf("got %+v", ws)
	}
}

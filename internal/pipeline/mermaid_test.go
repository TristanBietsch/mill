package pipeline_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/txtar"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/luaapi"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

var update = flag.Bool("update", false, "rewrite the want section of testdata/mermaid/*.txtar")

// mmParts are the parts the diagram tests know: parts plus a branch part
// with an `else` port, a part that never emits and one that waits for a
// person.
var mmParts = func() fakeParts {
	p := fakeParts{
		"assert": {ID: "assert", Out: []string{"out", "else"}, PerItem: []string{"that"}},
		"fail":   {ID: "fail", Flags: partproto.Flags{Silent: true}},
		"prompt": {ID: "prompt", Flags: partproto.Flags{Interactive: true}},
	}
	for k, v := range parts {
		p[k] = v
	}
	return p
}()

// compileMM parses p.mmd and loads p.lua from a, then compiles the pair.
func compileMM(t *testing.T, a *txtar.Archive) (*pipeline.Graph, error) {
	t.Helper()
	files := map[string][]byte{}
	for _, f := range a.Files {
		files[f.Name] = f.Data
	}
	return compilePair(t, "p.mmd", files["p.mmd"], files["p.lua"], mmParts)
}

// compilePair parses the diagram at path, loads the spec file next to it
// (the same name with .lua), then compiles the pair with ps.
func compilePair(t *testing.T, path string, mmd, lua []byte, ps pipeline.PartSet) (*pipeline.Graph, error) {
	t.Helper()
	d, err := mermaid.Parse(path, mmd)
	if err != nil {
		t.Fatalf("parse: %v", errs.Human(err))
	}
	luaPath := strings.TrimSuffix(path, ".mmd") + ".lua"
	sf, err := luaapi.Load(context.Background(), luaPath, lua)
	if err != nil {
		t.Fatalf("load: %v", errs.Human(err))
	}
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	return pipeline.CompileMermaid(pipeline.Mermaid{
		DiagramPath: path, DiagramSrc: mmd, Diagram: d,
		Spec: sf, SpecSrc: lua,
	}, env, ps)
}

// mustMM compiles a diagram (its body, after the header lines) and a spec
// file with mmParts, failing the test on an error.
func mustMM(t *testing.T, body, lua string) *pipeline.Graph {
	t.Helper()
	g, err := compilePair(t, "p.mmd", []byte(mmHead+body), []byte(lua), mmParts)
	if err != nil {
		t.Fatalf("compile: %v", errs.Human(err))
	}
	return g
}

const mmHead = "%% mill: 1\nflowchart TD\n"

// dumpGraph prints what a run depends on: per node in run order, its part,
// inputs, order edges, source flag and model.
func dumpGraph(g *pipeline.Graph) string {
	var b strings.Builder
	fmt.Fprintf(&b, "graph %s (%s)\n", g.Name, g.File)
	for _, n := range g.Nodes {
		fmt.Fprintf(&b, "%s %d:%d uses=%s in=[%s] after=[%s] source=%v", n.ID, n.Pos.Line, n.Pos.Col, n.Uses,
			ins(n), strings.Join(n.After, " "), n.Source)
		if w, ok := n.With.(map[string]any); ok && w["model"] != nil {
			v, _ := w["model"].(*expr.Template).Eval(expr.Vars{})
			fmt.Fprintf(&b, " model=%v", v)
		}
		b.WriteString("\n")
	}
	for _, o := range g.Outputs {
		fmt.Fprintf(&b, "output %s\n", o.Name)
	}
	return b.String()
}

// TestCompileMermaid_Golden: each testdata/mermaid/*.txtar holds a diagram
// (p.mmd), its spec file (p.lua) and the want section: the graph it
// compiles to, or the rendered error. Every check of spec §7.8 that
// CompileMermaid makes has a case that passes only with the check in place.
func TestCompileMermaid_Golden(t *testing.T) {
	files, _ := filepath.Glob("testdata/mermaid/*.txtar")
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, path := range files {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".txtar"), func(t *testing.T) {
			a, err := txtar.ParseFile(path)
			if err != nil {
				t.Fatal(err)
			}
			g, err := compileMM(t, a)
			var got string
			switch {
			case err != nil:
				var e *errs.Error
				if !errors.As(err, &e) {
					t.Fatalf("want a coded error, got %v", err)
				}
				got = errs.Human(err) + "\n"
				if (g != nil) != (e.Code == "M3065") {
					t.Errorf("%s: graph returned = %v; only M3065 comes with its graph", e.Code, g != nil)
				}
			default:
				got = dumpGraph(g)
			}
			i := len(a.Files) - 1
			if a.Files[i].Name != "want" {
				t.Fatalf("%s: the last section must be want", path)
			}
			if *update {
				a.Files[i].Data = []byte(got)
				if err := os.WriteFile(path, txtar.Format(a), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if want := string(a.Files[i].Data); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestCheckDiagram: a diagram read without its spec file gets the checks
// that need no parts.
func TestCheckDiagram(t *testing.T) {
	for _, c := range []struct{ name, body, code string }{
		{"ok", "    s([start]) --> a[a]\n    a --> t{t}\n    t -->|yes| b[b]\n", ""},
		{"unlabeled diamond edge", "    t{t} --> b[b]\n", "M3062"},
		{"dotted edge from a diamond", "    t{t} -.-> b[b]\n", ""},
		{"stadium in and out", "    a[a] --> s([s]) --> b[b]\n", "M3064"},
		{"cycle", "    a[a] --> b[b] --> a\n", "M3020"},
		{"orphan", "    a[a] --> b[b]\n    c[c]\n", "M3022"},
		{"subgraph", "    subgraph g [G]\n      a[a] --> b[b]\n    end\n", "M3065"},
	} {
		src := []byte(mmHead + c.body)
		f, err := mermaid.Parse("p.mmd", src)
		if err != nil {
			t.Fatalf("%s: parse: %v", c.name, errs.Human(err))
		}
		err = pipeline.CheckDiagram("p.mmd", src, f)
		e, _ := errs.As(err)
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%s: %v", c.name, errs.Human(err))
		case c.code != "" && (e == nil || e.Code != c.code || e.Where.File != "p.mmd"):
			t.Errorf("%s: got %v, want %s in p.mmd", c.name, err, c.code)
		}
		if pipeline.IsSubgraph(err) != (c.code == "M3065") {
			t.Errorf("%s: IsSubgraph = %v", c.name, pipeline.IsSubgraph(err))
		}
	}
}

// A diagram compiled with no spec file at all: every node lacks a spec.
func TestCompileMermaid_NilSpec(t *testing.T) {
	src := []byte(mmHead + "    a[a]\n")
	f, err := mermaid.Parse("p.mmd", src)
	if err != nil {
		t.Fatal(err)
	}
	env, err := expr.NewEnv()
	if err != nil {
		t.Fatal(err)
	}
	_, err = pipeline.CompileMermaid(pipeline.Mermaid{DiagramPath: "p.mmd", DiagramSrc: src, Diagram: f}, env, mmParts)
	if e, ok := errs.As(err); !ok || e.Code != "M3060" {
		t.Errorf("got %v, want M3060", err)
	}
}

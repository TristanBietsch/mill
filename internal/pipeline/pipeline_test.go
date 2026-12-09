package pipeline_test

import (
	"crypto/sha256"
	"encoding/hex"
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

func node(g *pipeline.Graph, id string) *pipeline.Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// TestCompile_Passthrough: inputs, outputs, io and the name (from the
// diagram's file name) reach the Graph as the spec file gives them.
func TestCompile_Passthrough(t *testing.T) {
	g, err := compilePair(t, "/x/hello.mmd", []byte(mmHead+"    greet[greet] --> show[show]\n"), []byte(`return {
  pipeline = {
    description = "Say hello.",
    inputs = {
      who = { type = "string", default = "mill", description = "Whom to greet" },
      times = { type = "number", default = 2 },
    },
    outputs = { greeting = "${{ nodes.greet.item }}" },
  },
  nodes = {
    greet = { uses = "sh", io = "plain", with = { run = "echo ${{ json('hello, ' + inputs.who) }}" } },
    show = { uses = "stdout", with = { text = "${{ nodes.greet.item }}" } },
  },
}`), mmParts)
	if err != nil {
		t.Fatal(errs.Human(err))
	}
	if g.Name != "hello" || g.File != "/x/hello.mmd" || len(g.Outputs) != 1 || g.Outputs[0].Name != "greeting" {
		t.Errorf("graph %+v", g)
	}
	if len(g.Inputs) != 2 || g.Inputs[0].Name != "who" || g.Inputs[0].Default != "mill" || !g.Inputs[0].HasDefault ||
		g.Inputs[1].Default != int64(2) {
		t.Errorf("inputs %+v", g.Inputs)
	}
	if node(g, "greet").IO != "plain" || node(g, "show").IO != "" {
		t.Errorf("io %q %q", node(g, "greet").IO, node(g, "show").IO)
	}
}

func TestWithTree(t *testing.T) {
	g := mustMM(t, "    a[a]\n", `return {
  pipeline = { inputs = { k = { type = "string" } } },
  nodes = {
    a = { uses = "sh", with = { n = 3, f = 2.5, ok = true, list = { 1, "x ${{ inputs.k }}" }, deep = { s = "lit" } } },
  },
}`)
	w, ok := node(g, "a").With.(map[string]any)
	if !ok {
		t.Fatalf("With is %T", node(g, "a").With)
	}
	if w["n"] != int64(3) || w["f"] != 2.5 || w["ok"] != true {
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

func TestCompile_Ports(t *testing.T) {
	g := mustMM(t, "    a[a] --> test{test}\n    test -->|true| yes[yes]\n    a -->|out| both[both]\n    test -->|false| both\n", `return {
  nodes = {
    a = { uses = "sh" },
    test = { uses = "if", with = { cond = "${{ item.ok }}" } },
    yes = { uses = "sh" },
    both = { uses = "sh" },
  },
}`)
	if ins(node(g, "yes")) != "test.true" || ins(node(g, "both")) != "a.out test.false" {
		t.Errorf("yes.In = %q, both.In = %q", ins(node(g, "yes")), ins(node(g, "both")))
	}
	if got := node(g, "test").Ports; !reflect.DeepEqual(got, []string{"true", "false"}) {
		t.Errorf("test.Ports = %v", got)
	}
	if got := node(g, "a").Ports; !reflect.DeepEqual(got, []string{"out"}) {
		t.Errorf("a.Ports = %v, want the default", got)
	}
}

func TestCompile_PerItemFieldsAreSplitOff(t *testing.T) {
	g := mustMM(t, "    a[a] --> m[m]\n    b[b] -.-> m\n", `return {
  nodes = {
    a = { uses = "sh" },
    b = { uses = "sh" },
    m = { uses = "map", with = { expr = { n = "${{ item.n * 2 }}", from = "${{ nodes.b.item }}" }, note = "${{ size(items) }}" } },
  },
}`)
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
	if !reflect.DeepEqual(m.After, []string{"a", "b"}) || ins(m) != "a" {
		t.Errorf("After = %v In = %q, want a and b, fed by a", m.After, ins(m))
	}
	// A string per-item field keeps its text as written.
	g = mustMM(t, "    a[a] --> m[m]\n", `return { nodes = { a = { uses = "sh" }, m = { uses = "map", with = { expr = "${{ item }}" } } } }`)
	if src := node(g, "m").PerItemSrc["expr"]; src != "${{ item }}" {
		t.Errorf("PerItemSrc = %q", src)
	}
}

func TestCompile_NodeKeys(t *testing.T) {
	g := mustMM(t, "    a[a] --> b[b]\n    c[c] -.-> b\n    a --> d[d]\n    a --> e[e]\n", `return {
  nodes = {
    a = { uses = "sh" },
    b = { uses = "sh", mode = "each", concurrency = 2, when = "${{ size(items) > 0 }}", on_error = "continue" },
    c = { uses = "sh" },
    d = { uses = "sh", mode = "each" },
    e = { uses = "map", with = { expr = 1 }, when = "${{ nodes.a.state == 'done' }}" },
  },
}`)
	b := node(g, "b")
	if b.Mode != pipeline.ModeEach || b.Concurrency != 2 || b.When == nil || b.OnError != pipeline.OnErrorContinue {
		t.Errorf("b = %+v", b)
	}
	// A dotted edge orders the node and does not feed it.
	if !reflect.DeepEqual(b.After, []string{"a", "c"}) || ins(b) != "a" {
		t.Errorf("b.After = %v, In = %q", b.After, ins(b))
	}
	if a := node(g, "a"); a.Mode != pipeline.ModeBatch || a.Concurrency != 0 || a.When != nil || a.OnError != pipeline.OnErrorFail || a.Light {
		t.Errorf("defaults: %+v", a)
	}
	if d := node(g, "d"); d.Concurrency != pipeline.DefaultConcurrency {
		t.Errorf("each without concurrency = %d", d.Concurrency)
	}
	if e := node(g, "e"); e.When == nil || ins(e) != "a" || e.Source {
		t.Errorf("e = %+v", e)
	}
}

// TestCompile_Retry: the policy a node runs with, from the spec file's
// `retry` (luaapi checks the values).
func TestCompile_Retry(t *testing.T) {
	def := retry.DefaultPolicy()
	explicit := def
	explicit.Default = false
	for _, c := range []struct {
		name, retry string
		want        retry.Policy
	}{
		{"absent", "", def},
		{"full", `retry = { max = 5, backoff = "fixed(10ms)", on = { "exit:7", "class:transient", "code:M4201" } }`, retry.Policy{
			Max:     5,
			Backoff: retry.Backoff{Kind: retry.KindFixed, Initial: 10 * time.Millisecond},
			On: []retry.Matcher{
				{Kind: retry.MatchExit, Value: "7"}, {Kind: retry.MatchClass, Value: "transient"}, {Kind: retry.MatchCode, Value: "M4201"},
			},
		}},
		{"exp backoff", `retry = { backoff = "exp(2s, x2, max 5m)" }`, explicit},
		{"explicit empty", `retry = {}`, explicit},
		{"max zero", `retry = { max = 0 }`, retry.Policy{Max: 0, Backoff: def.Backoff, On: def.On}},
		{"on string", `retry = { on = "exit:7" }`, retry.Policy{Max: 2, Backoff: def.Backoff, On: []retry.Matcher{{Kind: retry.MatchExit, Value: "7"}}}},
		{"on empty list", `retry = { on = {} }`, explicit},
		{"on empty string", `retry = { on = "" }`, explicit},
	} {
		g := mustMM(t, "    a[a]\n", `return { nodes = { a = { uses = "sh", `+c.retry+` } } }`)
		if got := node(g, "a").Retry; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Retry = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestCompile_Timeout(t *testing.T) {
	for _, c := range []struct {
		name, spec string
		want       time.Duration
	}{
		{"default sh", `uses = "sh"`, pipeline.DefaultTimeout},
		{"default agent", `uses = "agent"`, pipeline.DefaultAgentTimeout},
		{"explicit", `uses = "sh", timeout = "90s"`, 90 * time.Second},
		{"explicit agent", `uses = "agent", timeout = "10m"`, 10 * time.Minute},
		{"max", `uses = "sh", timeout = "24h"`, 24 * time.Hour},
		{"compound", `uses = "sh", timeout = "1h30m"`, 90 * time.Minute},
	} {
		g := mustMM(t, "    a[a]\n", `return { nodes = { a = { `+c.spec+` } } }`)
		if got := node(g, "a").Timeout; got != c.want {
			t.Errorf("%s: Timeout = %v, want %v", c.name, got, c.want)
		}
	}
	if pipeline.DefaultTimeout != 30*time.Minute || pipeline.DefaultAgentTimeout != 2*time.Hour {
		t.Error("default timeouts changed")
	}
}

func TestCompile_Budget(t *testing.T) {
	for _, c := range []struct {
		name, budget string
		want         int64
	}{
		{"absent", "", 0},
		{"empty", "budget = {},", 0},
		{"int", "budget = { max_tokens = 500000 },", 500000},
		{"k", `budget = { max_tokens = "500k" },`, 500_000},
	} {
		g := mustMM(t, "    a[a]\n", `return { pipeline = { `+c.budget+` }, nodes = { a = { uses = "sh" } } }`)
		if g.Budget != (budget.Limits{MaxTokens: c.want}) {
			t.Errorf("%s: Budget = %+v, want %d tokens", c.name, g.Budget, c.want)
		}
	}
}

// Item data in a check's `sh` is refused (testdata/mermaid/err-check-sh-item);
// inputs and plain text are fine.
func TestCompile_CheckShNoItem(t *testing.T) {
	for _, sh := range []string{"grep ${{ inputs.x }} f.txt", "make check"} {
		mustMM(t, "    a[a] --> c{c}\n    c -->|true| d[d]\n    c -->|false| d\n",
			`return { pipeline = { inputs = { x = {} } }, nodes = { a = { uses = "sh" }, c = { uses = "check", with = { sh = "`+sh+`" } }, d = { uses = "sh" } } }`)
	}
}

// The bundle hash covers the diagram's path and both files' bytes.
func TestBundleHash(t *testing.T) {
	mmd, lua := []byte(mmHead+"    a[a]\n"), []byte(`return { nodes = { a = { uses = "sh" } } }`)
	g, err := compilePair(t, "/x/y.mmd", mmd, lua, mmParts)
	if err != nil {
		t.Fatal(err)
	}
	dh, sh := sha256.Sum256(mmd), sha256.Sum256(lua)
	all := sha256.Sum256([]byte("mill-bundle-v2\n/x/y.mmd\n" + hex.EncodeToString(dh[:]) + "\n" + hex.EncodeToString(sh[:])))
	if want := "sha256:" + hex.EncodeToString(all[:]); g.BundleHash != want {
		t.Errorf("hash %s want %s", g.BundleHash, want)
	}
	g2, err := compilePair(t, "/x/y.mmd", mmd, []byte(`return { nodes = { a = { uses = "sh" } } } `), mmParts)
	if err != nil {
		t.Fatal(err)
	}
	if g2.BundleHash == g.BundleHash {
		t.Error("a change to the spec file keeps the hash")
	}
}

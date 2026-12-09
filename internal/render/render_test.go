package render

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the goldens in testdata/")

var dirs = []struct {
	name string
	dir  Dir
}{{"td", TD}, {"lr", LR}}

// draw renders g at width the way a terminal would show it: the whole
// diagram when it fits, else the top-left window of that width.
func draw(t *testing.T, g Graph, width int) (*Diagram, string) {
	t.Helper()
	d, err := Layout(g, width)
	if err != nil {
		t.Fatal(err)
	}
	w, h := d.Size()
	head := fmt.Sprintf("# width=%d canvas=%dx%d", width, w, h)
	if w > width {
		head += " (view at 0,0)"
	}
	return d, head + "\n" + strings.Join(d.View(nil, false, 0, 0, width, h), "\n") + "\n"
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/render/ -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from golden:\n--- got\n%s--- want\n%s", name, got, want)
	}
}

func TestGoldens(t *testing.T) {
	for _, gg := range goldenGraphs {
		for _, dd := range dirs {
			for _, width := range []int{80, 120} {
				name := fmt.Sprintf("%s-%s-%d.txt", gg.name, dd.name, width)
				t.Run(name, func(t *testing.T) {
					g := gg.g
					g.Dir = dd.dir
					d, out := draw(t, g, width)
					golden(t, name, out)
					for i, ln := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
						if n := runeLen(ln); n > width {
							t.Errorf("line %d is %d cells, over %d: %q", i, n, width, ln)
						}
					}
					checkGeometry(t, g, d)
				})
			}
		}
	}
}

// checkGeometry: no two nodes overlap, every box holds its members and no
// other node, boxes do not overlap, everything is on the canvas.
func checkGeometry(t *testing.T, g Graph, d *Diagram) {
	t.Helper()
	sub := map[string]string{}
	for _, n := range g.Nodes {
		sub[n.ID] = n.Subgraph
	}
	in := func(a, b rect) bool { // a inside b's interior
		return a.x > b.x && a.y > b.y && a.x+a.w < b.x+b.w && a.y+a.h < b.y+b.h
	}
	on := func(r rect) bool { return r.x >= 0 && r.y >= 0 && r.x+r.w <= d.w && r.y+r.h <= d.h }
	for i, a := range d.nodes {
		if !on(a.r) {
			t.Errorf("node %s off the canvas: %+v", a.id, a.r)
		}
		for _, b := range d.nodes[i+1:] {
			if a.r.overlaps(b.r) {
				t.Errorf("nodes %s and %s overlap: %+v %+v", a.id, b.id, a.r, b.r)
			}
		}
	}
	if len(d.boxes) != len(subsUsed(g)) {
		t.Fatalf("%d boxes, want %d", len(d.boxes), len(subsUsed(g)))
	}
	for k, s := range subsUsed(g) {
		box := d.boxes[k]
		if !on(box) {
			t.Errorf("box %s off the canvas", s)
		}
		for _, n := range d.nodes {
			switch {
			case sub[n.id] == s && !in(n.r, box):
				t.Errorf("member %s outside box %s", n.id, s)
			case sub[n.id] != s && n.r.overlaps(box):
				t.Errorf("node %s overlaps box %s", n.id, s)
			}
		}
		for _, other := range d.boxes[k+1:] {
			if box.overlaps(other) {
				t.Errorf("box %s overlaps another box", s)
			}
		}
	}
}

func subsUsed(g Graph) []string {
	var out []string
	for _, s := range g.Subgraphs {
		for _, n := range g.Nodes {
			if n.Subgraph == s.ID {
				out = append(out, s.ID)
				break
			}
		}
	}
	return out
}

func TestDeterministic(t *testing.T) {
	for _, gg := range goldenGraphs {
		for _, dd := range dirs {
			g := gg.g
			g.Dir = dd.dir
			_, first := draw(t, g, 80)
			for range 19 {
				if _, again := draw(t, g, 80); again != first {
					t.Fatalf("%s %s: output differs between runs", gg.name, dd.name)
				}
			}
		}
	}
}

var overlay = map[string]State{
	"start": Done, "check": Done, "ok": Done,
	"passed": Running, "failed": Skipped, "notify": Retrying, "report": Failed, "end": Pending,
}

func TestStatusOverlay(t *testing.T) {
	g := statusGraph()
	d, err := Layout(g, 80)
	if err != nil {
		t.Fatal(err)
	}
	plain := d.String()
	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"status-color.txt", map[string]string{"TERM": "xterm-256color"}},
		{"status-no-color.txt", map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			color := ColorEnabled(func(k string) string { return tc.env[k] }, true, false)
			got := strings.Join(d.Lines(overlay, color), "\n") + "\n"
			golden(t, tc.name, got)
			stripped := stripANSI(got)
			if color == strings.Contains(tc.name, "no-color") {
				t.Fatalf("color=%v for %s", color, tc.name)
			}
			if !color && stripped != got {
				t.Error("NO_COLOR output has escape sequences")
			}
			// Glyph before color: the text without color is the colored text
			// minus its escapes, and every state's glyph is in it.
			if layout := d.String(); layout != plain {
				t.Error("drawing states changed the layout")
			}
			for _, s := range []State{Done, Running, Skipped, Retrying, Failed} {
				if !strings.ContainsRune(stripped, s.Glyph()) {
					t.Errorf("glyph %c missing", s.Glyph())
				}
			}
		})
	}
	color := strings.Join(d.Lines(overlay, true), "\n")
	nocolor := strings.Join(d.Lines(overlay, false), "\n")
	if stripANSI(color) != nocolor {
		t.Error("colored output is not the plain output plus escapes")
	}
}

func statusGraph() Graph {
	return Graph{Dir: TD,
		Nodes: []Node{
			{ID: "start", Label: "start", Shape: Stadium},
			{ID: "check", Label: "run tests", Shape: Rect},
			{ID: "ok", Label: "tests pass?", Shape: Diamond},
			{ID: "passed", Label: "tests passed", Shape: Rect},
			{ID: "failed", Label: "tests failed", Shape: Rounded},
			{ID: "notify", Label: "send digest", Shape: Rect, Subgraph: "tell"},
			{ID: "report", Label: "write report", Shape: Rect, Subgraph: "tell"},
			{ID: "end", Label: "end", Shape: Stadium},
		},
		Subgraphs: []Subgraph{{ID: "tell", Title: "Tell"}},
		Edges: []Edge{
			{From: "start", To: "check"},
			{From: "check", To: "ok"},
			{From: "ok", To: "passed", Label: "true"},
			{From: "ok", To: "failed", Label: "false"},
			{From: "passed", To: "notify"},
			{From: "failed", To: "notify"},
			{From: "notify", To: "report"},
			{From: "report", To: "end"},
			{From: "check", To: "report", Dotted: true},
		},
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestColorEnabled(t *testing.T) {
	for _, tc := range []struct {
		env         map[string]string
		tty, flag   bool
		want        bool
		description string
	}{
		{map[string]string{}, true, false, true, "terminal"},
		{map[string]string{}, false, false, false, "pipe"},
		{map[string]string{"NO_COLOR": "1"}, true, false, false, "NO_COLOR"},
		{map[string]string{"NO_COLOR": ""}, true, false, true, "empty NO_COLOR"},
		{map[string]string{"TERM": "dumb"}, true, false, false, "dumb terminal"},
		{map[string]string{}, true, true, false, "--no-color"},
		{map[string]string{"CLICOLOR_FORCE": "1"}, false, false, true, "forced in a pipe"},
		{map[string]string{"CLICOLOR_FORCE": "1", "NO_COLOR": "1"}, false, false, false, "NO_COLOR beats force"},
	} {
		if got := ColorEnabled(func(k string) string { return tc.env[k] }, tc.tty, tc.flag); got != tc.want {
			t.Errorf("%s: got %v", tc.description, got)
		}
	}
}

func TestViewport(t *testing.T) {
	g := Graph{Dir: LR}
	for i := range 12 {
		g.Nodes = append(g.Nodes, Node{ID: fmt.Sprintf("n%d", i), Label: "step"})
		if i > 0 {
			g.Edges = append(g.Edges, Edge{From: fmt.Sprintf("n%d", i-1), To: fmt.Sprintf("n%d", i)})
		}
	}
	d, err := Layout(g, 80)
	if err != nil {
		t.Fatal(err)
	}
	w, h := d.Size()
	if w <= 80 {
		t.Fatalf("want a canvas wider than 80, got %d", w)
	}
	full := d.Lines(nil, false)
	view := d.View(nil, false, 30, 0, 40, h)
	for y := range h {
		want := []rune(full[y] + strings.Repeat(" ", w))[30:70]
		if got := view[y]; got != strings.TrimRight(string(want), " ") {
			t.Fatalf("row %d: got %q want %q", y, got, string(want))
		}
	}
	// Clamped: past the right edge shows the last 40 columns.
	if a, b := d.View(nil, false, 9999, 0, 40, h), d.View(nil, false, w-40, 0, 40, h); strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Error("view past the edge is not clamped")
	}
}

func TestLayoutRejectsBadGraphs(t *testing.T) {
	for _, g := range []Graph{
		{Nodes: []Node{{ID: "a"}, {ID: "a"}}},
		{Nodes: []Node{{ID: "a"}}, Edges: []Edge{{From: "a", To: "b"}}},
		{Nodes: []Node{{ID: "a", Subgraph: "s"}}},
		{Dir: 7},
	} {
		if _, err := Layout(g, 80); err == nil {
			t.Errorf("%+v: no error", g)
		}
	}
}

func TestCleanStripsEscapes(t *testing.T) {
	g := Graph{Nodes: []Node{{ID: "a", Label: "x\x1b[31mred\u202e"}}}
	d, err := Layout(g, 80)
	if err != nil {
		t.Fatal(err)
	}
	if s := d.String(); strings.ContainsAny(s, "\x1b\u202e") {
		t.Errorf("escape reached the output: %q", s)
	}
}

func TestCycleAndSelfLoopDoNotHang(t *testing.T) {
	g := Graph{
		Nodes: []Node{{ID: "a"}, {ID: "b"}, {ID: "c"}},
		Edges: []Edge{{From: "a", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "a"}, {From: "b", To: "b"}},
	}
	for _, dd := range dirs {
		g.Dir = dd.dir
		d, err := Layout(g, 80)
		if err != nil {
			t.Fatal(err)
		}
		checkGeometry(t, g, d)
	}
}

func TestEmptyGraph(t *testing.T) {
	d, err := Layout(Graph{}, 80)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := d.Size(); w != 0 || h != 0 || len(d.Lines(nil, true)) != 0 {
		t.Errorf("empty graph drew %dx%d", w, h)
	}
}

func TestWrap(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w, n int
		want string
	}{
		{"tests passed", 15, 3, "tests passed"},
		{"one two three four", 9, 3, "one two|three|four"},
		{"abcdefghijklmnop", 5, 3, "abcde|fghij|klmn…"},
		{"a b c d e f g h", 3, 2, "a b|c …"},
	} {
		if got := strings.Join(wrap(tc.in, tc.w, tc.n), "|"); got != tc.want {
			t.Errorf("wrap(%q, %d, %d) = %q, want %q", tc.in, tc.w, tc.n, got, tc.want)
		}
	}
}

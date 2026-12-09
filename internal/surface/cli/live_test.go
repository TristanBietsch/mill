package cli

import (
	"bytes"
	"strings"
	"testing"

	millcore "github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

func newTestLive(t *testing.T, src string, color bool) (*live, *bytes.Buffer) {
	t.Helper()
	f, err := mermaid.Parse("p.mmd", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	g := graphOf(f)
	d, err := render.Layout(g, 80)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	return newLive(core.IO{Err: &buf}, g, d, color, 80, 40), &buf
}

func ev(nr string, p event.Payload) event.Event { return event.Event{NR: nr, Payload: p} }

// The live view repaints from events alone: queued, working, retrying,
// done, failed, skipped; a retry replaces the attempt before it.
func TestLive_States(t *testing.T) {
	l, buf := newTestLive(t, "%% mill: 1\nflowchart TD\n    s([start]) --> a --> b\n    a --> c\n    c --> e\n", false)
	l.event(ev("", event.RunCreated{}))
	first := buf.String()
	if strings.Count(first, string(render.Pending.Glyph())) != 4 || strings.Contains(first, "\x1b[") {
		t.Fatalf("first drawing: every node but the start queued, no color:\n%s", first)
	}
	steps := []struct {
		e    event.Event
		node string
		want render.State
	}{
		{ev("a@1", event.NodeRunCreated{Node: "a"}), "a", render.Pending},
		{ev("a@1", event.NodeRunStarted{}), "a", render.Running},
		{ev("a@2", event.RetryScheduled{Attempt: 2}), "a", render.Retrying},
		{ev("a@2", event.NodeRunStarted{}), "a", render.Running},
		{ev("a@2", event.NodeRunFinished{State: millcore.StateDone}), "a", render.Done},
		{ev("b@1", event.NodeExpanded{Node: "b", Count: 0}), "b", render.Done},
		{ev("c[0]@1", event.NodeRunCreated{Node: "c"}), "c", render.Pending},
		{ev("c[1]@1", event.NodeRunCreated{Node: "c"}), "c", render.Pending},
		{ev("c[0]@1", event.NodeRunFinished{State: millcore.StateFailed}), "c", render.Pending},
		{ev("c[1]@1", event.NodeRunFinished{State: millcore.StateDone}), "c", render.Failed},
		{ev("e@1", event.NodeRunSkipped{Node: "e"}), "e", render.Skipped},
	}
	for i, s := range steps {
		l.event(s.e)
		if got := l.shown[s.node]; got != s.want {
			t.Errorf("step %d: %s = %v, want %v", i, s.node, got, s.want)
		}
	}
	l.event(ev("", event.Usage{})) // no repaint for other events
	l.event(ev("x@1", event.NodeRunFinished{State: millcore.StateCancelled}))
	if l.shown["x"] != render.Skipped {
		t.Errorf("cancelled = %v, want skipped (grey)", l.shown["x"])
	}
	out := buf.String()
	if !strings.Contains(out, "\x1b[") || !strings.Contains(out, "A\x1b[J") {
		t.Error("no erase sequence between drawings")
	}
	for _, g := range []render.State{render.Running, render.Retrying, render.Done, render.Failed, render.Skipped} {
		if !strings.ContainsRune(out, g.Glyph()) {
			t.Errorf("glyph %q never drawn", g.Glyph())
		}
	}
}

// Progress lines go above the diagram; a line without its newline waits.
func TestLive_Progress(t *testing.T) {
	l, buf := newTestLive(t, "%% mill: 1\nflowchart TD\n    a\n", true)
	l.event(ev("", event.RunCreated{}))
	if _, err := l.progress.Write([]byte("≋ p 123\n  ✓ a")); err != nil {
		t.Fatal(err)
	}
	if _, err := l.progress.Write([]byte(" 1 item")); err != nil {
		t.Fatal(err)
	}
	l.flush()
	out := buf.String()
	if !strings.Contains(out, "\x1b[J≋ p 123\n") || !strings.Contains(out, "\x1b[J  ✓ a 1 item\n") {
		t.Errorf("progress = %q", out)
	}
	if !strings.Contains(out, "\x1b[38;2;") {
		t.Error("color on, but no color drawn")
	}
	l.flush() // nothing left: writes nothing
}

// mill run draws the live diagram on a terminal: on stderr, with JSONL
// items alone on stdout; --no-color and NO_COLOR draw glyphs without color.
func TestRun_LiveDiagram(t *testing.T) {
	old := stderrSize
	stderrSize = func(core.IO) (int, int, bool) { return 100, 40, true }
	t.Cleanup(func() { stderrSize = old })
	t.Setenv("MILL_DATA_DIR", t.TempDir())
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "1")

	code, out, stderr := runMain(t, "run", "../../../examples/demo.mmd", "--input", "pause=0")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 3 || !strings.HasPrefix(lines[0], `{"kept":`) {
		t.Errorf("stdout is not the 3 JSONL items:\n%s", out)
	}
	for _, want := range []string{"( start )", "◇ n > 1?", "\x1b[38;2;78;158;110m", "✓", "\x1b[J"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q", want)
		}
	}
	_, _, stderr = runMain(t, "run", "../../../examples/demo.mmd", "--input", "pause=0", "--no-color")
	if strings.Contains(stderr, "\x1b[38;2;") || !strings.Contains(stderr, "✓") {
		t.Error("--no-color: color drawn, or no glyph")
	}
	t.Setenv("NO_COLOR", "1")
	_, _, stderr = runMain(t, "run", "../../../examples/demo.mmd", "--input", "pause=0")
	if strings.Contains(stderr, "\x1b[38;2;") {
		t.Error("NO_COLOR: color drawn")
	}
	// A diagram that does not parse draws nothing; the run reports it.
	if code, _, stderr := runMain(t, "run", filepathOf(t, "flowchart TD\n")); code != 5 || strings.Contains(stderr, "\x1b[") {
		t.Errorf("bad diagram: exit %d, stderr %q", code, stderr)
	}
}

// filepathOf writes src as p.mmd with an empty spec and returns its path.
func filepathOf(t *testing.T, src string) string {
	t.Helper()
	p, _ := pipelineFile(t, src, "return {}")
	return p
}

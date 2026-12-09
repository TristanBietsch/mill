package cli

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

const wideChain = "%% mill: 1\nflowchart LR\n    a[alpha] --> b[beta] --> c[gamma] --> d[delta]\n"

// A resize lays the diagram out again for the new width and draws it on a
// cleared screen; the same size again does nothing.
func TestLive_Resize(t *testing.T) {
	l, buf := newTestLive(t, wideChain, false)
	l.event(ev("", event.RunCreated{}))
	before := l.d
	buf.Reset()
	l.resize(40, 30)
	if l.d == before {
		t.Error("no new layout after the resize")
	}
	out := buf.String()
	if !strings.HasPrefix(out, "\x1b[H\x1b[2J") {
		t.Errorf("resize did not clear the screen: %q", out[:min(len(out), 20)])
	}
	for _, line := range strings.Split(strings.TrimPrefix(out, "\x1b[H\x1b[2J"), "\n") {
		if utf8.RuneCountInString(line) > 40 {
			t.Errorf("line wider than the new 40 columns: %q", line)
		}
	}
	buf.Reset()
	l.resize(40, 30)
	if buf.Len() != 0 {
		t.Error("the same size drew again")
	}
}

// A diagram taller than the terminal shows its top rows and a note.
func TestLive_TallDiagramNote(t *testing.T) {
	f, err := mermaid.Parse("p.mmd", []byte("%% mill: 1\nflowchart TD\n    a --> b --> c --> d --> e\n"))
	if err != nil {
		t.Fatal(err)
	}
	g := graphOf(f)
	d, err := render.Layout(g, 80)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	l := newLive(core.IO{Err: &buf}, g, d, false, 80, 6)
	l.event(ev("", event.RunCreated{}))
	_, dh := d.Size()
	if l.drawn != 6 {
		t.Errorf("drew %d rows in a 6-row window", l.drawn)
	}
	if want := "↓ " + strconv.Itoa(dh-5) + " more rows"; !strings.Contains(buf.String(), want) {
		t.Errorf("no %q note:\n%s", want, buf.String())
	}
}

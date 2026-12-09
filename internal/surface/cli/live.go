package cli

import (
	"bytes"
	"fmt"
	"strings"
	"sync"

	millcore "github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// live draws a run's diagram on stderr and repaints node states from the
// engine's events without a new layout (spec §17.7, §18.1 rule 8). Progress
// lines, and items when stdout is the same terminal, are written above it:
// each line erases the diagram, prints the line and draws the diagram again.
// A resize lays the diagram out again at the new width (SIGWINCH); a diagram
// taller than the terminal shows its top rows and a note of what is cut.
type live struct {
	mu    sync.Mutex
	o     core.IO
	g     render.Graph
	d     *render.Diagram
	color bool
	w, h  int      // the window the diagram is cut to, so redrawing stays in place
	nodes []string // the nodes that run: every node but the stadiums

	runs  map[string]map[string]render.State // node → node-run chain ("x", "x[2]") → state
	shown map[string]render.State
	drawn int // rows of the last drawing; 0 before the first

	progress, items *above
}

// above is a stream whose lines go above the diagram.
type above struct {
	l    *live
	text func(format string, args ...any) // core.IO's Note or Text
	part []byte                           // text after the last newline
}

func (a *above) Write(p []byte) (int, error) {
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	a.part = append(a.part, p...)
	i := bytes.LastIndexByte(a.part, '\n')
	if i < 0 {
		return len(p), nil
	}
	a.l.erase()
	a.text("%s", a.part[:i+1])
	a.part = append([]byte(nil), a.part[i+1:]...)
	a.l.draw()
	return len(p), nil
}

// flush writes a line left without its newline, above the diagram.
func (a *above) flush() {
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	if len(a.part) > 0 {
		a.l.erase()
		a.text("%s\n", a.part)
		a.part = nil
		a.l.draw()
	}
}

func newLive(o core.IO, g render.Graph, d *render.Diagram, color bool, w, h int) *live {
	l := &live{o: o, g: g, d: d, color: color, w: w, h: h,
		runs: map[string]map[string]render.State{}, shown: map[string]render.State{}}
	l.progress, l.items = &above{l: l, text: o.Note}, &above{l: l, text: o.Text}
	for _, n := range g.Nodes {
		if n.Shape != render.Stadium {
			l.nodes = append(l.nodes, n.ID)
		}
	}
	return l
}

// event folds one engine event into the node states and repaints when a
// node's state changed.
func (l *live) event(e event.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch p := e.Payload.(type) {
	case event.RunCreated: // every node starts queued
		for _, n := range l.nodes {
			l.shown[n] = render.Pending
		}
		l.erase() // a settings warning may have drawn it already
		l.draw()
		return
	case event.RunFinished: // what never ran will not: not queued any more
		for _, n := range l.nodes {
			if s := l.shown[n]; s == render.Pending || s == render.Running || s == render.Retrying {
				l.set(n, "end", render.Skipped)
				for c, s := range l.runs[n] {
					if s == render.Pending || s == render.Running || s == render.Retrying {
						l.runs[n][c] = render.Skipped
					}
				}
			}
		}
	case event.NodeExpanded:
		if p.Count == 0 { // an each node with no items is done at once
			l.set(p.Node, p.Node, render.Done)
		}
	case event.NodeRunCreated:
		l.set(p.Node, chain(e.NR), render.Pending)
	case event.NodeRunStarted:
		l.set(nodeOf(e.NR), chain(e.NR), render.Running)
	case event.RetryScheduled:
		l.set(nodeOf(e.NR), chain(e.NR), render.Retrying)
	case event.NodeRunSkipped:
		l.set(p.Node, chain(e.NR), render.Skipped)
	case event.NodeRunFinished:
		st := render.Failed
		switch p.State {
		case millcore.StateDone:
			st = render.Done
		case millcore.StateCancelled, millcore.StateSkipped:
			st = render.Skipped
		case millcore.StateFailed, millcore.StatePending, millcore.StateQueued, millcore.StateWorking, millcore.StateRetrying:
			// failed; a finished node-run is never in the others
		}
		l.set(nodeOf(e.NR), chain(e.NR), st)
	default:
		return
	}
	changed := false
	for n, runs := range l.runs {
		if s := fold(runs); s != l.shown[n] {
			l.shown[n], changed = s, true
		}
	}
	if changed {
		l.erase()
		l.draw()
	}
}

func (l *live) set(node, chain string, s render.State) {
	if l.runs[node] == nil {
		l.runs[node] = map[string]render.State{}
	}
	l.runs[node][chain] = s
}

// fold is a node's state from its node-runs': any running, else any
// retrying, else any queued, else any failed, else done when one is done,
// else skipped.
func fold(runs map[string]render.State) render.State {
	has := map[render.State]bool{}
	for _, s := range runs {
		has[s] = true
	}
	for _, s := range []render.State{render.Running, render.Retrying, render.Pending, render.Failed, render.Done} {
		if has[s] {
			return s
		}
	}
	return render.Skipped
}

// chain is a node-run id without its attempt: a retry replaces the attempt
// before it ("build@2" → "build", "build[3]@1" → "build[3]").
func chain(nr string) string {
	c, _, _ := strings.Cut(nr, "@")
	return c
}

// nodeOf is the node a node-run id belongs to.
func nodeOf(nr string) string {
	c := chain(nr)
	n, _, _ := strings.Cut(c, "[")
	return n
}

func (l *live) erase() {
	if l.drawn > 0 {
		l.o.Note("\x1b[%dA\x1b[J", l.drawn)
		l.drawn = 0
	}
}

func (l *live) draw() {
	_, dh := l.d.Size()
	rows := l.h
	if dh > l.h {
		rows = l.h - 1 // the last row says what is cut
	}
	lines := l.d.View(l.shown, l.color, 0, 0, l.w, max(rows, 1))
	if dh > l.h {
		lines = append(lines, cut(fmt.Sprintf("↓ %d more rows: the terminal is too short for the whole diagram", dh-len(lines)), l.w))
	}
	l.o.Note("%s\n", strings.Join(lines, "\n"))
	l.drawn = len(lines)
}

// resize lays the diagram out for a w×h window and draws it again. The
// terminal may have rewrapped the old drawing, so the screen is cleared
// rather than erased line by line; lines printed above stay in scrollback.
func (l *live) resize(w, h int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w == l.w && h == l.h {
		return
	}
	if d, err := render.Layout(l.g, w); err == nil {
		l.d = d
	}
	l.w, l.h = w, h
	l.o.Note("\x1b[H\x1b[2J")
	l.drawn = 0
	l.draw()
}

// flush writes what the streams hold without a newline.
func (l *live) flush() {
	l.items.flush()
	l.progress.flush()
}

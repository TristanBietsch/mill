package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const renderUsage = "mill render <pipeline|file.mmd|-|run> [--width N] [--no-color] [--store dir]"

// renderCmd implements `mill render` (spec §17.7): the diagram as
// box-drawing text on stdout. On a terminal a diagram bigger than the screen
// opens in a viewport; piped, it prints whole with a note on stderr. Given a
// run id that names no pipeline, it draws the diagram frozen in that run's
// directory with the node states of its events (spec §17.1).
func renderCmd(o core.IO, args []string) int {
	pos, fl, err := parseArgs(args, renderUsage, []string{"--no-color"}, []string{"--width", "--store"})
	if err != nil {
		return o.Fail(err)
	}
	w, err := width(o, fl["--width"])
	if err != nil {
		return o.Fail(err)
	}
	run, err := runArg(pos, fl["--store"])
	if err != nil {
		return o.Fail(err)
	}
	file, src := run.Diagram, run.DiagramSrc
	if run.ID == "" {
		if file, src, err = diagramArg(o, pos, renderUsage); err != nil {
			return o.Fail(err)
		}
	}
	f, err := mermaid.Parse(file, src)
	if err != nil {
		return o.Fail(err)
	}
	g := graphOf(f)
	d, err := render.Layout(g, w)
	if err != nil {
		return o.Fail(errs.Internal(err))
	}
	var states map[string]render.State
	if run.ID != "" {
		var name, state string
		states, name, state = runStates(g, d, run.Events)
		o.Note("run %s · %s · %s\n", run.ID, name, state)
	}
	color := colorOn(o.Out, fl["--no-color"] != "")
	dw, dh := d.Size()
	if fd, ok := terminal(o.Out); ok {
		if tw, th, err := termSize(fd); err == nil && (dw > tw || dh > th-1) {
			if inFd, ok := terminal(o.In); ok {
				return pager(o, d, states, inFd, tw, th, color)
			}
		}
	}
	o.Text("%s\n", strings.Join(d.Lines(states, color), "\n"))
	if dw > w {
		o.Note("render: %d columns, wider than %d\n", dw, w)
	}
	return exitOK
}

// runArg is the run that render's one argument names, when it names no
// pipeline file and a run in the store matches it; else the zero PastRun.
func runArg(pos []string, store string) (local.PastRun, error) {
	if len(pos) != 1 || pos[0] == "-" {
		return local.PastRun{}, nil
	}
	if _, err := os.Stat(local.Resolve(pos[0])); err == nil {
		return local.PastRun{}, nil
	}
	root, err := storeRoot(store)
	if err != nil {
		return local.PastRun{}, nil //nolint:nilerr // no store: the argument names no run
	}
	r, _, err := local.FindRun(root, pos[0])
	return r, err
}

// runStates replays a run's events into node states, as the live view of
// `mill run` would have shown them last, and returns them with the run's
// pipeline and state ("running" until it finished).
func runStates(g render.Graph, d *render.Diagram, evs []event.Event) (states map[string]render.State, name, state string) {
	w, h := d.Size()
	l := newLive(core.IO{Out: io.Discard, Err: io.Discard}, g, d, false, w, h)
	state = "running"
	for _, e := range evs {
		l.event(e)
		switch p := e.Payload.(type) {
		case event.RunCreated:
			name = p.Pipeline
		case event.RunFinished:
			state = string(p.State)
		}
	}
	return l.shown, name, state
}

// pager shows d in a w×h window that the arrow keys or h j k l pan; q or
// esc quits. shortcut: one key per read and no resize handling; upgrade if
// people pan big graphs often.
func pager(o core.IO, d *render.Diagram, states map[string]render.State, inFd, w, h int, color bool) int {
	old, err := makeRaw(inFd)
	if err != nil {
		o.Text("%s", d.String())
		return exitOK
	}
	defer func() { _ = restoreTTY(inFd, old) }()
	o.Text("\x1b[?1049h") // the alternate screen keeps the scrollback
	defer o.Text("\x1b[?1049l")
	return pan(o, d, states, color, w, h)
}

// pan is the pager's loop on o.In, which is in raw mode: one key per read.
func pan(o core.IO, d *render.Diagram, states map[string]render.State, color bool, w, h int) int {
	dw, dh := d.Size()
	x, y, buf := 0, 0, make([]byte, 8)
	for {
		lines := d.View(states, color, x, y, w, h-1)
		bar := cut(fmt.Sprintf(" %d,%d of %dx%d · arrows or hjkl pan · q quits ", x, y, dw, dh), w)
		o.Text("\x1b[H\x1b[2J%s\r\n\x1b[7m%s\x1b[0m", strings.Join(lines, "\r\n"), bar)
		n, err := o.In.Read(buf)
		if err != nil || n == 0 {
			break
		}
		switch k := string(buf[:n]); k {
		case "q", "\x1b", "\x03":
			return exitOK
		case "h", "\x1b[D", "\x1bOD":
			x = max(0, x-8)
		case "l", "\x1b[C", "\x1bOC":
			x = min(max(0, dw-w), x+8)
		case "k", "\x1b[A", "\x1bOA":
			y = max(0, y-4)
		case "j", "\x1b[B", "\x1bOB":
			y = min(max(0, dh-h+1), y+4)
		}
	}
	return exitOK
}

// cut shortens s to n runes.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

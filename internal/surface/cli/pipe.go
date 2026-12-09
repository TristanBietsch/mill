package cli

import (
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/TristanBietsch/mill/internal/config"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

// The terminal calls, swappable so tests can play a terminal.
var (
	isTerminal = term.IsTerminal
	termSize   = term.GetSize
	makeRaw    = term.MakeRaw
	restoreTTY = term.Restore
)

// stdinName names a diagram read from stdin in diagnostics.
const stdinName = "<stdin>"

// parseArgs splits args into positional arguments and flags. bools are
// flags without a value; vals take one (--f v or --f=v). An unknown flag is
// M1301 with a did-you-mean from both lists.
func parseArgs(args []string, usage string, bools, vals []string) (pos []string, flags map[string]string, err error) {
	flags = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		name, v, inline := strings.Cut(a, "=")
		switch {
		case contains(bools, name) && !inline:
			flags[name] = "true"
		case contains(bools, name):
			return nil, nil, errs.New("M1301", "%s takes no value", name).WithHelp(usage)
		case contains(vals, name) && inline:
			flags[name] = v
		case contains(vals, name):
			if i+1 >= len(args) {
				return nil, nil, errs.New("M1308", "%s needs a value", name).WithHelp(usage)
			}
			i++
			flags[name] = args[i]
		default:
			return nil, nil, errs.New("M1301", "unknown flag %q", name).
				Suggest(errs.Nearest(name, append(append([]string{}, bools...), vals...))...).WithHelp(usage)
		}
	}
	return pos, flags, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// piped reports whether r is a pipe (FIFO) or a redirected regular file
// (spec §14.5: no file and stdin is a pipe). A terminal, /dev/null, a socket
// (ssh, docker -i) or a reader a test passed in is not: reading those could
// block on input nobody sends.
func piped(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && (fi.Mode()&os.ModeNamedPipe != 0 || fi.Mode().IsRegular())
}

// terminal returns the fd of w when it is a terminal.
func terminal(w any) (int, bool) {
	f, ok := w.(*os.File)
	if !ok || !isTerminal(int(f.Fd())) {
		return 0, false
	}
	return int(f.Fd()), true
}

// diagramArg reads the diagram a command names: a file or pipeline name,
// `-` for stdin, or stdin when nothing is named and stdin is a pipe. file is
// the .mmd path, or stdinName.
func diagramArg(o core.IO, pos []string, usage string) (file string, src []byte, err error) {
	switch {
	case len(pos) > 1:
		return "", nil, errs.New("M1312", "unexpected argument %q", pos[1]).WithHelp(usage)
	case len(pos) == 0 && !piped(o.In):
		return "", nil, errs.New("M1308", "no pipeline given").WithHelp(usage)
	case len(pos) == 0 || pos[0] == "-":
		src, err = io.ReadAll(o.In)
		if err != nil {
			return "", nil, errs.Wrap(err, "M2003", "cannot read stdin")
		}
		return stdinName, src, nil
	}
	file = local.Resolve(pos[0])
	src, err = local.ReadDiagram(file)
	return file, src, err
}

// width is the width to draw at: --width, else the width of stdout when it
// is a terminal, else $COLUMNS, else 80 (spec §17.7).
func width(o core.IO, flag string) (int, error) {
	if flag != "" {
		n, err := strconv.Atoi(flag)
		if err != nil || n < 20 {
			return 0, errs.New("M1305", "--width %q is not a width", flag).WithHelp("a number of columns, 20 or more")
		}
		return n, nil
	}
	if fd, ok := terminal(o.Out); ok {
		if w, _, err := termSize(fd); err == nil && w > 0 {
			return w, nil
		}
	}
	if n, err := strconv.Atoi(config.Display("COLUMNS")); err == nil && n >= 20 {
		return n, nil
	}
	return 80, nil
}

// graphOf adapts a parsed diagram to the renderer. Subgraphs do not nest
// in v1 (the parser refuses it).
func graphOf(f *mermaid.File) render.Graph {
	g := render.Graph{Dir: render.TD}
	if f.Dir == mermaid.LR {
		g.Dir = render.LR
	}
	var walk func(s *mermaid.Scope, sub string)
	walk = func(s *mermaid.Scope, sub string) {
		for _, it := range s.Items {
			switch x := it.(type) {
			case *mermaid.Node:
				g.Nodes = append(g.Nodes, render.Node{ID: x.ID, Label: x.Label, Shape: render.Shape(x.Shape), Subgraph: sub})
			case *mermaid.Subgraph:
				g.Subgraphs = append(g.Subgraphs, render.Subgraph{ID: x.ID, Title: x.Title})
				walk(&x.Body, x.ID)
			}
		}
		for _, e := range s.Edges {
			g.Edges = append(g.Edges, render.Edge{From: e.From, To: e.To, Label: e.Label, Dotted: e.Kind == mermaid.Dotted})
		}
	}
	walk(&f.Body, "")
	return g
}

// colorOn applies spec §18.1 rule 8 to stream w.
func colorOn(w any, noColorFlag bool) bool {
	_, tty := terminal(w)
	return render.ColorEnabled(config.Display, tty, noColorFlag)
}

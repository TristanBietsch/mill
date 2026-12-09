// Package render draws a pipeline graph in the terminal with box-drawing
// characters (spec §18.7): a layered, Sugiyama-style layout that fits a
// width (80 columns by default), and a separate style layer so a state
// change repaints colors and badges without a new layout.
//
// The graph type here is the renderer's own; the Mermaid compile step adapts
// to it. Layout is deterministic: the same graph at the same width always
// draws the same bytes.
package render

import (
	"fmt"
	"strings"
	"unicode"
)

// Dir is the direction the diagram flows.
type Dir int

// Directions of the v1 subset (spec §7.4).
const (
	TD Dir = iota // top to bottom
	LR            // left to right
)

// Shape is how a node is drawn (spec §18.7).
type Shape int

// Node shapes.
const (
	Rect    Shape = iota // card, square corners
	Rounded              // card, round corners
	Diamond              // card with ◇ before the label
	Stadium              // one-line terminal: ( start )
)

// Node is one node of the graph. Subgraph names the subgraph it belongs to,
// or is empty.
type Node struct {
	ID       string
	Label    string
	Shape    Shape
	Subgraph string
}

// Edge is an arrow from one node to another. Label names the source's port;
// a Dotted edge only orders.
type Edge struct {
	From, To string
	Label    string
	Dotted   bool
}

// Subgraph is a dashed box around its member nodes, its title on the top
// border. Subgraphs do not nest.
type Subgraph struct {
	ID    string
	Title string
}

// Graph is what Layout draws.
type Graph struct {
	Dir       Dir
	Nodes     []Node
	Edges     []Edge
	Subgraphs []Subgraph
}

// State is a node's run state for the status overlay.
type State int

// Node states. None draws no badge.
const (
	None State = iota
	Pending
	Running
	Done
	Failed
	Skipped
	Retrying
)

// Glyph is the state's mark (spec §4, §18.6). It carries the meaning with
// no color. Running shows one spinner frame; the live view animates it.
func (s State) Glyph() rune {
	switch s {
	case Pending:
		return '○'
	case Running:
		return '⠋'
	case Done:
		return '✓'
	case Failed:
		return '✗'
	case Skipped:
		return '–'
	case Retrying:
		return '↻'
	case None:
	}
	return 0
}

// sgr is the state's rex color (spec §18.1 rule 8) as an SGR truecolor
// sequence, or "" for no color.
func (s State) sgr() string {
	switch s {
	case Pending, Running:
		return "\x1b[38;2;110;168;254m" // queued / working #6EA8FE
	case Done:
		return "\x1b[38;2;78;158;110m" // done #4E9E6E
	case Failed:
		return "\x1b[38;2;242;107;107m" // failed #F26B6B
	case Retrying:
		return "\x1b[38;2;245;185;74m" // warn #F5B94A
	case Skipped:
		return "\x1b[38;2;139;145;161m" // crashed (grey) #8B91A1
	case None:
	}
	return ""
}

// ColorEnabled applies spec §18.1's rule for one output stream: color only
// on a terminal, with NO_COLOR unset or empty, TERM not dumb and no
// --no-color; CLICOLOR_FORCE=1 forces it in a pipe. getenv is injected so
// this package reads no environment.
func ColorEnabled(getenv func(string) string, isTTY, noColorFlag bool) bool {
	if noColorFlag || getenv("NO_COLOR") != "" || getenv("TERM") == "dumb" {
		return false
	}
	return isTTY || getenv("CLICOLOR_FORCE") == "1"
}

// validate checks the graph's references. The compile step validates the
// .mmd first, so a failure here is a caller bug.
func validate(g Graph) error {
	ids := make(map[string]bool, len(g.Nodes))
	subs := make(map[string]bool, len(g.Subgraphs))
	for _, s := range g.Subgraphs {
		if subs[s.ID] {
			return fmt.Errorf("render: duplicate subgraph %q", s.ID)
		}
		subs[s.ID] = true
	}
	for _, n := range g.Nodes {
		if ids[n.ID] {
			return fmt.Errorf("render: duplicate node %q", n.ID)
		}
		if n.Subgraph != "" && !subs[n.Subgraph] {
			return fmt.Errorf("render: node %q in unknown subgraph %q", n.ID, n.Subgraph)
		}
		ids[n.ID] = true
	}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] {
			return fmt.Errorf("render: edge %s --> %s names an unknown node", e.From, e.To)
		}
	}
	if g.Dir != TD && g.Dir != LR {
		return fmt.Errorf("render: unknown direction %d", g.Dir)
	}
	return nil
}

// clean makes file text safe to print: control and format characters
// (escapes, bidi overrides, zero-width) become '?', so a label cannot
// drive the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return '?'
		}
		return r
	}, s)
}

// shortcut: one rune is one cell; East Asian wide runes and emoji overflow
// by their extra width. Upgrade with a width table if labels need them.
func runeLen(s string) int { return len([]rune(s)) }

// cut shortens s to at most n cells, ending in … when cut.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return string(r[:n-1]) + "…"
}

// wrap breaks s into at most maxLines lines of at most w cells, on spaces
// where it can; the last line ends in … when text is left over.
func wrap(s string, w, maxLines int) []string {
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for i := 0; i < len(words); i++ {
		wd := words[i]
		switch {
		case cur == "" && runeLen(wd) <= w:
			cur = wd
		case cur != "" && runeLen(cur)+1+runeLen(wd) <= w:
			cur += " " + wd
		case cur == "":
			// A word longer than the line: hard-break it.
			r := []rune(wd)
			lines = append(lines, string(r[:w]))
			words[i] = string(r[w:])
			i--
			continue
		default:
			lines = append(lines, cur)
			cur = ""
			i--
			continue
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		if len(last) >= w {
			last = last[:w-1]
		}
		lines[maxLines-1] = string(last) + "…"
	}
	return lines
}

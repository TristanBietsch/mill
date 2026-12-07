package render

import "strings"

// Line directions in a cell, on screen.
const (
	up uint8 = 1 << iota
	down
	left
	right
)

type cell struct {
	r      rune  // text, corner or arrow; wins over m
	m      uint8 // lines through the cell
	solid  bool  // a solid line passes; else the lines are dashed
	turn   bool  // some line ends or turns here: a 4-way cell is a join
	vs, hs bool  // a solid vertical, horizontal line passes
	owner  int   // node index + 1 for a card's frame, so state colors it
}

type rect struct{ x, y, w, h int }

func (a rect) overlaps(b rect) bool {
	return a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}

type placed struct {
	id     string
	r      rect
	bx, by int // badge cell; bx < 0 for none
}

// Diagram is a laid-out graph: a grid of cells, plus where each node sits
// so the status overlay can repaint without a new layout.
type Diagram struct {
	w, h  int
	cells [][]cell
	nodes []placed
	boxes []rect
}

// Size is the whole canvas in cells.
func (d *Diagram) Size() (w, h int) { return d.w, d.h }

// String is the diagram with no states and no color, one line per row.
func (d *Diagram) String() string {
	return strings.Join(d.Lines(nil, false), "\n") + "\n"
}

// Lines is the whole canvas with the states' badges, colored when color is
// set (decide it with ColorEnabled).
func (d *Diagram) Lines(states map[string]State, color bool) []string {
	return d.View(states, color, 0, 0, d.w, d.h)
}

// View is a w×h window of the canvas at column x, row y, for panning a
// diagram wider or taller than the terminal. The window is clamped to the
// canvas. Trailing spaces are trimmed.
func (d *Diagram) View(states map[string]State, color bool, x, y, w, h int) []string {
	w, h = min(max(w, 0), d.w), min(max(h, 0), d.h)
	x, y = min(max(x, 0), d.w-w), min(max(y, 0), d.h-h)
	st := make([]State, len(d.nodes)+1)
	badge := map[[2]int]rune{}
	for k, n := range d.nodes {
		s := states[n.id]
		st[k+1] = s
		if g := s.Glyph(); g != 0 && n.bx >= 0 {
			badge[[2]int{n.bx, n.by}] = g
		}
	}
	out := make([]string, 0, h)
	for row := y; row < y+h; row++ {
		var sb strings.Builder
		cur := ""
		runes := make([]rune, 0, w)
		styles := make([]string, 0, w)
		for col := x; col < x+w; col++ {
			c := d.cells[row][col]
			r := c.glyph()
			if g, ok := badge[[2]int{col, row}]; ok {
				r = g
			}
			runes = append(runes, r)
			styles = append(styles, st[c.owner].sgr())
		}
		end := len(runes)
		for end > 0 && runes[end-1] == ' ' && styles[end-1] == "" {
			end--
		}
		for k := range end {
			if color && styles[k] != cur {
				if cur != "" {
					sb.WriteString("\x1b[0m")
				}
				sb.WriteString(styles[k])
				cur = styles[k]
			}
			sb.WriteRune(runes[k])
		}
		if cur != "" {
			sb.WriteString("\x1b[0m")
		}
		out = append(out, sb.String())
	}
	return out
}

func (c cell) glyph() rune {
	if c.r != 0 {
		return c.r
	}
	dash := !c.solid
	switch c.m {
	case 0:
		return ' '
	case up, down, up | down:
		if dash {
			return '┆'
		}
		return '│'
	case left, right, left | right:
		if dash {
			return '┄'
		}
		return '─'
	case down | right:
		return '┌'
	case down | left:
		return '┐'
	case up | right:
		return '└'
	case up | left:
		return '┘'
	case up | down | right:
		return '├'
	case up | down | left:
		return '┤'
	case left | right | down:
		return '┬'
	case left | right | up:
		return '┴'
	}
	return '┼'
}

func (d *Diagram) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= d.w || y >= d.h {
		return nil
	}
	return &d.cells[y][x]
}

func (d *Diagram) mark(x, y int, m uint8, dashed bool, owner int) {
	if c := d.at(x, y); c != nil {
		c.m |= m
		c.solid = c.solid || !dashed
		c.turn = c.turn || (m != up|down && m != left|right)
		c.vs = c.vs || (!dashed && m&(up|down) != 0)
		c.hs = c.hs || (!dashed && m&(left|right) != 0)
		if owner != 0 {
			c.owner = owner
		}
	}
}

func (d *Diagram) text(x, y int, s string) {
	for _, r := range s {
		if c := d.at(x, y); c != nil {
			c.r = r
		}
		x++
	}
}

// frame draws a rectangle's border as lines, so edges join it cleanly.
func (d *Diagram) frame(r rect, dashed bool, owner int) {
	x2, y2 := r.x+r.w-1, r.y+r.h-1
	for x := r.x + 1; x < x2; x++ {
		d.mark(x, r.y, left|right, dashed, owner)
		d.mark(x, y2, left|right, dashed, owner)
	}
	for y := r.y + 1; y < y2; y++ {
		d.mark(r.x, y, up|down, dashed, owner)
		d.mark(x2, y, up|down, dashed, owner)
	}
	d.mark(r.x, r.y, down|right, dashed, owner)
	d.mark(x2, r.y, down|left, dashed, owner)
	d.mark(r.x, y2, up|right, dashed, owner)
	d.mark(x2, y2, up|left, dashed, owner)
}

// --- painting a layout ----------------------------------------------------------

// bits maps along-, along+, across-, across+ to screen directions.
func (t *lay) bits() [4]uint8 {
	if t.g.Dir == LR {
		return [4]uint8{left, right, up, down}
	}
	return [4]uint8{up, down, left, right}
}

func (t *lay) xy(p, q int) (x, y int) {
	q += t.off
	if t.g.Dir == LR {
		return p, q
	}
	return q, p
}

// line draws a straight run from (p1,q1) to (p2,q2), one axis fixed.
func (t *lay) line(d *Diagram, p1, q1, p2, q2 int, dashed bool) {
	b := t.bits()
	if p1 > p2 {
		p1, p2 = p2, p1
	}
	if q1 > q2 {
		q1, q2 = q2, q1
	}
	if p1 == p2 && q1 == q2 {
		return
	}
	for p := p1; p <= p2; p++ {
		for q := q1; q <= q2; q++ {
			var m uint8
			if p1 != p2 {
				if p > p1 {
					m |= b[0]
				}
				if p < p2 {
					m |= b[1]
				}
			} else {
				if q > q1 {
					m |= b[2]
				}
				if q < q2 {
					m |= b[3]
				}
			}
			x, y := t.xy(p, q)
			d.mark(x, y, m, dashed, 0)
		}
	}
}

func (t *lay) nodeRect(v int) rect {
	nv := t.vs[v]
	x, y := t.xy(t.P[nv.layer], nv.q)
	if t.g.Dir == LR {
		return rect{x, y, nv.l, nv.a}
	}
	return rect{x, y, nv.a, nv.l}
}

func (t *lay) boxRect(b boxr) rect {
	x1, y1 := t.xy(t.top[b.lo], b.bl)
	x2, y2 := t.xy(t.bot[b.hi], b.br)
	return rect{x1, y1, x2 - x1 + 1, y2 - y1 + 1}
}

func (t *lay) paint() *Diagram {
	lo, hi := 0, -1
	span := func(a, b int) {
		if hi < lo {
			lo, hi = a, b
			return
		}
		lo, hi = min(lo, a), max(hi, b)
	}
	for _, v := range t.vs {
		span(v.q, v.q+v.a-1)
	}
	for _, b := range t.boxes {
		span(b.bl, b.br)
	}
	for _, b := range t.bands {
		for _, l := range b.labels {
			span(l.q, l.q+runeLen(l.text)-1)
		}
	}
	t.off = -lo
	d := &Diagram{w: hi - lo + 1, h: t.along}
	if t.g.Dir == LR {
		d.w, d.h = d.h, d.w
	}
	if len(t.vs) == 0 {
		d.w, d.h = 0, 0
	}
	d.cells = make([][]cell, d.h)
	for y := range d.cells {
		d.cells[y] = make([]cell, d.w)
	}
	arrows := [2][4]rune{{'▼', '▽', '▲', '△'}, {'▶', '▷', '◀', '◁'}}[t.g.Dir]

	for _, b := range t.boxes {
		r := t.boxRect(b)
		d.frame(r, true, 0)
		d.boxes = append(d.boxes, r)
	}
	for v, nv := range t.vs {
		if nv.real < 0 {
			continue
		}
		r := t.nodeRect(v)
		p := placed{id: t.g.Nodes[nv.real].ID, r: r, bx: -1}
		if t.g.Nodes[nv.real].Shape != Stadium {
			d.frame(r, false, nv.real+1)
			p.bx, p.by = r.x+r.w-2, r.y
		}
		d.nodes = append(d.nodes, p)
	}

	// Edges: drop from the source to its track, run across, land on the target.
	for i, b := range t.bands {
		into := map[[2]int]bool{} // target, landing -> every edge there is dotted
		for _, nt := range b.nets {
			for _, si := range nt.segs {
				s := t.segs[si]
				all, ok := into[[2]int{s.to, s.land}]
				into[[2]int{s.to, s.land}] = (all || !ok) && s.dotted
			}
		}
		for _, nt := range b.nets {
			src := t.vs[nt.src]
			start := t.P[i] + src.l - 1
			if src.real < 0 {
				start = t.P[i]
			}
			end := func(v int) int {
				if t.vs[v].real >= 0 {
					return t.P[i+1] - 1
				}
				return t.P[i+1]
			}
			if nt.track >= 0 {
				tp := b.trkStart + nt.track
				t.line(d, start, nt.port, tp, nt.port, nt.dotted)
				for _, si := range nt.segs {
					t.line(d, tp, nt.port, tp, t.segs[si].land, t.segs[si].dotted)
				}
				for _, si := range nt.segs {
					c := t.segs[si].land
					t.line(d, tp, c, end(t.segs[si].to), c, t.segs[si].dotted)
				}
			} else {
				for _, si := range nt.segs {
					t.line(d, start, nt.port, end(t.segs[si].to), nt.port, t.segs[si].dotted)
				}
			}
			for _, si := range nt.segs {
				s := t.segs[si]
				switch {
				case t.vs[s.to].real >= 0 && !s.rev:
					a := arrows[0]
					if into[[2]int{s.to, s.land}] {
						a = arrows[1]
					}
					x, y := t.xy(t.P[i+1]-1, s.land)
					d.text(x, y, string(a))
				case s.rev && src.real >= 0:
					a := arrows[2]
					if s.dotted {
						a = arrows[3]
					}
					x, y := t.xy(start+1, s.port)
					d.text(x, y, string(a))
				}
			}
		}
	}

	// Two lines that only cross: the one along the flow stays whole and the
	// other breaks, so a crossing never reads as a join (┼ is a real join).
	for y := range d.cells {
		for x := range d.cells[y] {
			c := &d.cells[y][x]
			if c.m != up|down|left|right || c.turn {
				continue
			}
			switch {
			case t.g.Dir == TD && c.vs:
				c.r = '│'
			case t.g.Dir == TD:
				c.r = '┆'
			case c.hs:
				c.r = '─'
			default:
				c.r = '┄'
			}
		}
	}

	// Text last, over the lines.
	for v, nv := range t.vs {
		if nv.real < 0 {
			continue
		}
		r, c := t.nodeRect(v), t.cards[nv.real]
		if c.text != "" {
			d.text(r.x, r.y, c.text)
			continue
		}
		d.text(r.x+1, r.y, " "+c.title+" ")
		for k, ln := range c.body {
			d.text(r.x+1, r.y+1+k, ln)
		}
		if t.g.Nodes[nv.real].Shape == Rounded {
			d.text(r.x, r.y, "╭")
			d.text(r.x+r.w-1, r.y, "╮")
			d.text(r.x, r.y+r.h-1, "╰")
			d.text(r.x+r.w-1, r.y+r.h-1, "╯")
		}
	}
	for _, b := range t.bands {
		for _, l := range b.labels {
			x, y := t.xy(b.labStart+l.row, l.q)
			d.text(x, y, l.text)
		}
		if b.slot == 0 {
			continue
		}
		for _, nt := range b.nets {
			for _, si := range nt.segs {
				if s := t.segs[si]; s.label != "" {
					x, y := t.xy(b.labStart+1, s.port)
					if c := d.at(x, y); c != nil && c.r == 0 {
						d.text(x, y, " "+cut(clean(s.label), t.lv.maxLabel)+" ")
					}
				}
			}
		}
	}
	for k, b := range t.boxes {
		d.boxTitle(d.boxes[k], clean(t.subTitle(b.sub)))
	}
	return d
}

func (t *lay) subTitle(id string) string {
	for _, s := range t.g.Subgraphs {
		if s.ID == id {
			if s.Title != "" {
				return s.Title
			}
			return id
		}
	}
	return id
}

// boxTitle writes the title on the longest stretch of plain top border,
// leftmost first, so it never hides an edge that crosses the border.
func (d *Diagram) boxTitle(r rect, title string) {
	bestX, bestN := 0, 0
	run := 0
	for x := r.x + 1; x < r.x+r.w-1; x++ {
		c := d.at(x, r.y)
		if c != nil && c.r == 0 && c.m == left|right {
			run++
			if run > bestN {
				bestX, bestN = x-run+1, run
			}
			continue
		}
		run = 0
	}
	// A border cell and a space each side of the title; on a short stretch,
	// just the spaces.
	switch n := runeLen(title); {
	case bestN >= n+4:
		d.text(bestX+1, r.y, " "+title+" ")
	case bestN >= n+2:
		d.text(bestX, r.y, " "+title+" ")
	case bestN >= 3:
		d.text(bestX, r.y, " "+cut(title, bestN-2)+" ")
	}
}

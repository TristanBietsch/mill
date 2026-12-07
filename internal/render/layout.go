package render

import (
	"math"
	"slices"
	"strings"
)

// level is one try at fitting the width: card inner width, gap between
// neighbors in a layer, label lines per card and edge label length.
type level struct{ inner, gap, maxLines, maxLabel int }

// levels go from roomy to compact; Layout keeps the first that fits.
var levels = []level{
	{15, 4, 3, 12},
	{15, 2, 3, 12},
	{13, 2, 3, 10},
	{11, 2, 4, 8},
	{9, 1, 4, 6},
}

const maxLabelRows = 3

// Layout lays g out to fit width columns. A graph too big for the width at
// the most compact spacing comes back at that spacing, wider than width;
// show it through View.
func Layout(g Graph, width int) (*Diagram, error) {
	if err := validate(g); err != nil {
		return nil, err
	}
	for _, lv := range levels {
		if d := layout(g, lv); d.w <= width {
			return d, nil
		}
	}
	// It pans either way, so draw it roomy.
	return layout(g, levels[0]), nil
}

// The layout works in two axes: along (the flow: y in TD, x in LR) and
// across (x in TD, y in LR), so one algorithm serves both directions.

type vnode struct {
	real       int // index into Graph.Nodes; -1 for a dummy on a long edge
	sub        string
	layer, pos int
	a, l       int // size across and along
	q          int // across start
}

func (v *vnode) center() int { return v.q + v.a/2 }

type seg struct {
	from, to int
	label    string
	dotted   bool
	rev      bool // drawn against the flow (a cycle the input should not have)
	port     int
	land     int // across where it arrives
}

type netw struct {
	src, port int
	segs      []int
	lo, hi    int
	track     int // -1: no horizontal run
	dotted    bool
}

type label struct {
	row, q int
	text   string
}

type band struct {
	nets      []netw
	tracks    int
	labels    []label
	labelRows int // TD
	slot      int // LR: cells on the drop for labels
	labStart  int
	trkStart  int
}

type boxr struct {
	sub    string
	lo, hi int // layers
	bl, br int // across
	ok     bool
}

type card struct {
	title string
	body  []string
	text  string // stadium
}

type lay struct {
	g      Graph
	lv     level
	vs     []vnode
	cards  []card
	segs   []seg
	outs   [][]int // segs out of each vnode
	up     [][]int // vnodes one layer up
	down   [][]int
	layers [][]int
	bands  []band
	boxes  []boxr
	P, L   []int // along start and size per layer
	top    []int // along of the top border of boxes starting at a layer
	bot    []int
	along  int
	off    int // across shift so everything is at >= 0
}

func layout(g Graph, lv level) *Diagram {
	t := &lay{g: g, lv: lv}
	t.build()
	t.order()
	t.place()
	t.fitBoxes()
	t.route()
	t.measure()
	return t.paint()
}

func (t *lay) makeCard(n Node) (c card, w, h int) {
	id, lab, in := clean(n.ID), clean(n.Label), t.lv.inner
	if n.Shape == Stadium {
		if strings.TrimSpace(lab) == "" {
			lab = id
		}
		c.text = "( " + cut(lab, in) + " )"
		return c, runeLen(c.text), 1
	}
	c.title = cut(id, in-3)
	if lab != n.ID {
		if n.Shape == Diamond {
			c.body = wrap(lab, in-2, t.lv.maxLines)
			for k := range c.body {
				c.body[k] = "  " + c.body[k]
			}
		} else {
			c.body = wrap(lab, in, t.lv.maxLines)
		}
	}
	if len(c.body) == 0 {
		c.body = []string{""}
	}
	if n.Shape == Diamond {
		c.body[0] = "◇" + strings.TrimPrefix(c.body[0], " ")
	}
	return c, in + 2, 2 + len(c.body)
}

func (t *lay) build() {
	g := t.g
	idx := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		idx[n.ID] = i
		c, w, h := t.makeCard(n)
		t.cards = append(t.cards, c)
		a, l := w, h
		if g.Dir == LR {
			a, l = h, w
		}
		t.vs = append(t.vs, vnode{real: i, sub: n.Subgraph, a: a, l: l})
	}
	n := len(g.Nodes)
	// Break cycles: a DFS in input order reverses each back edge.
	adj := make([][]int, n)
	for ei, e := range g.Edges {
		if u, v := idx[e.From], idx[e.To]; u != v {
			adj[u] = append(adj[u], ei)
		}
	}
	rev := make([]bool, len(g.Edges))
	state := make([]int8, n)
	var dfs func(u int)
	dfs = func(u int) {
		state[u] = 1
		for _, ei := range adj[u] {
			switch v := idx[g.Edges[ei].To]; state[v] {
			case 0:
				dfs(v)
			case 1:
				rev[ei] = true
			}
		}
		state[u] = 2
	}
	for u := range n {
		if state[u] == 0 {
			dfs(u)
		}
	}
	// Longest-path layering: a node sits one layer past its furthest
	// upstream node.
	preds := make([][]int, n)
	for ei, e := range g.Edges {
		u, v := idx[e.From], idx[e.To]
		if u == v {
			continue
		}
		if rev[ei] {
			u, v = v, u
		}
		preds[v] = append(preds[v], u)
	}
	layer := make([]int, n)
	done := make([]bool, n)
	var lp func(v int) int
	lp = func(v int) int {
		if !done[v] {
			done[v] = true
			for _, u := range preds[v] {
				layer[v] = max(layer[v], lp(u)+1)
			}
		}
		return layer[v]
	}
	nl := 0
	for v := range n {
		t.vs[v].layer = lp(v)
		nl = max(nl, t.vs[v].layer+1)
	}
	// Long edges get a dummy node in each layer they cross.
	for ei, e := range g.Edges {
		u, v := idx[e.From], idx[e.To]
		if u == v {
			continue // shortcut: self-loops are not drawn; validate rejects cycles first
		}
		if rev[ei] {
			u, v = v, u
		}
		sub := ""
		if t.vs[u].sub == t.vs[v].sub {
			sub = t.vs[u].sub
		}
		prev := u
		for ly := t.vs[u].layer + 1; ly <= t.vs[v].layer; ly++ {
			next := v
			if ly < t.vs[v].layer {
				next = len(t.vs)
				t.vs = append(t.vs, vnode{real: -1, sub: sub, layer: ly, a: 1})
			}
			s := seg{from: prev, to: next, dotted: e.Dotted, rev: rev[ei]}
			if prev == u {
				s.label = e.Label
			}
			t.segs = append(t.segs, s)
			prev = next
		}
	}
	t.outs = make([][]int, len(t.vs))
	t.up = make([][]int, len(t.vs))
	t.down = make([][]int, len(t.vs))
	for si, s := range t.segs {
		t.outs[s.from] = append(t.outs[s.from], si)
		t.down[s.from] = append(t.down[s.from], s.to)
		t.up[s.to] = append(t.up[s.to], s.from)
	}
	if g.Dir == LR {
		// A card needs a row per port, and a row each side of its center
		// for edges that land on their own (see land).
		multiIn := make([]int, n)
		for _, e := range g.Edges {
			if u, v := idx[e.From], idx[e.To]; u != v && (len(adj[u]) > 1 || e.Dotted) && len(preds[v]) > 1 {
				multiIn[v]++
			}
		}
		for v := range n {
			if g.Nodes[v].Shape == Stadium {
				continue
			}
			if len(t.outs[v]) > 1 && t.perEdge(v) {
				t.vs[v].a = max(t.vs[v].a, len(t.outs[v])+2)
			}
			if multiIn[v] > 0 {
				t.vs[v].a = max(t.vs[v].a, 2*((multiIn[v]+1)/2)+3)
			}
		}
	}
	t.layers = make([][]int, nl)
	for v := range t.vs {
		ly := t.vs[v].layer
		t.vs[v].pos = len(t.layers[ly])
		t.layers[ly] = append(t.layers[ly], v)
	}
}

// --- ordering: barycenter sweeps, subgraph members kept together -----------

func (t *lay) setPos(i int) {
	for j, v := range t.layers[i] {
		t.vs[v].pos = j
	}
}

// groups splits a layer into items: a lone node, or all members of one
// subgraph in their current order, placed at the first member's slot.
func (t *lay) groups(ly []int) [][]int {
	var items [][]int
	at := map[string]int{}
	for _, v := range ly {
		s := t.vs[v].sub
		if s == "" {
			items = append(items, []int{v})
			continue
		}
		k, ok := at[s]
		if !ok {
			k = len(items)
			at[s] = k
			items = append(items, nil)
		}
		items[k] = append(items[k], v)
	}
	return items
}

func (t *lay) sortLayer(i int, nb [][]int) {
	bary := func(v int) float64 {
		if len(nb[v]) == 0 {
			return float64(t.vs[v].pos)
		}
		s := 0.0
		for _, u := range nb[v] {
			s += float64(t.vs[u].pos)
		}
		return s / float64(len(nb[v]))
	}
	items := t.groups(t.layers[i])
	key := make(map[int]float64, len(t.layers[i]))
	ikey := make([]float64, len(items))
	for k, it := range items {
		for _, v := range it {
			key[v] = bary(v)
			ikey[k] += key[v]
		}
		ikey[k] /= float64(len(it))
		slices.SortStableFunc(it, func(a, b int) int { return cmpf(key[a], key[b]) })
	}
	ord := make([]int, len(items))
	for k := range ord {
		ord[k] = k
	}
	slices.SortStableFunc(ord, func(a, b int) int { return cmpf(ikey[a], ikey[b]) })
	ly := t.layers[i][:0]
	for _, k := range ord {
		ly = append(ly, items[k]...)
	}
	t.setPos(i)
}

func cmpf(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// fixSubs makes subgraph members contiguous and puts subgraphs in the same
// left-to-right order in every layer, so their boxes cannot interleave.
func (t *lay) fixSubs() {
	if len(t.g.Subgraphs) == 0 {
		return
	}
	key := map[string]float64{}
	cnt := map[string]int{}
	for _, ly := range t.layers {
		for j, v := range ly {
			if s := t.vs[v].sub; s != "" {
				key[s] += (float64(j) + 0.5) / float64(len(ly))
				cnt[s]++
			}
		}
	}
	for i, ly := range t.layers {
		items := t.groups(ly)
		var slots []int
		var subs [][]int
		for k, it := range items {
			if t.vs[it[0]].sub != "" {
				slots = append(slots, k)
				subs = append(subs, it)
			}
		}
		slices.SortStableFunc(subs, func(a, b []int) int {
			sa, sb := t.vs[a[0]].sub, t.vs[b[0]].sub
			if c := cmpf(key[sa]/float64(cnt[sa]), key[sb]/float64(cnt[sb])); c != 0 {
				return c
			}
			return strings.Compare(sa, sb)
		})
		for n, k := range slots {
			items[k] = subs[n]
		}
		ly = ly[:0]
		for _, it := range items {
			ly = append(ly, it...)
		}
		t.setPos(i)
	}
}

func (t *lay) crossings() int {
	x := 0
	for a := range t.segs {
		for b := a + 1; b < len(t.segs); b++ {
			sa, sb := &t.segs[a], &t.segs[b]
			if t.vs[sa.from].layer != t.vs[sb.from].layer {
				continue
			}
			df := t.vs[sa.from].pos - t.vs[sb.from].pos
			dt := t.vs[sa.to].pos - t.vs[sb.to].pos
			if df*dt < 0 {
				x++
			}
		}
	}
	return x
}

func (t *lay) order() {
	t.fixSubs()
	snap := func() [][]int {
		c := make([][]int, len(t.layers))
		for i, ly := range t.layers {
			c[i] = slices.Clone(ly)
		}
		return c
	}
	best, bx := snap(), t.crossings()
	n := len(t.layers)
	for it := 0; it < 12 && bx > 0; it++ {
		if it%2 == 0 {
			for i := 1; i < n; i++ {
				t.sortLayer(i, t.up)
			}
		} else {
			for i := n - 2; i >= 0; i-- {
				t.sortLayer(i, t.down)
			}
		}
		t.fixSubs()
		if x := t.crossings(); x < bx {
			best, bx = snap(), x
		}
	}
	t.layers = best
	for i := range t.layers {
		t.setPos(i)
	}
}

// --- across coordinates ------------------------------------------------------

func (t *lay) sep(u, v int) int {
	s := t.gap()
	if su, sv := t.vs[u].sub, t.vs[v].sub; su != sv {
		if su != "" {
			s += 2 // box border and a space
		}
		if sv != "" {
			s += 2
		}
	}
	return s
}

// gap is the space between neighbors in a layer; LR stacks them in rows,
// which read twice as far apart as columns.
func (t *lay) gap() int {
	if t.g.Dir == LR {
		return 1
	}
	return t.lv.gap
}

// minDist is the least distance between the centers of neighbors u, v.
func (t *lay) minDist(u, v int) int {
	return t.vs[u].a - t.vs[u].a/2 + t.vs[v].a/2 + t.sep(u, v)
}

func (t *lay) setCenter(v, c int) { t.vs[v].q = c - t.vs[v].a/2 }

func (t *lay) place() {
	for _, ly := range t.layers {
		c := 0
		for j, v := range ly {
			if j > 0 {
				c += t.minDist(ly[j-1], v)
			}
			t.setCenter(v, c)
		}
	}
	n := len(t.layers)
	for range 4 {
		for i := 1; i < n; i++ {
			t.align(i, t.up)
		}
		for i := n - 2; i >= 0; i-- {
			t.align(i, t.down)
		}
	}
	for i := 1; i < n; i++ {
		t.align(i, t.up)
	}
}

// align moves layer i's nodes as close as it can to the mean center of
// their neighbors in nb, keeping order and spacing: isotonic regression by
// pool-adjacent-violators.
func (t *lay) align(i int, nb [][]int) {
	ly := t.layers[i]
	type blk struct {
		sum      float64
		n, start int
	}
	var st []blk
	o := 0
	off := make([]int, len(ly))
	for j, v := range ly {
		if j > 0 {
			o += t.minDist(ly[j-1], v)
		}
		off[j] = o
		d := float64(t.vs[v].center())
		if len(nb[v]) > 0 {
			s := 0
			for _, u := range nb[v] {
				s += t.vs[u].center()
			}
			d = float64(s) / float64(len(nb[v]))
		}
		st = append(st, blk{d - float64(o), 1, j})
		for len(st) > 1 {
			a, b := st[len(st)-2], st[len(st)-1]
			if a.sum/float64(a.n) <= b.sum/float64(b.n) {
				break
			}
			st = append(st[:len(st)-2], blk{a.sum + b.sum, a.n + b.n, a.start})
		}
	}
	for _, b := range st {
		z := int(math.Floor(b.sum/float64(b.n) + 0.5))
		for j := b.start; j < b.start+b.n; j++ {
			t.setCenter(ly[j], z+off[j])
		}
	}
}

func (t *lay) boxOf(si int) boxr {
	b := boxr{sub: t.g.Subgraphs[si].ID}
	for _, v := range t.vs {
		if v.sub != b.sub {
			continue
		}
		if !b.ok {
			b = boxr{sub: b.sub, lo: v.layer, hi: v.layer, bl: v.q, br: v.q + v.a - 1, ok: true}
			continue
		}
		b.lo, b.hi = min(b.lo, v.layer), max(b.hi, v.layer)
		b.bl, b.br = min(b.bl, v.q), max(b.br, v.q+v.a-1)
	}
	b.bl -= 2
	b.br += 2
	return b
}

// fitBoxes pushes nodes right until no node sits in a box it is not a
// member of. It only moves things right, so it ends.
func (t *lay) fitBoxes() {
	gap := t.gap()
	for range 100000 {
		changed := false
		for _, ly := range t.layers {
			for j := 1; j < len(ly); j++ {
				if m := t.vs[ly[j-1]].center() + t.minDist(ly[j-1], ly[j]); t.vs[ly[j]].center() < m {
					t.setCenter(ly[j], m)
					changed = true
				}
			}
		}
		if !changed && !t.pushOne(gap) {
			break
		}
	}
	t.boxes = t.boxes[:0]
	for si := range t.g.Subgraphs {
		if b := t.boxOf(si); b.ok {
			t.boxes = append(t.boxes, b)
		}
	}
}

func (t *lay) pushOne(gap int) bool {
	for si := range t.g.Subgraphs {
		b := t.boxOf(si)
		if !b.ok {
			continue
		}
		for i := b.lo; i <= b.hi; i++ {
			first := -1
			for _, v := range t.layers[i] {
				if t.vs[v].sub == b.sub {
					first = t.vs[v].pos
					break
				}
			}
			for _, v := range t.layers[i] {
				nv := &t.vs[v]
				if nv.sub == b.sub {
					continue
				}
				vl, vr := nv.q, nv.q+nv.a-1
				if vr+gap < b.bl || vl-gap > b.br {
					continue
				}
				left := 2*nv.center() < b.bl+b.br
				if first >= 0 {
					left = nv.pos < first
				}
				if left {
					d := vr + gap + 1 - b.bl
					for k := range t.vs {
						if t.vs[k].sub == b.sub {
							t.vs[k].q += d
						}
					}
				} else {
					nv.q += b.br + gap + 1 - vl
				}
				return true
			}
		}
	}
	return false
}

// --- routing -------------------------------------------------------------------

func (t *lay) route() {
	n := len(t.layers)
	t.bands = make([]band, max(n-1, 0))
	for i := range t.bands {
		t.routeBand(i)
	}
}

func (t *lay) routeBand(i int) {
	b := &t.bands[i]
	for _, u := range t.layers[i] {
		out := slices.Clone(t.outs[u])
		slices.SortStableFunc(out, func(a, c int) int {
			return t.vs[t.segs[a].to].center() - t.vs[t.segs[c].to].center()
		})
		v := t.vs[u]
		perEdge := t.perEdge(u)
		k := len(out)
		netAt := map[int]int{}
		for j, si := range out {
			port := v.center()
			if perEdge && k > 1 && v.real >= 0 && v.a >= 3 {
				port = v.q + 1 + (2*j+1)*(v.a-2)/(2*k)
			}
			t.segs[si].port = port
			ni, ok := netAt[port]
			if !ok {
				ni = len(b.nets)
				netAt[port] = ni
				b.nets = append(b.nets, netw{src: u, port: port, lo: port, hi: port, track: -1, dotted: true})
			}
			nt := &b.nets[ni]
			nt.segs = append(nt.segs, si)
			nt.dotted = nt.dotted && t.segs[si].dotted
		}
	}
	t.land(b)
	for ni := range b.nets {
		nt := &b.nets[ni]
		for _, si := range nt.segs {
			if c := t.segs[si].land; c != nt.port {
				nt.lo, nt.hi = min(nt.lo, c), max(nt.hi, c)
			}
		}
	}
	t.assignTracks(b)
	if t.g.Dir == TD {
		t.placeLabelsTD(i, b)
	} else {
		for _, nt := range b.nets {
			for _, si := range nt.segs {
				if s := t.segs[si]; s.label != "" {
					b.slot = max(b.slot, runeLen(cut(clean(s.label), t.lv.maxLabel))+4)
				}
			}
		}
	}
}

// land picks where each edge arrives. Edges into a node merge into one
// landing at its center, except an edge whose net also feeds other nodes:
// merged, a line joining it could seem to flow on to those, so it lands on
// a column of its own (two cells apart in TD, one row in LR).
func (t *lay) land(b *band) {
	multi := map[int]bool{} // seg -> its net feeds more than one node
	by := map[int][]int{}   // target -> segs, in net order
	var targets []int
	for _, nt := range b.nets {
		m := false
		for _, si := range nt.segs {
			m = m || t.segs[si].to != t.segs[nt.segs[0]].to
		}
		for _, si := range nt.segs {
			multi[si] = m
			to := t.segs[si].to
			if _, ok := by[to]; !ok {
				targets = append(targets, to)
			}
			by[to] = append(by[to], si)
		}
	}
	solid := map[int]bool{} // target -> some edge into it is solid
	for to, sis := range by {
		for _, si := range sis {
			solid[to] = solid[to] || !t.segs[si].dotted
		}
	}
	step := 2
	if t.g.Dir == LR {
		step = 1
	}
	for _, to := range targets {
		v := t.vs[to]
		c := v.center()
		used := map[int]bool{c: true}
		for _, si := range by[to] {
			s := &t.segs[si]
			s.land = c
			if own := multi[si] || (s.dotted && solid[to]); len(by[to]) < 2 || !own {
				continue
			}
			dir := 1
			if s.port < c {
				dir = -1
			}
		find:
			for k := step; k < v.a; k += step {
				for _, x := range []int{c + dir*k, c - dir*k} {
					if x > v.q && x < v.q+v.a-1 && !used[x] {
						s.land, used[x] = x, true
						break find
					}
				}
			}
		}
	}
}

// perEdge: a source with a labeled or reversed edge gives each edge its
// own port, so each label sits on its own line.
func (t *lay) perEdge(u int) bool {
	for _, si := range t.outs[u] {
		if t.segs[si].label != "" || t.segs[si].rev {
			return true
		}
	}
	return false
}

// assignTracks gives every net that turns one row of the band. A net whose
// drop column is another net's landing column goes above it, so a line
// that joins a trunk can only flow on to that trunk's own target.
func (t *lay) assignTracks(b *band) {
	owner := map[int]int{}
	for ni, nt := range b.nets {
		if nt.lo < nt.hi {
			owner[nt.port] = ni
		}
	}
	pred := make([][]int, len(b.nets))
	indeg := make([]int, len(b.nets))
	for ni, nt := range b.nets {
		if nt.lo == nt.hi {
			continue
		}
		for _, si := range nt.segs {
			c := t.segs[si].land
			if a, ok := owner[c]; ok && a != ni && c != nt.port && !slices.Contains(pred[ni], a) {
				pred[ni] = append(pred[ni], a)
				indeg[ni]++
			}
		}
	}
	// only[ni] is the one target of a net whose every edge turns to it;
	// such nets may share a row: together they form one trunk into it.
	only := make([]int, len(b.nets))
	for ni, nt := range b.nets {
		only[ni] = t.segs[nt.segs[0]].to
		for _, si := range nt.segs {
			if s := t.segs[si]; s.to != only[ni] || s.land == nt.port || s.land != t.vs[s.to].center() {
				only[ni] = -1
			}
		}
	}
	var rows [][]trackIv
	placed := make([]bool, len(b.nets))
	for range b.nets {
		pick := -1
		for ni, nt := range b.nets {
			if placed[ni] || (pick >= 0 && indeg[pick] == 0 && indeg[ni] > 0) {
				continue
			}
			if pick < 0 || (indeg[ni] == 0 && indeg[pick] > 0) || (indeg[ni] == indeg[pick] && nt.lo < b.nets[pick].lo) {
				pick = ni
			}
		}
		placed[pick] = true
		for nj := range b.nets {
			if slices.Contains(pred[nj], pick) {
				indeg[nj]--
			}
		}
		nt := &b.nets[pick]
		if nt.lo == nt.hi {
			continue
		}
		r := 0
		for _, a := range pred[pick] {
			if b.nets[a].track >= 0 {
				r = max(r, b.nets[a].track+1)
			}
		}
		for ; ; r++ {
			if r == len(rows) {
				rows = append(rows, nil)
			}
			if freeTrack(rows[r], nt.lo, nt.hi, only[pick]) {
				rows[r] = append(rows[r], trackIv{nt.lo, nt.hi, only[pick]})
				nt.track = r
				break
			}
		}
	}
	b.tracks = max(1, len(rows))
}

type trackIv struct{ lo, hi, only int }

func freeTrack(ivs []trackIv, lo, hi, only int) bool {
	for _, iv := range ivs {
		if iv.hi >= lo-1 && iv.lo <= hi+1 && (only < 0 || iv.only != only) {
			return false
		}
	}
	return true
}

// free reports whether [lo, hi] keeps one empty cell from every interval.
func free(ivs [][2]int, lo, hi int) bool {
	for _, iv := range ivs {
		if iv[1] >= lo-1 && iv[0] <= hi+1 {
			return false
		}
	}
	return true
}

// placeLabelsTD puts each port label beside its drop, on the side its
// target is, in the first label row where it touches no line.
func (t *lay) placeLabelsTD(i int, b *band) {
	block := map[int]bool{}
	for _, nt := range b.nets {
		block[nt.port] = true
	}
	for _, bx := range t.boxes {
		if bx.lo <= i && i < bx.hi {
			block[bx.bl], block[bx.br] = true, true
		}
	}
	var rows [][][2]int
	fits := func(r, lo, hi int) bool {
		for q := lo - 1; q <= hi+1; q++ {
			if block[q] {
				return false
			}
		}
		return r >= len(rows) || free(rows[r], lo, hi)
	}
	for _, nt := range b.nets {
		for _, si := range nt.segs {
			s := t.segs[si]
			if s.label == "" {
				continue
			}
			text := cut(clean(s.label), t.lv.maxLabel)
			right := s.land >= s.port
		search:
			for n := runeLen(text); n >= 1; n-- {
				cands := [][2]int{{s.port + 2, s.port + 1 + n}, {s.port - 1 - n, s.port - 2}}
				if !right {
					cands[0], cands[1] = cands[1], cands[0]
				}
				for r := 0; r < maxLabelRows; r++ {
					for _, c := range cands {
						if fits(r, c[0], c[1]) {
							for r >= len(rows) {
								rows = append(rows, nil)
							}
							rows[r] = append(rows[r], c)
							b.labels = append(b.labels, label{row: r, q: c[0], text: cut(text, n)})
							break search
						}
					}
				}
			}
		}
	}
	b.labelRows = len(rows)
}

// --- along coordinates ---------------------------------------------------------

func (t *lay) measure() {
	n := len(t.layers)
	t.P, t.L = make([]int, n), make([]int, n)
	t.top, t.bot = make([]int, n), make([]int, n)
	starts, ends := make([]bool, n), make([]bool, n)
	for _, b := range t.boxes {
		starts[b.lo], ends[b.hi] = true, true
	}
	p := 0
	for i := range n {
		if i > 0 {
			b := &t.bands[i-1]
			if ends[i-1] {
				t.bot[i-1] = p
				p += 2 // border, then a gap so no line runs along it
			}
			b.labStart = p
			p += b.labelRows + b.slot
			b.trkStart = p
			p += b.tracks
		}
		if starts[i] {
			if i > 0 {
				p++
			}
			t.top[i] = p
			p++
		}
		if i > 0 {
			p++ // arrow
		}
		t.P[i] = p
		for _, v := range t.layers[i] {
			t.L[i] = max(t.L[i], t.vs[v].l)
		}
		p += t.L[i]
	}
	if n > 0 && ends[n-1] {
		t.bot[n-1] = p
		p++
	}
	t.along = p
}

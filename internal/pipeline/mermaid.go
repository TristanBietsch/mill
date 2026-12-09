package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/partproto"
)

const (
	codeOrphan      = "M3022"
	codeUnreachable = "M3024"
	codeNoSpec      = "M3060"
	codeNoNode      = "M3061"
	codeUnlabeled   = "M3062"
	codeShape       = "M3063"
	codeStadium     = "M3064"
	codeSubgraph    = "M3065"
	codeHidden      = "M3067"
	codeInteractive = "M3206"
)

// SpecFile is a pipeline's spec file (`<name>.lua`, spec §7.2–§7.3) as
// luaapi loads it: the `pipeline` settings and one NodeDef per entry in
// `nodes`. Inputs, Outputs and Nodes are in the order the file writes them;
// entries the file computes come after, by name.
type SpecFile struct {
	Path        string
	Description string
	Inputs      []InputDecl
	Outputs     []OutputSpec
	Budget      budget.Limits // zero when `budget` is absent
	Nodes       []NodeDef
}

// NodeDef is one node's spec (§7.3). With is a plain tree (map[string]any,
// []any, string, int64, float64, bool); WithPos maps a path in it ("run",
// "env.HOME", "argv[0]") to where its text starts. Positions of values the
// file computes are those of the nearest written ancestor.
type NodeDef struct {
	ID, Uses, Model, IO string
	With                map[string]any
	WithPos             map[string]Pos
	Mode                string // "", "batch" or "each"
	Concurrency         int    // 0 when unset
	When                string
	OnError             string        // "", "fail" or "continue"
	Retry               *retry.Policy // nil when `retry` is absent
	Timeout             time.Duration // 0 when `timeout` is absent

	Pos, UsesPos, WhenPos, ConcurrencyPos, ModelPos Pos
}

// Mermaid is a pipeline in the two-file format (spec §7): the parsed diagram
// and its loaded spec file, with the bytes of both for diagnostics and the
// bundle hash.
type Mermaid struct {
	DiagramPath string
	DiagramSrc  []byte
	Diagram     *mermaid.File
	Spec        *SpecFile
	SpecSrc     []byte
}

// CompileMermaid checks a diagram against its spec file (spec §7.8) and
// compiles the pair into the Graph the engine runs. Solid edges are
// `in` (the label is the source's port), dotted edges are order only, and
// stadium nodes are terminals: a start's successors are sources, an end does
// nothing. Errors about the structure point into the diagram; errors about
// a node's settings point into the spec file. The first error is returned.
//
// A diagram with a subgraph that passes every other check returns its Graph
// together with M3065, so `validate` can report it as a warning while `run`
// refuses it.
func CompileMermaid(m Mermaid, env *expr.Env, parts PartSet) (*Graph, error) {
	if m.Spec == nil {
		m.Spec = &SpecFile{}
	}
	d := newDiagram(m)
	for _, check := range []func() error{
		func() error { return d.pair(m.Spec) },
		d.stadiums,
		func() error { return d.parts(parts) },
		d.edgeLabels,
		d.cycle,
		d.orphans,
		d.unreachable,
	} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	g, err := d.compile(m, env, parts)
	if err != nil {
		return nil, err
	}
	return g, d.subgraph()
}

// CheckDiagram runs the checks that need no spec file, for a diagram read
// without one (spec §14.5): start and end nodes, labels on edges out of a
// diamond, cycles, orphans. A subgraph gives M3065, as in CompileMermaid.
func CheckDiagram(path string, src []byte, f *mermaid.File) error {
	d := newDiagram(Mermaid{DiagramPath: path, DiagramSrc: src, Diagram: f, Spec: &SpecFile{}})
	for _, check := range []func() error{d.stadiums, d.diamondLabels, d.cycle, d.orphans} {
		if err := check(); err != nil {
			return err
		}
	}
	return d.subgraph()
}

func newDiagram(m Mermaid) *diagram {
	d := &diagram{
		dg:   &Spec{Path: m.DiagramPath, lines: srcLines(m.DiagramSrc)},
		sp:   &Spec{Path: m.Spec.Path, lines: srcLines(m.SpecSrc)},
		byID: map[string]*mermaid.Node{}, defs: map[string]*NodeDef{},
		in: map[string][]*mermaid.Edge{}, out: map[string][]*mermaid.Edge{},
		man: map[string]partproto.Manifest{},
	}
	d.flatten(&m.Diagram.Body)
	sort.SliceStable(d.nodes, func(a, b int) bool { return before(d.nodes[a].Pos, d.nodes[b].Pos) })
	sort.SliceStable(d.edges, func(a, b int) bool { return before(d.edges[a].Pos, d.edges[b].Pos) })
	for _, e := range d.edges {
		d.out[e.From] = append(d.out[e.From], e)
		d.in[e.To] = append(d.in[e.To], e)
	}
	return d
}

// IsSubgraph reports whether err is the M3065 that CompileMermaid and
// CheckDiagram return for a diagram that is fine but for a subgraph.
func IsSubgraph(err error) bool {
	e, ok := errs.As(err)
	return ok && e.Code == codeSubgraph
}

// subgraph is M3065 for the first subgraph, or nil.
func (d *diagram) subgraph() error {
	if sg := d.sub; sg != nil {
		return d.dgErr(codeSubgraph, "subgraph "+strconv.Quote(sg.ID)+" is a sub-pipeline, which mill cannot run yet",
			sg.Pos, len("subgraph"), "move its nodes out of the subgraph to run it; validate accepts it")
	}
	return nil
}

// diamondLabels is edgeLabels' first check without the parts: every solid
// edge out of a diamond has a label (M3062).
func (d *diagram) diamondLabels() error {
	for _, e := range d.edges {
		if e.Kind == mermaid.Solid && e.Label == "" && d.byID[e.From].Shape == mermaid.Diamond {
			return d.dgErr(codeUnlabeled, "the edge "+e.From+" --> "+e.To+" leaves a diamond and has no label",
				e.Pos, len("-->"), "label it with a port of "+e.From)
		}
	}
	return nil
}

// diagram is a flattened diagram and what the checks learn about it.
type diagram struct {
	dg, sp *Spec // positions and source lines of the diagram and the spec file
	nodes  []*mermaid.Node
	edges  []*mermaid.Edge
	sub    *mermaid.Subgraph // the first subgraph, if any
	byID   map[string]*mermaid.Node
	defs   map[string]*NodeDef
	in     map[string][]*mermaid.Edge
	out    map[string][]*mermaid.Edge
	man    map[string]partproto.Manifest
	start  string // the start node's ID, if the diagram has one
}

func (d *diagram) flatten(s *mermaid.Scope) {
	for _, it := range s.Items {
		switch x := it.(type) {
		case *mermaid.Node:
			d.nodes = append(d.nodes, x)
			d.byID[x.ID] = x
		case *mermaid.Subgraph:
			if d.sub == nil {
				d.sub = x
			}
			d.flatten(&x.Body)
		}
	}
	d.edges = append(d.edges, s.Edges...)
}

func before(a, b mermaid.Pos) bool { return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col }

func srcLines(src []byte) []string {
	if src == nil {
		return nil
	}
	return strings.Split(string(src), "\n")
}

func (d *diagram) dgErr(code, msg string, p mermaid.Pos, span int, help string) *errs.Error {
	return d.dg.errAt(code, msg, p.Line, p.Col, help).WithSpan(span)
}

func (d *diagram) spErr(code, msg string, p Pos, span int, help string) *errs.Error {
	return d.sp.errAt(code, msg, p.Line, p.Col, help).WithSpan(span)
}

func (d *diagram) ids() []string {
	out := make([]string, len(d.nodes))
	for i, n := range d.nodes {
		out[i] = n.ID
	}
	return out
}

// pair checks that every node but a stadium has a spec and every spec a
// node (M3060, M3061), and that no stadium has one (M3064).
func (d *diagram) pair(sf *SpecFile) error {
	for i := range sf.Nodes {
		d.defs[sf.Nodes[i].ID] = &sf.Nodes[i]
	}
	for _, n := range d.nodes {
		if _, ok := d.defs[n.ID]; !ok && n.Shape != mermaid.Stadium {
			return d.dgErr(codeNoSpec, "node "+strconv.Quote(n.ID)+" has no spec", n.Pos, len(n.ID),
				"add "+luaKey(n.ID)+` = { uses = "…" } to nodes in `+filepath.Base(sf.Path))
		}
	}
	for i := range sf.Nodes {
		def := &sf.Nodes[i]
		n, ok := d.byID[def.ID]
		switch {
		case !ok:
			e := d.spErr(codeNoNode, "spec "+strconv.Quote(def.ID)+" has no node in the diagram", def.Pos, len(def.ID), "")
			if c := closest(def.ID, d.ids()); c != "" {
				return e.Suggest(c)
			}
			return e.WithHelp("add the node to the diagram, or remove the spec")
		case n.Shape == mermaid.Stadium:
			return d.spErr(codeStadium, "node "+strconv.Quote(def.ID)+" is a stadium, a start or end, and takes no spec",
				def.Pos, len(def.ID), "remove the spec, or draw the node as id[label]")
		}
	}
	return nil
}

func luaKey(id string) string {
	if strings.Contains(id, "-") {
		return `["` + id + `"]`
	}
	return id
}

// stadiums checks that a stadium is a start (edges out) or an end (edges
// in), and that there is at most one start (M3064).
func (d *diagram) stadiums() error {
	for _, n := range d.nodes {
		if n.Shape != mermaid.Stadium {
			continue
		}
		in, out := len(d.in[n.ID]), len(d.out[n.ID])
		switch {
		case in > 0 && out > 0:
			return d.dgErr(codeStadium, "stadium "+strconv.Quote(n.ID)+" has edges in and out", n.Pos, len(n.ID),
				"a start has only edges out and an end only edges in; draw it as id[label] to make it a node")
		case out > 0 && d.start != "":
			return d.dgErr(codeStadium, "the diagram has two starts: "+strconv.Quote(d.start)+" and "+strconv.Quote(n.ID),
				n.Pos, len(n.ID), "keep one start node")
		case out > 0:
			d.start = n.ID
		}
		for _, e := range d.out[n.ID] {
			if e.Kind == mermaid.Dotted {
				return d.dgErr(codeStadium, "a dotted edge from start "+strconv.Quote(n.ID)+" orders nothing", e.Pos,
					len("-.->"), "make it solid: "+n.ID+" --> "+e.To)
			}
		}
	}
	return nil
}

// parts resolves each node's part (M3010), refuses parts that wait for a
// person (M3206), and matches shape to part: branch parts are diamonds and
// diamonds are branch parts (M3063).
func (d *diagram) parts(parts PartSet) error {
	for _, n := range d.nodes {
		def := d.defs[n.ID]
		if def == nil {
			continue
		}
		ns := &NodeSpec{ID: def.ID, Uses: def.Uses, Pos: def.Pos, usesPos: def.UsesPos}
		m, err := d.sp.part(ns, parts)
		if err != nil {
			return err
		}
		if m.Flags.Interactive {
			return d.spErr(codeInteractive, "part "+strconv.Quote(def.Uses)+" waits for a person; a pipeline never does",
				posOr(def.UsesPos, def.Pos), len(def.Uses), "replace it with a handoff")
		}
		d.man[n.ID] = m
		branch := isBranch(m)
		switch {
		case n.Shape == mermaid.Diamond && !branch:
			return d.dgErr(codeShape, "node "+strconv.Quote(n.ID)+" is a diamond, but its part "+strconv.Quote(m.ID)+
				" has no branch ports", n.Pos, len(n.ID), "draw it as "+n.ID+"[label], or use check, if or assert")
		case n.Shape != mermaid.Diamond && branch:
			return d.dgErr(codeShape, "node "+strconv.Quote(n.ID)+" uses "+strconv.Quote(m.ID)+
				", a branch part, and must be a diamond", n.Pos, len(n.ID), "draw it as "+n.ID+"{label}")
		}
	}
	return nil
}

// isBranch is the engine's test: any port set but the single default port.
func isBranch(m partproto.Manifest) bool {
	p := m.Ports()
	return len(p) != 1 || p[0] != partproto.PortOut
}

// edgeLabels checks that every solid edge out of a diamond is labeled
// (M3062) and that every label, and every unlabeled solid edge's default
// port, is a port of the source (M3011).
func (d *diagram) edgeLabels() error {
	for _, e := range d.edges {
		if e.Kind != mermaid.Solid {
			continue
		}
		src := d.byID[e.From]
		if src.Shape == mermaid.Stadium {
			if e.Label != "" {
				return d.dgErr(codeUnknownPort, "start "+strconv.Quote(e.From)+" has no port "+strconv.Quote(e.Label),
					e.Pos, len("-->"), "remove the label")
			}
			continue
		}
		ports := d.man[e.From].Ports()
		switch {
		case e.Label == "" && src.Shape == mermaid.Diamond:
			return d.dgErr(codeUnlabeled, "the edge "+e.From+" --> "+e.To+" leaves a diamond and has no label",
				e.Pos, len("-->"), "label it with a port of "+e.From+": "+e.From+" -->|"+ports[0]+"| "+e.To+"; ports: "+strings.Join(ports, ", "))
		case e.Label == "" && !hasPort(ports, partproto.PortOut):
			return d.dgErr(codeUnknownPort, "node "+strconv.Quote(e.From)+" ("+d.man[e.From].ID+") has no \"out\" port",
				e.Pos, len("-->"), "label the edge with a port: "+strings.Join(ports, ", "))
		case e.Label != "" && !hasPort(ports, e.Label):
			return d.dgErr(codeUnknownPort, "node "+strconv.Quote(e.From)+" ("+d.man[e.From].ID+") has no port "+
				strconv.Quote(e.Label), e.Pos, len("-->"), "ports: "+strings.Join(ports, ", "))
		}
	}
	return nil
}

// index maps node IDs to their place in d.nodes.
func (d *diagram) index() map[string]int {
	idx := make(map[string]int, len(d.nodes))
	for i, n := range d.nodes {
		idx[n.ID] = i
	}
	return idx
}

// deps lists, per node, the nodes it has an edge from, in file order.
func (d *diagram) deps() [][]int {
	idx := d.index()
	deps := make([][]int, len(d.nodes))
	for i, n := range d.nodes {
		set := map[int]bool{}
		for _, e := range d.in[n.ID] {
			set[idx[e.From]] = true
		}
		for j := range set {
			deps[i] = append(deps[i], j)
		}
		sort.Ints(deps[i])
	}
	return deps
}

// cycle rejects every cycle in the diagram (M3020), pointing at the edge
// that closes it.
func (d *diagram) cycle() error {
	cyc := findCycle(d.deps())
	if cyc == nil {
		return nil
	}
	// findCycle walks against the edges; reverse it to read along them.
	names := make([]string, len(cyc))
	for i, j := range cyc {
		names[len(cyc)-1-i] = d.nodes[j].ID
	}
	from, to := names[len(names)-2], names[len(names)-1]
	var closing *mermaid.Edge
	for _, e := range d.out[from] {
		if e.To == to {
			closing = e
			break
		}
	}
	return d.dgErr(codeCycle, "cycle in the diagram: "+strings.Join(names, " → "), closing.Pos, len("-->"),
		"remove the edge "+from+" --> "+to+"; repeat work inside one node instead")
}

// orphans finds nodes with no incoming edge when there is a start, and
// nodes with no edge at all when there is more than one node (M3022).
func (d *diagram) orphans() error {
	for _, n := range d.nodes {
		in, out := len(d.in[n.ID]), len(d.out[n.ID])
		switch {
		case in == 0 && out == 0 && len(d.nodes) > 1:
			return d.dgErr(codeOrphan, "node "+strconv.Quote(n.ID)+" has no edges", n.Pos, len(n.ID),
				"connect it, or delete it")
		case in == 0 && d.start != "" && n.Shape != mermaid.Stadium:
			return d.dgErr(codeOrphan, "node "+strconv.Quote(n.ID)+" has no incoming edge, and the diagram has a start",
				n.Pos, len(n.ID), "connect it: "+d.start+" --> "+n.ID)
		}
	}
	return nil
}

// unreachable finds nodes fed only by parts that never emit, or by nodes
// that are themselves unreachable (M3024).
func (d *diagram) unreachable() error {
	idx := d.index()
	dead := make([]bool, len(d.nodes))
	for _, i := range topoOrder(d.deps()) {
		n := d.nodes[i]
		ins := d.in[n.ID]
		if len(ins) == 0 || n.Shape == mermaid.Stadium {
			continue
		}
		dead[i] = true
		for _, e := range ins {
			j := idx[e.From]
			if e.Kind == mermaid.Solid && !dead[j] && !d.man[e.From].Flags.Silent {
				dead[i] = false
				break
			}
		}
		if dead[i] {
			return d.dgErr(codeUnreachable, "node "+strconv.Quote(n.ID)+" is unreachable: "+strconv.Quote(ins[0].From)+
				" never emits items", n.Pos, len(n.ID), "connect it after a node that emits items")
		}
	}
	return nil
}

// compile builds the compiler's Spec from the diagram and the spec
// file and compiles it, with expressions limited to upstream nodes.
func (d *diagram) compile(m Mermaid, env *expr.Env, parts PartSet) (*Graph, error) {
	sf := m.Spec
	s := &Spec{
		Name:        strings.TrimSuffix(filepath.Base(m.DiagramPath), ".mmd"),
		Description: sf.Description,
		Inputs:      sf.Inputs,
		Outputs:     sf.Outputs,
		Budget:      sf.Budget,
		Path:        sf.Path,
		lines:       d.sp.lines,
	}
	var dpos []mermaid.Pos
	for _, n := range d.nodes {
		def := d.defs[n.ID]
		if def == nil {
			continue
		}
		ns := NodeSpec{
			ID: def.ID, Uses: def.Uses, IO: def.IO, With: def.With, WithPos: def.WithPos,
			In: []string{}, Mode: def.Mode, Concurrency: def.Concurrency, When: def.When,
			OnError: def.OnError, Retry: def.Retry, Timeout: def.Timeout, Pos: def.Pos,
			usesPos: def.UsesPos, whenPos: def.WhenPos, concurrencyPos: def.ConcurrencyPos,
		}
		if def.Model != "" {
			if err := d.model(&ns, def); err != nil {
				return nil, err
			}
		}
		for _, e := range d.in[n.ID] {
			switch {
			case d.byID[e.From].Shape == mermaid.Stadium:
			case e.Kind == mermaid.Dotted:
				ns.Needs = append(ns.Needs, e.From)
			case e.Label != "":
				ns.In = append(ns.In, e.From+"."+e.Label)
			default:
				ns.In = append(ns.In, e.From)
			}
		}
		s.Nodes = append(s.Nodes, ns)
		dpos = append(dpos, n.Pos)
	}

	// upstream[i][j]: spec node j has a path of edges to spec node i.
	idx := map[string]int{}
	for i, ns := range s.Nodes {
		idx[ns.ID] = i
	}
	deps := make([][]int, len(s.Nodes))
	for i, ns := range s.Nodes {
		for _, e := range d.in[ns.ID] {
			if j, ok := idx[e.From]; ok {
				deps[i] = append(deps[i], j)
			}
		}
	}
	up := make([][]bool, len(s.Nodes))
	for _, i := range topoOrder(deps) {
		up[i] = make([]bool, len(s.Nodes))
		for _, j := range deps[i] {
			up[i][j] = true
			for k, v := range up[j] {
				up[i][k] = up[i][k] || v
			}
		}
	}

	g, err := compile(s, env, parts, up)
	if err != nil {
		return nil, err
	}
	dh, sh := sha256.Sum256(m.DiagramSrc), sha256.Sum256(m.SpecSrc)
	h := sha256.Sum256([]byte("mill-bundle-v2\n" + m.DiagramPath + "\n" + hex.EncodeToString(dh[:]) + "\n" + hex.EncodeToString(sh[:])))
	g.BundleHash = "sha256:" + hex.EncodeToString(h[:])
	g.File, g.lines = m.DiagramPath, d.dg.lines
	for _, e := range d.edges {
		if d.byID[e.To].Shape == mermaid.Stadium && d.byID[e.From].Shape != mermaid.Stadium && e.Kind == mermaid.Solid {
			if g.ended == nil {
				g.ended = map[string]bool{}
			}
			port := e.Label
			if port == "" {
				port = partproto.PortOut
			}
			g.ended[e.From+"."+port] = true
		}
	}
	source := false
	for _, nd := range g.Nodes {
		p := dpos[idx[nd.ID]]
		nd.Pos = Pos{Line: p.Line, Col: p.Col}
		if len(nd.In) == 0 {
			nd.In = nil
		}
		// A start's successors get the run's items; without a start, a
		// node with no incoming edge does (only the first, spec §7.4).
		if d.start != "" {
			for _, e := range d.out[d.start] {
				nd.Source = nd.Source || e.To == nd.ID && e.Kind == mermaid.Solid
			}
		} else {
			nd.Source = len(d.in[nd.ID]) == 0 && !source
			source = source || nd.Source
		}
	}
	return g, nil
}

// model maps a node's `model` into its agent's with.model (spec §7.3).
func (d *diagram) model(ns *NodeSpec, def *NodeDef) error {
	p := posOr(def.ModelPos, def.Pos)
	if !d.man[def.ID].Flags.Agent {
		return d.spErr(codeValue, "`model` is for agent nodes; "+strconv.Quote(def.ID)+" uses "+strconv.Quote(def.Uses),
			p, 0, "remove model")
	}
	if _, set := def.With["model"]; set {
		return d.spErr(codeValue, "node "+strconv.Quote(def.ID)+" sets its model twice, in `model` and `with.model`",
			p, 0, "keep one")
	}
	ns.With = maps.Clone(def.With)
	if ns.With == nil {
		ns.With = map[string]any{}
	}
	ns.With["model"] = def.Model
	ns.WithPos = maps.Clone(def.WithPos)
	if ns.WithPos == nil {
		ns.WithPos = map[string]Pos{}
	}
	ns.WithPos["model"] = p
	return nil
}

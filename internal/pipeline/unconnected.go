package pipeline

import (
	"sort"
	"strconv"
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
)

const codeUnconnected = "M3030"

// Unconnected returns one M3030 warning per declared output port that
// nothing reads, for nodes with two or more declared ports (Node.Ports
// minus "error"). Sorted by node position, then port.
//
// A port is read by a solid edge labeled with it (an unlabeled edge covers
// "out", or every port of a part with no "out"), by an edge to an end node,
// or by any `nodes.x` reference in a node's `with`, `when` or an output,
// which sees every port of x. A dotted edge alone connects nothing. assert's
// "else" port counts only with `else = "route"` (spec §10).
func Unconnected(g *Graph) []*errs.Error {
	ports := map[string][]string{}
	for _, n := range g.Nodes {
		ports[n.ID] = n.Ports
	}
	read := map[string]map[string]bool{} // node id -> port -> read
	mark := func(id, port string) {
		if read[id] == nil {
			read[id] = map[string]bool{}
		}
		read[id][port] = true
	}
	all := func(id string) {
		for _, p := range ports[id] {
			mark(id, p)
		}
	}
	tpl := func(t *expr.Template) {
		for _, id := range t.Refs().Nodes {
			all(id)
		}
	}
	for k := range g.ended {
		id, port, _ := strings.Cut(k, ".")
		mark(id, port)
	}
	for _, n := range g.Nodes {
		for _, r := range n.In {
			switch {
			case r.Port != "":
				mark(r.Node, r.Port)
			case hasPort(ports[r.Node], partproto.PortOut):
				mark(r.Node, partproto.PortOut)
			default:
				all(r.Node)
			}
		}
		walkTemplates(n.With, tpl)
		for _, v := range n.PerItem {
			walkTemplates(v, tpl)
		}
		if n.When != nil {
			tpl(n.When)
		}
	}
	for _, o := range g.Outputs {
		tpl(o.Expr)
	}

	var out []*errs.Error
	nodes := append([]*Node(nil), g.Nodes...)
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i].Pos, nodes[j].Pos
		return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
	})
	for _, n := range nodes {
		var declared []string
		for _, p := range n.Ports {
			if p != "error" {
				declared = append(declared, p)
			}
		}
		if len(declared) < 2 {
			continue
		}
		sort.Strings(declared)
		for _, p := range declared {
			if read[n.ID][p] || n.Uses == "assert" && p == "else" && !elseRoutes(n) {
				continue
			}
			e := errs.New(codeUnconnected, "port %s of node %s is not read by any node", strconv.Quote(p), strconv.Quote(n.ID)).
				At(g.File, n.Pos.Line, n.Pos.Col).InNode(n.ID).WithSpan(len(n.ID)).
				WithHelp(`draw an edge from it: ` + n.ID + ` -->|` + p + `| <node>, or ignore this warning: items sent there are dropped`)
			if n.Pos.Line >= 1 && n.Pos.Line <= len(g.lines) {
				_ = e.Src(strings.TrimRight(g.lines[n.Pos.Line-1], "\r"))
			}
			out = append(out, e)
		}
	}
	return out
}

// elseRoutes reports whether an assert node sets `else: route`.
func elseRoutes(n *Node) bool {
	m, ok := n.With.(map[string]any)
	if !ok {
		return false
	}
	t, ok := m["else"].(*expr.Template)
	if !ok || !t.IsLiteral() {
		return false
	}
	v, err := t.Eval(expr.Vars{})
	return err == nil && v == "route"
}

// walkTemplates calls f for every template in a compiled `with` tree.
func walkTemplates(v any, f func(*expr.Template)) {
	switch x := v.(type) {
	case *expr.Template:
		f(x)
	case map[string]any:
		for _, e := range x {
			walkTemplates(e, f)
		}
	case []any:
		for _, e := range x {
			walkTemplates(e, f)
		}
	}
}

package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
)

const open = "${{"

const (
	codeCycle       = "M3020"
	codeAmbiguous   = "M3021"
	codeUnknownNode = "M3012"
	codeUnknownIn   = "M3013"
	codeExpr        = "M3101"
	codeUnknownPart = "M5101"
)

// Compile validates s and builds the Graph. Every string leaf of `with` and
// every output is compiled with env; each nodes.X reference is an order edge
// X -> node; the data input is `in:` if given, else the primary upstream (the
// referenced node every other referenced node is upstream of), else M3021.
// Nodes come out topologically sorted, ties broken by file order. The first
// error found is returned.
func Compile(s *Spec, env *expr.Env, parts PartSet) (*Graph, error) {
	c := &compiler{s: s, env: env, nodeIdx: map[string]int{}, inputs: map[string]bool{}}
	for i, n := range s.Nodes {
		if _, dup := c.nodeIdx[n.ID]; dup {
			return nil, s.errAt(codeUnknown, "duplicate node "+strconv.Quote(n.ID), n.Pos.Line, n.Pos.Col, "")
		}
		c.nodeIdx[n.ID] = i
	}
	for _, in := range s.Inputs {
		c.inputs[in.Name] = true
	}

	n := len(s.Nodes)
	nodes := make([]*Node, n)
	refIdx := make([][]int, n) // nodes referenced from with, file order
	deps := make([][]int, n)   // refs plus explicit in, file order
	for i := range s.Nodes {
		ns := &s.Nodes[i]
		if !parts.Known(ns.Uses) {
			p := posOr(ns.usesPos, ns.Pos)
			return nil, s.errAt(codeUnknownPart,
				"unknown part "+strconv.Quote(ns.Uses)+" (M0 has sh, agent, stdout)",
				p.Line, p.Col, "use uses: sh, agent or stdout")
		}
		refs := map[string]bool{}
		with, err := c.compileTree(ns, ns.With, "", refs)
		if err != nil {
			return nil, err
		}
		inSet := map[int]bool{}
		for k, id := range ns.In {
			j, ok := c.nodeIdx[id]
			if !ok {
				p := posOr(at(ns.inPos, k), ns.Pos)
				return nil, c.unknownNode(id, p.Line, p.Col, "")
			}
			inSet[j] = true
		}
		refIdx[i] = c.idxOf(refs)
		set := map[string]bool{}
		for id := range refs {
			set[id] = true
		}
		for j := range inSet {
			set[s.Nodes[j].ID] = true
		}
		deps[i] = c.idxOf(set)
		nodes[i] = &Node{ID: ns.ID, Uses: ns.Uses, IO: ns.IO, With: with, Pos: ns.Pos}
	}

	outs := make([]Output, 0, len(s.Outputs))
	for _, o := range s.Outputs {
		tpl, err := c.compileString(o.Expr, o.Pos, map[string]bool{})
		if err != nil {
			return nil, err
		}
		outs = append(outs, Output{Name: o.Name, Expr: tpl})
	}

	if cyc := findCycle(deps); cyc != nil {
		names := make([]string, len(cyc))
		for i, j := range cyc {
			names[i] = s.Nodes[j].ID
		}
		p := s.Nodes[cyc[0]].Pos
		return nil, s.errAt(codeCycle, "dependency cycle: "+strings.Join(names, " → "), p.Line, p.Col,
			"remove one of the references or in: entries in the cycle")
	}
	order := topoOrder(deps)

	// Upstream closure, built in topological order.
	anc := make([][]bool, n)
	for _, i := range order {
		anc[i] = make([]bool, n)
		for _, d := range deps[i] {
			anc[i][d] = true
			for k, v := range anc[d] {
				if v {
					anc[i][k] = true
				}
			}
		}
	}

	for i := range s.Nodes {
		ns, nd := &s.Nodes[i], nodes[i]
		for _, d := range deps[i] {
			nd.After = append(nd.After, s.Nodes[d].ID)
		}
		switch {
		case ns.In != nil:
			nd.In = append([]string{}, ns.In...)
		case len(refIdx[i]) == 0:
			nd.Source = true
		default:
			var maximal []int
			for _, r := range refIdx[i] {
				shadowed := false
				for _, r2 := range refIdx[i] {
					if r2 != r && anc[r2][r] {
						shadowed = true
						break
					}
				}
				if !shadowed {
					maximal = append(maximal, r)
				}
			}
			if len(maximal) != 1 {
				names := make([]string, len(maximal))
				for k, j := range maximal {
					names[k] = s.Nodes[j].ID
				}
				return nil, s.errAt(codeAmbiguous,
					"node "+strconv.Quote(ns.ID)+" references independent nodes ("+strings.Join(names, ", ")+") and has no single input",
					ns.Pos.Line, ns.Pos.Col, "in: ["+strings.Join(names, ", ")+"]")
			}
			nd.In = []string{s.Nodes[maximal[0]].ID}
		}
	}

	g := &Graph{
		Name:       s.Name,
		BundleHash: s.bundleHash(),
		Inputs:     append([]InputDecl(nil), s.Inputs...),
		Outputs:    outs,
	}
	if g.Name == "" {
		g.Name = nameFromPath(s.Path)
	}
	for _, i := range order {
		g.Nodes = append(g.Nodes, nodes[i])
	}
	return g, nil
}

type compiler struct {
	s       *Spec
	env     *expr.Env
	nodeIdx map[string]int
	inputs  map[string]bool
}

// idxOf returns the file-order indices of the node ids in set.
func (c *compiler) idxOf(set map[string]bool) []int {
	out := make([]int, 0, len(set))
	for id := range set {
		out = append(out, c.nodeIdx[id])
	}
	sort.Ints(out)
	return out
}

func at(ps []Pos, i int) Pos {
	if i < len(ps) {
		return ps[i]
	}
	return Pos{}
}

func posOr(p, fallback Pos) Pos {
	if p.Line == 0 {
		return fallback
	}
	return p
}

// compileTree walks a with tree in file order, compiling each string leaf
// into a *expr.Template and passing other values through.
func (c *compiler) compileTree(ns *NodeSpec, v any, path string, refs map[string]bool) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(a, b int) bool {
			pa, pb := ns.WithPos[joinPath(path, keys[a])], ns.WithPos[joinPath(path, keys[b])]
			if pa != pb {
				return pa.Line < pb.Line || pa.Line == pb.Line && pa.Col < pb.Col
			}
			return keys[a] < keys[b]
		})
		out := make(map[string]any, len(x))
		for _, k := range keys {
			cv, err := c.compileTree(ns, x[k], joinPath(path, k), refs)
			if err != nil {
				return nil, err
			}
			out[k] = cv
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			cv, err := c.compileTree(ns, e, path+"["+strconv.Itoa(i)+"]", refs)
			if err != nil {
				return nil, err
			}
			out[i] = cv
		}
		return out, nil
	case string:
		return c.compileString(x, posOr(ns.WithPos[path], ns.Pos), refs)
	default:
		return v, nil
	}
}

// compileString compiles one string whose text starts at base, checks the
// names it references, and adds the node ids it references to refs.
func (c *compiler) compileString(str string, base Pos, refs map[string]bool) (*expr.Template, error) {
	tpl, err := c.env.Compile(str)
	if err != nil {
		return nil, c.mapExprErr(err, str, base)
	}
	r := tpl.Refs()
	for _, id := range r.Nodes {
		if _, ok := c.nodeIdx[id]; !ok {
			line, col := c.s.strPos(base, str, refOffset(str, "nodes", id))
			return nil, c.unknownNode(id, line, col, "in expression")
		}
		refs[id] = true
	}
	for _, name := range r.Inputs {
		if !c.inputs[name] {
			line, col := c.s.strPos(base, str, refOffset(str, "inputs", name))
			return nil, c.unknownInput(name, line, col)
		}
	}
	return tpl, nil
}

func (c *compiler) unknownNode(id string, line, col int, where string) *errs.Error {
	ids := make([]string, len(c.s.Nodes))
	for i, n := range c.s.Nodes {
		ids[i] = n.ID
	}
	msg := "unknown node " + strconv.Quote(id)
	prefix := ""
	if where != "" {
		msg += " " + where
		prefix = "nodes."
	} else {
		msg += " in `in`"
	}
	help := "known nodes: " + strings.Join(ids, ", ")
	if m := closest(id, ids); m != "" {
		help = "did you mean " + prefix + m
	}
	return c.s.errAt(codeUnknownNode, msg, line, col, help)
}

func (c *compiler) unknownInput(name string, line, col int) *errs.Error {
	names := make([]string, len(c.s.Inputs))
	for i, in := range c.s.Inputs {
		names[i] = in.Name
	}
	help := "declare it under inputs:"
	if len(names) > 0 {
		help = "known inputs: " + strings.Join(names, ", ")
	}
	if m := closest(name, names); m != "" {
		help = "did you mean inputs." + m
	}
	return c.s.errAt(codeUnknownIn, "unknown input "+strconv.Quote(name)+" in expression", line, col, help)
}

var offsetRe = regexp.MustCompile(` \(offset (\d+)\)$`)

// mapExprErr turns an expr compile error (positions relative to the string)
// into one positioned in the pipeline file.
func (c *compiler) mapExprErr(err error, str string, base Pos) error {
	var ee *errs.Error
	if !errors.As(err, &ee) {
		return c.s.errAt(codeExpr, err.Error(), base.Line, base.Col, "")
	}
	off, msg := 0, ee.Message
	if m := offsetRe.FindStringSubmatchIndex(msg); m != nil {
		off, _ = strconv.Atoi(msg[m[2]:m[3]])
		msg = msg[:m[0]]
	}
	line, col := c.s.strPos(base, str, off)
	return c.s.errAt(ee.Code, msg, line, col, ee.Help)
}

// refOffset returns the byte offset of the "${{" of the first expression in
// str that references base.name (as base.name or base["name"]); 0 if none.
func refOffset(str, base, name string) int {
	re, err := regexp.Compile(`\b` + base + `\s*(\.\s*` + regexp.QuoteMeta(name) + `\b|\[\s*["']` + regexp.QuoteMeta(name) + `["']\s*\])`)
	segs, serr := expr.Scan(str)
	if err != nil || serr != nil {
		return 0
	}
	for _, sg := range segs {
		if sg.IsExpr && re.MatchString(sg.Expr) {
			return sg.Offset
		}
	}
	return 0
}

// strPos maps a byte offset inside a string whose text starts at base to a
// file line and column. Block scalars map exactly. For plain and quoted
// scalars (escapes and line folding shift offsets) it locates the enclosing
// "${{" in the file and counts from there; it falls back to a line-by-line
// estimate if it cannot.
func (s *Spec) strPos(base Pos, str string, off int) (line, col int) {
	if off > len(str) {
		off = len(str)
	}
	idx := strings.Count(str[:off], "\n")
	colIn := utf8.RuneCountInString(str[strings.LastIndex(str[:off], "\n")+1 : off])
	if s.blockStart(base) {
		return base.Line + idx, base.Col + colIn
	}
	if l, c, ok := s.locateExpr(base, str, off); ok {
		return l, c
	}
	line = base.Line + idx
	if idx == 0 {
		return line, base.Col + colIn
	}
	src := s.srcLine(line)
	return line, len(src) - len(strings.TrimLeft(src, " ")) + 1 + colIn
}

// locateExpr finds in the file the "${{" that opens the expression containing
// str[off], by counting "${{" occurrences, and returns the position of off
// relative to it. It needs the expression to sit on one line.
func (s *Spec) locateExpr(base Pos, str string, off int) (line, col int, ok bool) {
	end := min(off+len(open), len(str))
	r := strings.LastIndex(str[:end], open)
	if r < 0 || strings.Contains(str[r:off], "\n") {
		return 0, 0, false
	}
	k := strings.Count(str[:r], open)
	for l := base.Line; l <= len(s.lines); l++ {
		src := s.srcLine(l)
		from := 0
		if l == base.Line {
			from = len(string([]rune(src)[:min(max(base.Col-1, 0), utf8.RuneCountInString(src))]))
		}
		for {
			j := strings.Index(src[from:], open)
			if j < 0 {
				break
			}
			if k == 0 {
				c := utf8.RuneCountInString(src[:from+j]) + 1
				return l, c + utf8.RuneCountInString(str[r:off]), true
			}
			k--
			from += j + len(open)
		}
	}
	return 0, 0, false
}

// blockStart reports whether base is the start of a block scalar's content,
// i.e. only indentation precedes it on its line.
func (s *Spec) blockStart(base Pos) bool {
	src := s.srcLine(base.Line)
	if base.Col < 1 || base.Col-1 > len(src) {
		return false
	}
	return strings.TrimSpace(src[:base.Col-1]) == ""
}

// closest returns the candidate within Levenshtein distance 2 of name (and
// shorter than len(name), so one-letter ids don't match anything), or "".
func closest(name string, cands []string) string {
	best, bestD := "", 3
	for _, c := range cands {
		if d := levenshtein(name, c); d < bestD && d < len(name) {
			best, bestD = c, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// findCycle returns a cycle in the dependency graph as node indices with the
// start repeated at the end (a → b → a), or nil. Search order is file order.
func findCycle(deps [][]int) []int {
	state := make([]int, len(deps)) // 0 unseen, 1 on stack, 2 done
	var stack []int
	var cyc []int
	var visit func(i int) bool
	visit = func(i int) bool {
		state[i] = 1
		stack = append(stack, i)
		for _, d := range deps[i] {
			if state[d] == 1 {
				start := 0
				for k, v := range stack {
					if v == d {
						start = k
					}
				}
				cyc = append(append([]int{}, stack[start:]...), d)
				return true
			}
			if state[d] == 0 && visit(d) {
				return true
			}
		}
		state[i] = 2
		stack = stack[:len(stack)-1]
		return false
	}
	for i := range deps {
		if state[i] == 0 && visit(i) {
			return cyc
		}
	}
	return nil
}

// topoOrder is Kahn's algorithm picking the lowest file index among ready
// nodes. deps must be acyclic.
func topoOrder(deps [][]int) []int {
	n := len(deps)
	indeg := make([]int, n)
	users := make([][]int, n)
	for i, ds := range deps {
		indeg[i] = len(ds)
		for _, d := range ds {
			users[d] = append(users[d], i)
		}
	}
	done := make([]bool, n)
	order := make([]int, 0, n)
	for len(order) < n {
		for i := 0; i < n; i++ {
			if !done[i] && indeg[i] == 0 {
				done[i] = true
				order = append(order, i)
				for _, u := range users[i] {
					indeg[u]--
				}
				break
			}
		}
	}
	return order
}

func (s *Spec) bundleHash() string {
	h := sha256.Sum256([]byte("mill-bundle-v1\n" + s.Path + "\n" + hex.EncodeToString(s.src[:])))
	return "sha256:" + hex.EncodeToString(h[:])
}

func nameFromPath(path string) string {
	b := filepath.Base(path)
	for _, ext := range []string{".mill.yaml", ".mill.yml", ".yaml", ".yml"} {
		if strings.HasSuffix(b, ext) {
			return strings.TrimSuffix(b, ext)
		}
	}
	return b
}

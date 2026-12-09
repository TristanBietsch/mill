package mermaid

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/errs"
)

var versionRe = regexp.MustCompile(`^%%[ \t]*mill:[ \t]*([0-9]+)$`)

// otherDiagrams are Mermaid diagram types other than flowcharts.
var otherDiagrams = map[string]bool{
	"sequenceDiagram": true, "classDiagram": true, "classDiagram-v2": true, "stateDiagram": true,
	"stateDiagram-v2": true, "erDiagram": true, "journey": true, "gantt": true, "pie": true,
	"quadrantChart": true, "requirementDiagram": true, "gitGraph": true, "mindmap": true,
	"timeline": true, "zenuml": true, "sankey-beta": true, "xychart-beta": true, "block-beta": true,
	"packet-beta": true, "kanban": true, "architecture-beta": true, "radar-beta": true,
	"treemap-beta": true, "flowchart-elk": true, "C4Context": true, "C4Container": true,
	"C4Component": true, "C4Dynamic": true, "C4Deployment": true,
}

type parser struct {
	lexer
	f       *File
	header  bool
	nodes   map[string]*Node
	subs    map[string]*Subgraph
	owner   map[string]*Subgraph // node ID → the subgraph it first appeared in; nil is the top level
	parent  map[*Subgraph]*Subgraph
	stack   []*Subgraph // open subgraphs
	pending []string    // comments waiting for the next statement
}

// Parse reads a .mmd diagram. file names it in errors. The error, if any, is
// an *errs.Error (M2110, M2111 or M2302) with the line and column of the
// first problem.
func Parse(file string, src []byte) (*File, error) {
	lines := strings.Split(string(src), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	p := &parser{
		lexer: lexer{file: file},
		f:     &File{},
		nodes: map[string]*Node{}, subs: map[string]*Subgraph{},
		owner: map[string]*Subgraph{}, parent: map[*Subgraph]*Subgraph{},
	}
	for n, line := range lines {
		p.reset(n+1, strings.TrimSuffix(line, "\r"))
		if err := p.checkChars(); err != nil {
			return nil, err
		}
		var err *errs.Error
		if n == 0 {
			err = p.version()
		} else {
			err = p.line()
		}
		if err != nil {
			return nil, err
		}
	}
	end := len(lines) + 1
	if !p.header {
		return nil, errs.New("M2110", "expected the header flowchart TD or flowchart LR").At(file, end, 1).
			WithHelp("add a line: flowchart TD")
	}
	if len(p.stack) > 0 {
		s := p.stack[len(p.stack)-1]
		return nil, errs.New("M2110", "subgraph %q is not closed", s.ID).At(file, s.Pos.Line, s.Pos.Col).
			Src(strings.TrimSuffix(lines[s.Pos.Line-1], "\r")).WithHelp("add a line: end")
	}
	p.f.Body.Trailing = p.pending
	return p.f, nil
}

func (p *parser) version() *errs.Error {
	s := trim(p.src)
	switch {
	case s == "---":
		return p.outside(1, "front matter is not in the v1 subset")
	case strings.HasPrefix(s, "%%{"):
		return p.outside(strings.Index(p.src, "%%{")+1, "%%{ }%% directives are not in the v1 subset")
	}
	m := versionRe.FindStringSubmatchIndex(s)
	if m == nil || s[m[2]:m[3]] == "0" || (len(s[m[2]:m[3]]) > 1 && s[m[2]] == '0') {
		return p.at("M2110", 1, "missing version line").WithHelp("make the first line: %% mill: 1")
	}
	if v := s[m[2]:m[3]]; v != "1" {
		col := utf8.RuneCountInString(p.src[:strings.Index(p.src, s)+m[2]]) + 1
		return p.at("M2302", col, "the diagram needs mill format %s; this mill reads format 1", v).
			WithHelp("upgrade mill")
	}
	return nil
}

func (p *parser) line() *errs.Error {
	p.skipSpace()
	if p.eol() {
		return nil
	}
	if p.peek(0) == '%' && p.peek(1) == '%' {
		if p.peek(2) == '{' {
			return p.outside(p.col(), "%%{ }%% directives are not in the v1 subset")
		}
		p.pending = append(p.pending, strings.TrimRight(string(p.r[p.i+2:]), " \t"))
		return nil
	}
	if !p.header {
		return p.headerLine()
	}
	return p.statement()
}

func (p *parser) headerLine() *errs.Error {
	col := p.col()
	w := p.word()
	if w != "flowchart" && w != "graph" {
		if otherDiagrams[w] {
			return p.outside(col, "%s is not in the v1 subset: mill reads flowcharts only", w)
		}
		return p.at("M2110", col, "expected the header flowchart TD or flowchart LR").
			WithHelp("add a line before it: flowchart TD")
	}
	p.skipSpace()
	dcol := p.col()
	switch d := p.word(); d {
	case "TD", "TB":
		p.f.Dir = TD
	case "LR":
		p.f.Dir = LR
	case "RL", "BT", "v":
		return p.outside(dcol, "direction %s is not in the v1 subset; use TD or LR", d)
	case "":
		if c := p.peek(0); c == '<' || c == '>' || c == '^' {
			return p.outside(dcol, "direction %c is not in the v1 subset; use TD or LR", c)
		}
		if p.eol() || p.peek(0) == ';' {
			return p.outside(dcol, "a header without a direction is not in the v1 subset").WithHelp(w + " TD")
		}
		return p.at("M2110", dcol, "expected a direction, TD or LR")
	default:
		return p.at("M2110", dcol, "unknown direction %q; use TD or LR", d)
	}
	if err := p.endOfStatement(); err != nil {
		return err
	}
	p.header = true
	p.f.Header, p.pending = p.pending, nil
	return nil
}

// endOfStatement checks that only spaces are left on the line.
func (p *parser) endOfStatement() *errs.Error {
	p.skipSpace()
	switch {
	case p.eol():
		return nil
	case p.peek(0) == ';':
		return p.outside(p.col(), "';' statement separators are not in the v1 subset")
	case p.peek(0) == '%' && p.peek(1) == '%':
		return p.at("M2110", p.col(), "a comment must be on its own line")
	}
	return p.at("M2110", p.col(), "unexpected %q", p.peek(0))
}

func (p *parser) scope() *Scope {
	if n := len(p.stack); n > 0 {
		return &p.stack[n-1].Body
	}
	return &p.f.Body
}

func (p *parser) statement() *errs.Error {
	save := p.i
	switch w := p.word(); {
	case keywords[w]:
		if c := p.peek(0); c == ':' || isSpace(c) {
			if p.skipSpace(); c == ':' || (!p.eol() && !isArrowChar(p.peek(0))) {
				return p.outside(save+1, "%s statements are not in the v1 subset", w)
			}
		}
	case w == "subgraph":
		if p.eol() || isSpace(p.peek(0)) {
			return p.subgraph(save + 1)
		}
	case w == "end":
		if p.skipSpace(); p.eol() {
			if len(p.stack) == 0 {
				return p.at("M2110", save+1, "end with no open subgraph")
			}
			p.scope().Trailing, p.pending = p.pending, nil
			p.stack = p.stack[:len(p.stack)-1]
			return nil
		}
	}
	p.i = save
	return p.chain()
}

func (p *parser) subgraph(col int) *errs.Error {
	if len(p.stack) > 0 {
		return p.outside(col, "nested subgraphs are not in the v1 subset")
	}
	p.skipSpace()
	switch {
	case p.eol():
		return p.at("M2110", p.col(), "the subgraph has no id").WithHelp("subgraph notify [Notify]")
	case p.peek(0) == '"':
		return p.outside(p.col(), "a subgraph without an id is not in the v1 subset").WithHelp(`subgraph notify ["Notify"]`)
	}
	id, icol, err := p.id()
	if err != nil {
		return err
	}
	switch {
	case p.subs[id] != nil:
		return p.at("M2110", icol, "subgraph %q is already defined at line %d", id, p.subs[id].Pos.Line)
	case p.nodes[id] != nil:
		return p.outside(icol, "subgraph %q has the id of a node; edges to subgraphs are not in the v1 subset", id)
	}
	title := id
	if p.skipSpace(); p.peek(0) == '[' {
		open := p.col()
		p.i++
		if title, err = p.text(']', open); err != nil {
			return err
		}
	} else if !p.eol() && p.peek(0) != ';' && p.peek(0) != '%' {
		return p.outside(p.col(), "a subgraph title outside brackets is not in the v1 subset").
			WithHelp("subgraph " + id + " [Title]")
	}
	if err := p.endOfStatement(); err != nil {
		return err
	}
	s := &Subgraph{ID: id, Title: title, Comments: p.pending, Pos: Pos{p.ln, col}}
	p.pending = nil
	sc := p.scope()
	sc.Items = append(sc.Items, s)
	if n := len(p.stack); n > 0 {
		p.parent[s] = p.stack[n-1]
	}
	p.subs[id] = s
	p.stack = append(p.stack, s)
	return nil
}

func (p *parser) chain() *errs.Error {
	from, err := p.node()
	if err != nil {
		return err
	}
	var first *Edge
	for {
		p.skipSpace()
		c := p.peek(0)
		switch {
		case p.eol():
			if first != nil && p.pending != nil {
				first.Comments, p.pending = p.pending, nil
			}
			return nil
		case c == '&' || c == '@':
			return p.outside(p.col(), "%q is not in the v1 subset", c)
		case c == ':' && p.peek(1) == ':' && p.peek(2) == ':':
			return p.outside(p.col(), "::: classes are not in the v1 subset")
		case isArrowChar(c) || ((c == 'o' || c == 'x') && isArrowChar(p.peek(1))):
		default:
			return p.endOfStatement()
		}
		kind, label, acol, err := p.arrow()
		if err != nil {
			return err
		}
		if p.skipSpace(); p.eol() {
			return p.at("M2110", acol, "the edge has no target")
		}
		to, err := p.node()
		if err != nil {
			return err
		}
		e := &Edge{From: from, To: to, Kind: kind, Label: label, Pos: Pos{p.ln, acol}}
		sc := p.common(p.owner[from], p.owner[to])
		sc.Edges = append(sc.Edges, e)
		if first == nil {
			first = e
		}
		from = to
	}
}

// common returns the body of the innermost subgraph holding both a and b.
func (p *parser) common(a, b *Subgraph) *Scope {
	in := map[*Subgraph]bool{}
	for s := a; s != nil; s = p.parent[s] {
		in[s] = true
	}
	for s := b; s != nil; s = p.parent[s] {
		if in[s] {
			return &s.Body
		}
	}
	return &p.f.Body
}

// node reads one node mention and registers it at its first appearance.
func (p *parser) node() (string, *errs.Error) {
	id, col, err := p.id()
	if err != nil {
		return "", err
	}
	if p.subs[id] != nil {
		return "", p.outside(col, "edges to or from subgraph %q are not in the v1 subset", id)
	}
	if p.peek(0) == '@' {
		return "", p.outside(p.col(), "@{ } node data is not in the v1 subset")
	}
	scol := p.col()
	shape, label, ok, err := p.shape()
	if err != nil {
		return "", err
	}
	if n := p.nodes[id]; n != nil {
		if ok {
			return "", p.outside(scol, "node %q already appeared at line %d; a second shape is not in the v1 subset", id, n.Pos.Line).
				WithHelp("write the shape once, at the node's first appearance, and use the bare id after")
		}
		// In Mermaid a mention inside a subgraph moves the node into it.
		if k := len(p.stack); k > 0 && p.owner[id] != p.stack[k-1] {
			return "", p.outside(col, "node %q is outside subgraph %q; mentioning it inside the block is not in the v1 subset",
				id, p.stack[k-1].ID).WithHelp("write edges that leave the subgraph after its end")
		}
		return id, nil
	}
	if !ok {
		shape, label = Rect, id
	}
	n := &Node{ID: id, Shape: shape, Label: label, Comments: p.pending, Pos: Pos{p.ln, col}}
	p.pending = nil
	p.nodes[id] = n
	sc := p.scope()
	sc.Items = append(sc.Items, n)
	if k := len(p.stack); k > 0 {
		p.owner[id] = p.stack[k-1]
	}
	return id, nil
}

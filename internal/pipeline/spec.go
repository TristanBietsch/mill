// Package pipeline parses the M0 pipeline file subset into a positioned Spec
// and compiles it into a Graph: validated, with edges inferred and nodes in
// topological order.
package pipeline

import (
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// Pos is a 1-based line and column in the pipeline file.
type Pos struct{ Line, Col int }

// Spec is a parsed pipeline file. Nodes, Inputs and Outputs keep file order.
type Spec struct {
	Mill        int
	Name        string
	Description string
	Inputs      []InputDecl
	Nodes       []NodeSpec
	Outputs     []OutputSpec
	Path        string

	// Set by Parse; a hand-built Spec has no source text and so gets no
	// source lines in diagnostics and a hash of empty source.
	lines []string
	src   [32]byte // sha256 of the file bytes
}

// InputDecl is one declared pipeline input. Default is nil unless HasDefault;
// whole-number defaults are int64 and fractional ones float64.
type InputDecl struct {
	Name, Type, Description string
	Default                 any
	HasDefault              bool
	Pos                     Pos
}

// NodeSpec is one node as written. Pos is the position of the node id; With
// values are Go trees (map[string]any, []any, string, int64, float64, bool,
// nil). WithPos maps a path in With ("run", "env.HOME", "args[0]") to the
// file position where that value's text starts.
type NodeSpec struct {
	ID, Uses, IO string
	With         map[string]any
	In           []string // nil when `in` is absent
	Pos          Pos
	WithPos      map[string]Pos

	usesPos Pos
	inPos   []Pos // parallel to In
}

// OutputSpec is one declared pipeline output: a name and an expression
// string. Pos is where the expression text starts.
type OutputSpec struct {
	Name, Expr string
	Pos        Pos
}

// Graph is a validated pipeline: nodes in topological order (ties broken by
// file order).
type Graph struct {
	Name, BundleHash string
	Inputs           []InputDecl
	Nodes            []*Node
	Outputs          []Output
}

// Node is a compiled node. With is a tree whose string leaves are
// *expr.Template. PerItem holds the `with` fields the part evaluates once
// per item (its manifest's PerItem), compiled the same way and kept out of
// With; PerItemSrc is their text as written. In is the data input, After
// every upstream node this one waits for, both in file order. Ports are the
// part's output ports. Source marks a node with no references and no `in`.
type Node struct {
	ID, Uses, IO string
	With         any
	PerItem      map[string]any
	PerItemSrc   map[string]string
	In           []InRef
	After        []string
	Ports        []string
	Source       bool
	Pos          Pos
}

// InRef is one data input: an upstream node and one of its output ports.
// An empty Port is the default: the node's "out" port, or every port of a
// part that has no "out" when the input was inferred.
type InRef struct {
	Node, Port string
}

func (r InRef) String() string {
	if r.Port == "" {
		return r.Node
	}
	return r.Node + "." + r.Port
}

// Output is a compiled pipeline output.
type Output struct {
	Name string
	Expr *expr.Template
}

// PartSet is what the compiler knows about parts. parthost.Registry
// implements it.
type PartSet interface {
	Manifest(id string) (partproto.Manifest, bool)
	IDs() []string
}

// errAt builds a positioned error in this spec's file, attaching the source
// line when the spec was produced by Parse.
func (s *Spec) errAt(code, msg string, line, col int, help string) *errs.Error {
	return errs.New(code, "%s", msg).At(s.Path, line, col).Src(s.srcLine(line)).WithHelp(help)
}

func (s *Spec) srcLine(line int) string {
	if line < 1 || line > len(s.lines) {
		return ""
	}
	return strings.TrimRight(s.lines[line-1], "\r")
}

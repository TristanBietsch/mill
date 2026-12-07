// Package pipeline parses the M0 pipeline file subset into a positioned Spec
// and compiles it into a Graph: validated, with edges inferred and nodes in
// topological order.
package pipeline

import (
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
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
// *expr.Template. In is the data input (upstream node ids), After every
// upstream node this one waits for, both in file order. Source marks a node
// with no references and no `in`.
type Node struct {
	ID, Uses, IO string
	With         any
	In           []string
	After        []string
	Source       bool
	Pos          Pos
}

// Output is a compiled pipeline output.
type Output struct {
	Name string
	Expr *expr.Template
}

// PartSet reports which part ids exist. parthost.Registry implements it.
type PartSet interface{ Known(id string) bool }

// errAt builds a positioned error in this spec's file, attaching the source
// line when the spec was produced by Parse.
func (s *Spec) errAt(code, msg string, line, col int, help string) *errs.Error {
	return &errs.Error{
		Code: code, Message: msg, File: s.Path,
		Line: line, Col: col, Source: s.srcLine(line), Help: help,
	}
}

func (s *Spec) srcLine(line int) string {
	if line < 1 || line > len(s.lines) {
		return ""
	}
	return strings.TrimRight(s.lines[line-1], "\r")
}

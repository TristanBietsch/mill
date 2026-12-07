// Package pipeline parses the M0 pipeline file subset into a positioned Spec
// and compiles it into a Graph: validated, with edges inferred and nodes in
// topological order.
package pipeline

import (
	"strings"
	"time"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/retry"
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
	Budget      budget.Limits // zero when `budget` is absent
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
	Needs        []string
	Mode         string // "", "batch" or "each"
	Concurrency  int    // 0 when unset
	When         string
	OnError      string        // "", "fail" or "continue"
	Retry        *retry.Policy // nil when `retry` is absent; parsed and validated
	Timeout      time.Duration // 0 when `timeout` is absent; otherwise > 0
	Pos          Pos
	WithPos      map[string]Pos

	usesPos, whenPos, concurrencyPos Pos
	inPos                            []Pos // parallel to In
	needsPos                         []Pos // parallel to Needs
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
	Budget           budget.Limits // zero when the pipeline sets no `budget`
	// File and lines (the source text) place warnings from Unconnected.
	File  string
	lines []string
}

// Node is a compiled node. With is a tree whose string leaves are
// *expr.Template. PerItem holds the `with` fields the part evaluates once
// per item (its manifest's PerItem), compiled the same way and kept out of
// With; PerItemSrc is their text as written. In is the data input, After
// every upstream node this one waits for, both in file order. Ports are the
// part's output ports. Source marks a node with no references and no `in`.
type Node struct {
	ID, Uses, IO string
	// Mode is ModeBatch or ModeEach, never empty. Light is the part's flag. Concurrency caps the live node-runs of
	// an each node. When, if set, must evaluate to true for the node to
	// run. OnError is what a failure of this node means for the run.
	Mode        string
	Concurrency int
	When        *expr.Template
	OnError     string
	// Retry is retry.DefaultPolicy() when the node sets no `retry`. Timeout
	// bounds one node-run: the node's `timeout`, else DefaultAgentTimeout for
	// an agent part and DefaultTimeout for any other.
	Retry   retry.Policy
	Timeout time.Duration
	Light   bool
	Agent   bool
	// Idempotent is the part's flag: running it again is safe, which the
	// default retry policy needs.
	Idempotent bool
	With       any
	PerItem    map[string]any
	PerItemSrc map[string]string
	In         []InRef
	After      []string
	Ports      []string
	Source     bool
	Pos        Pos
}

// Node modes and error policies.
const (
	ModeBatch = "batch"
	ModeEach  = "each"

	OnErrorFail     = "fail"
	OnErrorContinue = "continue"

	// DefaultConcurrency is an each node's cap when it sets none.
	DefaultConcurrency = 4

	// DefaultTimeout is a node-run's time limit when the node sets none;
	// DefaultAgentTimeout is the same for a part with Flags.Agent.
	DefaultTimeout      = 30 * time.Minute
	DefaultAgentTimeout = 2 * time.Hour

	// maxTimeout is the largest `timeout` a node may set.
	maxTimeout = 24 * time.Hour
)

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

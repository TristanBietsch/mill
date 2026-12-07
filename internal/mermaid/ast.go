// Package mermaid reads and writes mill's pipeline diagrams: the strict v1
// subset of Mermaid flowcharts (spec §7.4). Parse turns a .mmd file into a
// typed AST or one coded error with its line and column; Print writes the
// AST back in the canonical form of spec §7.6.
package mermaid

// Pos is a 1-based line and column; the column counts runes.
type Pos struct{ Line, Col int }

// Direction is the flowchart direction. TB is read as TD.
type Direction string

// The directions v1 allows.
const (
	TD Direction = "TD"
	LR Direction = "LR"
)

// Shape is a node's shape (spec §7.4, Shapes).
type Shape int

// The node shapes v1 allows.
const (
	Rect    Shape = iota // id[Label]
	Rounded              // id(Label)
	Diamond              // id{Label}: a branch
	Stadium              // id([Label]): a start or end terminal
)

// EdgeKind is a solid (data) or dotted (order only) edge.
type EdgeKind int

// The edge kinds v1 allows.
const (
	Solid  EdgeKind = iota // a --> b, a -->|port| b
	Dotted                 // a -.-> b
)

// File is a parsed diagram. Comments are the text after `%%`, kept so Print
// can put each one back above the statement that followed it.
type File struct {
	Dir    Direction
	Header []string // comments between the version line and the header
	Body   Scope
}

// Scope is the top level or a subgraph's body.
type Scope struct {
	Items    []Item   // *Node or *Subgraph, in order of first appearance
	Edges    []*Edge  // edges whose lowest common scope is this one, in file order
	Trailing []string // comments with no statement after them in this scope
}

// Item is a *Node or a *Subgraph.
type Item interface{ item() }

// Node is a diagram node. A node written without a shape is a Rect whose
// label is its ID.
type Node struct {
	ID       string
	Shape    Shape
	Label    string
	Comments []string
	Pos      Pos // the ID at its first appearance
}

// Subgraph is `subgraph ID [Title]` … `end`. Without a title, Title is ID.
type Subgraph struct {
	ID       string
	Title    string
	Body     Scope
	Comments []string
	Pos      Pos // the `subgraph` keyword
}

// Edge is one link; a chain a --> b --> c is two edges.
type Edge struct {
	From, To string
	Kind     EdgeKind
	Label    string // the source's port; empty for the default port
	Comments []string
	Pos      Pos // the arrow
}

func (*Node) item()     {}
func (*Subgraph) item() {}

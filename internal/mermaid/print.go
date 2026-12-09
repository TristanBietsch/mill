package mermaid

import (
	"bytes"
	"strings"
)

// Print writes f in the canonical form of spec §7.6: the version line, header
// comments, the header, then each scope's items (nodes and subgraphs in order
// of first appearance) followed by its edges in file order, indented four
// spaces per level. Print(f) parses back to f, and printing that is a no-op.
func Print(f *File) []byte {
	var b bytes.Buffer
	b.WriteString("%% mill: 1\n")
	comments(&b, "", f.Header)
	b.WriteString("flowchart " + string(f.Dir) + "\n")
	scope(&b, 1, &f.Body)
	return b.Bytes()
}

func scope(b *bytes.Buffer, depth int, s *Scope) {
	ind := strings.Repeat("    ", depth)
	for _, it := range s.Items {
		switch it := it.(type) {
		case *Node:
			comments(b, ind, it.Comments)
			b.WriteString(ind + it.ID + shapes[it.Shape][0] + label(it.Label) + shapes[it.Shape][1] + "\n")
		case *Subgraph:
			comments(b, ind, it.Comments)
			b.WriteString(ind + "subgraph " + it.ID + " [" + label(it.Title) + "]\n")
			scope(b, depth+1, &it.Body)
			b.WriteString(ind + "end\n")
		}
	}
	for _, e := range s.Edges {
		comments(b, ind, e.Comments)
		arrow := " --> "
		switch {
		case e.Kind == Dotted:
			arrow = " -.-> "
		case e.Label != "":
			arrow = " -->|" + e.Label + "| "
		}
		b.WriteString(ind + e.From + arrow + e.To + "\n")
	}
	comments(b, ind, s.Trailing)
}

var shapes = map[Shape][2]string{Rect: {"[", "]"}, Rounded: {"(", ")"}, Diamond: {"{", "}"}, Stadium: {"([", "])"}}

// label quotes text that holds brackets or `|`, starts or ends with a space,
// or starts or ends with / \ or - (which Mermaid reads as other shapes).
func label(s string) string {
	if strings.ContainsAny(s, "[](){}|") || strings.Trim(s, " \t/\\-") != s {
		return `"` + s + `"`
	}
	return s
}

func comments(b *bytes.Buffer, ind string, cs []string) {
	for _, c := range cs {
		b.WriteString(ind + "%%" + c + "\n")
	}
}

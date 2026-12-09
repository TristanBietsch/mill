package mermaid

import (
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/errs"
)

// lexer scans one line at a time. Columns are rune offsets + 1.
type lexer struct {
	file string
	ln   int    // 1-based line number
	src  string // the line as written, minus a trailing \r
	r    []rune
	i    int
}

func (l *lexer) reset(ln int, src string) {
	l.ln, l.src, l.r, l.i = ln, src, []rune(src), 0
}

func (l *lexer) peek(k int) rune {
	if l.i+k < len(l.r) {
		return l.r[l.i+k]
	}
	return 0
}

func (l *lexer) eol() bool { return l.i >= len(l.r) }
func (l *lexer) col() int  { return l.i + 1 }

func (l *lexer) skipSpace() {
	for !l.eol() && isSpace(l.r[l.i]) {
		l.i++
	}
}

func (l *lexer) at(code string, col int, format string, args ...any) *errs.Error {
	return errs.New(code, format, args...).At(l.file, l.ln, col).Src(l.src)
}

func (l *lexer) outside(col int, format string, args ...any) *errs.Error {
	return l.at("M2111", col, format, args...).
		WithHelp("v1 reads: flowchart TD|LR, id[ ] id( ) id{ } id([ ]), subgraph … end, -->, -.->, -->|port|, %% comments")
}

// checkChars rejects invalid UTF-8 and control characters on the line.
func (l *lexer) checkChars() *errs.Error {
	col := 1
	for i := 0; i < len(l.src); col++ {
		r, n := utf8.DecodeRuneInString(l.src[i:])
		if r == utf8.RuneError && n <= 1 {
			return l.at("M2110", col, "the line is not valid UTF-8")
		}
		if (r < 0x20 && r != '\t') || r == 0x7f {
			return l.at("M2110", col, "control character %U in the diagram", r)
		}
		i += n
	}
	return nil
}

func isSpace(r rune) bool     { return r == ' ' || r == '\t' }
func isIDStart(r rune) bool   { return r < utf8.RuneSelf && (isLetter(r) || r >= '0' && r <= '9') }
func isIDChar(r rune) bool    { return isIDStart(r) || r == '_' }
func isLetter(r rune) bool    { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
func isArrowChar(r rune) bool { return strings.ContainsRune("-.=<>~", r) }

// word reads [A-Za-z0-9_-]*, for headers and keywords.
func (l *lexer) word() string {
	s := l.i
	for !l.eol() && (isIDChar(l.r[l.i]) || l.r[l.i] == '-') {
		l.i++
	}
	return string(l.r[s:l.i])
}

// reserved IDs (any case), and Mermaid statement keywords: outside v1 when
// they start a statement as Mermaid writes it (`style a fill:#f00`).
var (
	reserved = map[string]bool{"end": true, "graph": true, "flowchart": true, "subgraph": true}
	keywords = map[string]bool{"classDef": true, "class": true, "style": true, "linkStyle": true,
		"click": true, "direction": true, "accTitle": true, "accDescr": true}
)

// id reads a node or subgraph ID: [A-Za-z0-9][A-Za-z0-9_]*(-[A-Za-z0-9_]+)*.
// A dash belongs to the ID only before an ID character, so a-->b is an edge.
func (l *lexer) id() (string, int, *errs.Error) {
	col := l.col()
	if l.eol() || !isIDStart(l.r[l.i]) {
		switch {
		case l.eol():
			return "", col, l.at("M2110", col, "expected a node id")
		case l.r[l.i] == '_':
			return "", col, l.at("M2110", col, "a node id starts with a letter or digit")
		case isArrowChar(l.r[l.i]):
			return "", col, l.at("M2110", col, "an edge needs a node on each side")
		default:
			return "", col, l.at("M2110", col, "expected a node id, found %q", l.r[l.i])
		}
	}
	s := l.i
	for !l.eol() && (isIDChar(l.r[l.i]) || (l.r[l.i] == '-' && isIDChar(l.peek(1)))) {
		l.i++
	}
	id := string(l.r[s:l.i])
	if reserved[strings.ToLower(id)] {
		return "", col, l.at("M2110", col, "%q is reserved and cannot be an id", id)
	}
	return id, col, nil
}

// text reads a label up to close: free text without brackets, `|` or `"`, or
// one "quoted string". open is the column of the opening bracket.
func (l *lexer) text(close rune, open int) (string, *errs.Error) {
	l.skipSpace()
	var s string
	if l.peek(0) == '"' {
		q := l.col()
		l.i++
		start := l.i
		for !l.eol() && l.r[l.i] != '"' {
			l.i++
		}
		if l.eol() {
			return "", l.at("M2110", q, "the quoted label is not closed")
		}
		s = string(l.r[start:l.i])
		if strings.HasPrefix(s, "`") {
			return "", l.outside(q, "markdown strings are not in the v1 subset")
		}
		l.i++
		l.skipSpace()
		if l.eol() {
			return "", l.at("M2110", open, "the shape is not closed: expected %q", close)
		}
		if l.r[l.i] != close {
			return "", l.at("M2110", l.col(), "expected %q after the quoted label", close)
		}
	} else {
		start := l.i
		for ; !l.eol() && l.r[l.i] != close; l.i++ {
			if strings.ContainsRune(`[](){}|"`, l.r[l.i]) {
				return "", l.at("M2110", l.col(), "label text cannot hold %q unquoted", l.r[l.i]).
					WithHelp(`quote the label: id["text with ` + string(l.r[l.i]) + `"]`)
			}
		}
		if l.eol() {
			return "", l.at("M2110", open, "the shape is not closed: expected %q", close)
		}
		// Mermaid reads /] \] and -) as other shapes' closers.
		if last := l.peek(-1); l.i > start && ((close == ']' && (last == '/' || last == '\\')) || (close == ')' && last == '-')) {
			return "", l.at("M2110", l.col()-1, "label text cannot end with %q unquoted", last).
				WithHelp(`quote the label: id["text"]`)
		}
		s = trim(string(l.r[start:l.i]))
	}
	l.i++ // close
	if trim(s) == "" {
		return "", l.at("M2110", open, "empty label")
	}
	return s, nil
}

func trim(s string) string { return strings.Trim(s, " \t") }

// shape reads the shape after an ID, if any. ok is false when none follows.
func (l *lexer) shape() (sh Shape, label string, ok bool, err *errs.Error) {
	col := l.col()
	switch l.peek(0) {
	case '[':
		switch l.peek(1) {
		case '[':
			return 0, "", false, l.outside(col, "the subroutine shape [[ ]] is not in the v1 subset")
		case '(':
			return 0, "", false, l.outside(col, "the cylinder shape [( )] is not in the v1 subset")
		case '/', '\\':
			return 0, "", false, l.outside(col, "the %c shape is not in the v1 subset", l.peek(1))
		}
		l.i++
		label, err = l.text(']', col)
		return Rect, label, true, err
	case '(':
		switch l.peek(1) {
		case '(':
			return 0, "", false, l.outside(col, "the circle shape (( )) is not in the v1 subset")
		case '-':
			return 0, "", false, l.outside(col, "the ellipse shape (- -) is not in the v1 subset")
		case '[':
			l.i += 2
			if label, err = l.text(']', col); err != nil {
				return 0, "", false, err
			}
			if l.peek(0) != ')' {
				return 0, "", false, l.at("M2110", col, "the stadium shape is not closed: expected \"])\"")
			}
			l.i++
			return Stadium, label, true, nil
		}
		l.i++
		label, err = l.text(')', col)
		return Rounded, label, true, err
	case '{':
		if l.peek(1) == '{' {
			return 0, "", false, l.outside(col, "the hexagon shape {{ }} is not in the v1 subset")
		}
		l.i++
		label, err = l.text('}', col)
		return Diamond, label, true, err
	case '>':
		return 0, "", false, l.outside(col, "the asymmetric shape >text] is not in the v1 subset")
	}
	return 0, "", false, nil
}

// arrow reads an edge operator and its label. The caller has checked that an
// arrow-like character is next.
func (l *lexer) arrow() (EdgeKind, string, int, *errs.Error) {
	col := l.col()
	s := l.i
	if c := l.peek(0); c == 'o' || c == 'x' { // o--o, x--x
		l.i++
	}
	for !l.eol() && isArrowChar(l.r[l.i]) {
		l.i++
	}
	op := string(l.r[s:l.i])
	if op != "-->" && op != "-.->" {
		if c := l.peek(0); (c == 'o' || c == 'x') && (isSpace(l.peek(1)) || l.peek(1) == 0) {
			l.i++ // --o, --x
			op = string(l.r[s:l.i])
		}
	}
	switch op {
	case "-->":
		l.skipSpace()
		if l.peek(0) != '|' {
			return Solid, "", col, nil
		}
		bar := l.col()
		l.i++
		start := l.i
		for !l.eol() && l.r[l.i] != '|' {
			if l.r[l.i] == '"' {
				return 0, "", col, l.at("M2110", l.col(), "an edge label cannot hold '\"'")
			}
			l.i++
		}
		if l.eol() {
			return 0, "", col, l.at("M2110", bar, "the edge label is not closed: expected '|'")
		}
		label := trim(string(l.r[start:l.i]))
		l.i++
		if label == "" {
			return 0, "", col, l.at("M2110", bar, "empty edge label")
		}
		return Solid, label, col, nil
	case "-.->":
		l.skipSpace()
		if l.peek(0) == '|' {
			return 0, "", col, l.outside(l.col(), "a dotted edge carries no label: it only orders")
		}
		return Dotted, "", col, nil
	}
	links := 0
	for _, c := range op {
		if strings.ContainsRune("-.=~", c) {
			links++
		}
	}
	if links >= 2 {
		return 0, "", col, l.outside(col, "the link %q is not in the v1 subset; use -->, -.-> or -->|port|", op)
	}
	return 0, "", col, l.at("M2110", col, "malformed arrow %q", op)
}

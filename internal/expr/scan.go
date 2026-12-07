// Package expr implements mill's ${{ }} template language: a CEL-aware
// scanner, the CEL environment, compiled templates and reference extraction.
package expr

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/errs"
)

const (
	codeExpr = "M3101"
	open     = "${{"
	closing  = "}}"
)

// Segment is a literal run or a ${{ }} expression found by Scan.
type Segment struct {
	Lit    string // literal text (when !IsExpr)
	Expr   string // trimmed CEL source (when IsExpr)
	IsExpr bool
	// Offset is the byte offset in the scanned string of the segment's first
	// byte: the leading "${{" for an expression, the first byte of a literal.
	Offset int
}

// Scan splits s into literal and ${{ }} expression segments. A "}}" inside a
// CEL string literal does not close an expression. An unterminated "${{" is an
// M3101 error carrying the offset of the opening "${{".
func Scan(s string) ([]Segment, error) {
	var segs []Segment
	lit := 0
	i := 0
	for {
		j := strings.Index(s[i:], open)
		if j < 0 {
			break
		}
		start := i + j
		end, ok := findClose(s, start+len(open))
		if !ok {
			return nil, posError(s, start, "unterminated ${{ expression (no closing }})")
		}
		if start > lit {
			segs = append(segs, Segment{Lit: s[lit:start], Offset: lit})
		}
		segs = append(segs, Segment{
			Expr:   strings.TrimSpace(s[start+len(open) : end]),
			IsExpr: true,
			Offset: start,
		})
		i = end + len(closing)
		lit = i
	}
	if lit < len(s) {
		segs = append(segs, Segment{Lit: s[lit:], Offset: lit})
	}
	return segs, nil
}

// findClose returns the index of the "}}" closing an expression whose body
// starts at from, skipping CEL string literals (single, double, triple-quoted
// and raw). Outside strings it tracks {} depth, so a "}}" only closes the
// expression at depth 0 (map literals like {"a": {"b": 1}} nest freely).
func findClose(s string, from int) (int, bool) {
	depth := 0
	for i := from; i < len(s); {
		c := s[i]
		switch {
		case c == '"' || c == '\'':
			next, ok := skipString(s, i, from)
			if !ok {
				return 0, false
			}
			i = next
		case c == '{':
			depth++
			i++
		case c == '}' && depth == 0 && i+1 < len(s) && s[i+1] == '}':
			return i, true
		case c == '}':
			if depth > 0 {
				depth--
			}
			i++
		default:
			i++
		}
	}
	return 0, false
}

// skipString returns the index just past the CEL string literal whose opening
// quote is at q. lo is the lowest index the raw-prefix lookbehind may inspect.
func skipString(s string, q, lo int) (int, bool) {
	quote := s[q]
	raw := isRawPrefix(s, q, lo)
	triple := strings.HasPrefix(s[q:], strings.Repeat(string(quote), 3))
	i := q + 1
	if triple {
		i = q + 3
	}
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\' && !raw:
			i += 2
		case triple && c == quote && strings.HasPrefix(s[i:], strings.Repeat(string(quote), 3)):
			return i + 3, true
		case !triple && c == quote:
			return i + 1, true
		case !triple && c == '\n':
			return 0, false
		default:
			i++
		}
	}
	return 0, false
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// isRawPrefix reports whether the quote at q is preceded by an r/R (optionally
// b/B) string prefix, i.e. r"..", br"..".
func isRawPrefix(s string, q, lo int) bool {
	p := q - 1
	if p < lo || (s[p] != 'r' && s[p] != 'R') {
		return false
	}
	p--
	if p >= lo && (s[p] == 'b' || s[p] == 'B') {
		p--
	}
	return p < lo || !isIdentByte(s[p])
}

// lineCol converts a byte offset in s to a 1-based line and column (in runes).
func lineCol(s string, off int) (line, col int) {
	if off > len(s) {
		off = len(s)
	}
	line = 1 + strings.Count(s[:off], "\n")
	col = 1 + utf8.RuneCountInString(s[strings.LastIndex(s[:off], "\n")+1:off])
	return line, col
}

// posError builds an M3101 error for byte offset off in the scanned string s.
// Line and Col are relative to s (the pipeline compiler adds the string's own
// file position); the offset is also stated in the message.
func posError(s string, off int, format string, args ...any) *errs.Error {
	line, col := lineCol(s, off)
	return &errs.Error{
		Code:    codeExpr,
		Message: fmt.Sprintf(format, args...) + fmt.Sprintf(" (offset %d)", off),
		Line:    line,
		Col:     col,
		Source:  s,
	}
}

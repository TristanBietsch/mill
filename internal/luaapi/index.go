package luaapi

import (
	"strconv"
	"strings"

	"github.com/TristanBietsch/mill/internal/pipeline"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// place is where one field of a table constructor is written: its key and
// the start of its value. A string value's position is where its text
// starts, after the opening quote or long bracket, as pipeline.Parse records
// YAML scalars.
type place struct{ key, val pipeline.Pos }

// index maps a value's path ("nodes.greet.with.run", "with.argv[0]") to
// where the returned table constructor writes it. Values the file computes
// (a local table, a loop) have no entry; errors about them point at the
// nearest written ancestor.
type index struct {
	at  map[string]place
	ret pipeline.Pos // the final `return`; zero if there is none
	dup *dupKey      // the first key written twice in one constructor
}

type dupKey struct {
	path string
	pos  pipeline.Pos
}

// buildIndex reads the tokens of src and records the positions of the table
// constructor that the chunk's last top-level `return` returns. It is best
// effort: on a token it cannot follow it stops and keeps what it has; the
// parser reports real syntax errors.
func buildIndex(src []byte, lines []string) *index {
	ix := &index{at: map[string]place{}}
	toks := tokens(src)
	depth, ret := 0, -1
	for i, t := range toks {
		switch t.Type {
		case parse.TFunction, parse.TIf, parse.TDo, parse.TRepeat:
			depth++
		case parse.TEnd, parse.TUntil:
			depth--
		case parse.TReturn:
			if depth == 0 {
				ret = i
			}
		}
	}
	if ret < 0 {
		return ix
	}
	ix.ret = pos(toks[ret])
	if ret+1 < len(toks) && toks[ret+1].Type == '{' {
		w := walker{toks: toks, lines: lines, ix: ix}
		w.table(ret+1, "", 0)
	}
	return ix
}

// tokens scans src to EOF or the first token error.
func tokens(src []byte) []ast.Token {
	sc := parse.NewScanner(strings.NewReader(string(src)), "")
	lx := &parse.Lexer{}
	var out []ast.Token
	for {
		lx.PrevTokenType = lx.Token.Type
		t, err := sc.Scan(lx)
		if err != nil || t.Type == parse.EOF {
			return out
		}
		lx.Token = t
		out = append(out, t)
	}
}

func pos(t ast.Token) pipeline.Pos { return pipeline.Pos{Line: t.Pos.Line, Col: t.Pos.Column} }

type walker struct {
	toks  []ast.Token
	lines []string
	ix    *index
}

func (w *walker) is(i int, typ int) bool { return i < len(w.toks) && w.toks[i].Type == typ }

// table records the fields of the constructor whose `{` is at i and returns
// the index just past its `}`.
func (w *walker) table(i int, path string, depth int) int {
	if depth > maxDepth {
		return len(w.toks)
	}
	i++
	seen := map[string]bool{}
	n := 0
	for i < len(w.toks) && !w.is(i, '}') {
		key, keyAt := "", pipeline.Pos{}
		switch {
		case w.is(i, '[') && w.is(i+1, parse.TString) && w.is(i+2, ']') && w.is(i+3, '='):
			key, keyAt = w.toks[i+1].Str, pos(w.toks[i])
			i += 4
		case w.is(i, '['):
			i = w.skip(i) // a computed key: its value is indexed under no path
			if !w.is(i, '=') {
				return len(w.toks)
			}
			i++
		case w.is(i, parse.TIdent) && w.is(i+1, '='):
			key, keyAt = w.toks[i].Str, pos(w.toks[i])
			i += 2
		default:
			key, keyAt = "["+strconv.Itoa(n)+"]", pos(w.toks[min(i, len(w.toks)-1)])
			n++
		}
		if i >= len(w.toks) {
			return i
		}
		full := ""
		if key != "" {
			full = join(path, key)
			if seen[key] && w.ix.dup == nil {
				w.ix.dup = &dupKey{path: full, pos: keyAt}
			}
			seen[key] = true
			w.ix.at[full] = place{key: keyAt, val: w.valuePos(w.toks[i])}
		}
		if w.is(i, '{') && full != "" {
			i = w.table(i, full, depth+1)
		}
		i = w.skip(i)
		switch {
		case w.is(i, ',') || w.is(i, ';'):
			i++
		case !w.is(i, '}'):
			return len(w.toks) // not a table constructor we can follow
		}
	}
	return i + 1
}

// skip moves past one expression: to the next `,`, `;` or `}` outside any
// bracket or block.
func (w *walker) skip(i int) int {
	depth, block := 0, 0
	for ; i < len(w.toks); i++ {
		switch w.toks[i].Type {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 && block == 0 {
				return i
			}
			depth--
			if depth == 0 && block == 0 && w.toks[i].Type == ']' && w.is(i+1, '=') {
				return i + 1
			}
		case parse.TFunction, parse.TIf, parse.TDo, parse.TRepeat:
			block++
		case parse.TEnd, parse.TUntil:
			block--
		case ',', ';':
			if depth == 0 && block == 0 {
				return i
			}
		}
	}
	return i
}

// valuePos is where a value token's text starts.
func (w *walker) valuePos(t ast.Token) pipeline.Pos {
	p := pos(t)
	if t.Type != parse.TString || p.Line < 1 || p.Line > len(w.lines) {
		return p
	}
	line := w.lines[p.Line-1]
	c := p.Col - 1
	if c < 0 || c >= len(line) {
		return p
	}
	if line[c] != '[' {
		return pipeline.Pos{Line: p.Line, Col: p.Col + 1} // after the quote
	}
	j := c + 1
	for j < len(line) && line[j] == '=' {
		j++
	}
	if j+1 >= len(line) { // a long string that starts with a newline skips it
		return pipeline.Pos{Line: p.Line + 1, Col: 1}
	}
	return pipeline.Pos{Line: p.Line, Col: j + 2}
}

// join adds key to path: "a" + "b" is "a.b", "a" + "[0]" is "a[0]".
func join(path, key string) string {
	switch {
	case path == "":
		return key
	case strings.HasPrefix(key, "["):
		return path + key
	}
	return path + "." + key
}

// near returns the place of path, or of its nearest indexed ancestor, or the
// `return`.
func (ix *index) near(path string) place {
	for p := path; p != ""; p = parent(p) {
		if at, ok := ix.at[p]; ok {
			return at
		}
	}
	return place{key: ix.ret, val: ix.ret}
}

// parent drops the last segment of a path.
func parent(p string) string {
	i := strings.LastIndexAny(p, ".[")
	if i < 0 {
		return ""
	}
	return p[:i]
}

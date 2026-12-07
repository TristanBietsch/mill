package luaapi

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/pipeline"
	lua "github.com/yuin/gopher-lua"
)

const (
	codeLua     = "M2120"
	codeUnknown = "M3001"
	codeMissing = "M3002"
	codeValue   = "M3201"

	topKeys      = "pipeline, nodes"
	pipelineKeys = "description, inputs, outputs, budget"
	nodeKeys     = "uses, with, model, mode, concurrency, when, on_error, io, retry, timeout"
	inputKeys    = "type, description, default"
	retryKeys    = "max, backoff, on"
	budgetKeys   = "max_tokens"

	maxRetries = 20             // largest retry.max
	maxTimeout = 24 * time.Hour // largest timeout
	maxDepth   = 64             // deepest table nesting
	maxValues  = 100_000        // most values the result may hold, counting each use of a shared table
	maxSource  = 1 << 20        // largest spec file
)

// Spec is a loaded node spec file: the `pipeline` settings and one Node per
// entry in `nodes`. Inputs, Outputs and Nodes are in the order the file
// writes them; entries the file computes come after, by name.
type Spec struct {
	Path        string
	Description string
	Inputs      []pipeline.InputDecl
	Outputs     []pipeline.OutputSpec
	Budget      budget.Limits // zero when `budget` is absent
	Nodes       []Node
}

// Node is one node's spec (§7.3). With is a plain tree (map[string]any,
// []any, string, int64, float64, bool); WithPos maps a path in it ("run",
// "env.HOME", "argv[0]") to where its text starts. Positions of values the
// file computes are those of the nearest written ancestor.
type Node struct {
	ID, Uses, Model, IO string
	With                map[string]any
	WithPos             map[string]pipeline.Pos
	Mode                string // "", "batch" or "each"
	Concurrency         int    // 0 when unset
	When                string
	OnError             string        // "", "fail" or "continue"
	Retry               *retry.Policy // nil when `retry` is absent
	Timeout             time.Duration // 0 when `timeout` is absent

	Pos, UsesPos, WhenPos, ConcurrencyPos pipeline.Pos
}

// Load runs the spec file src in the data-only sandbox with DefaultLimits and
// checks what it returns. path names the file in diagnostics. Every error is
// an *errs.Error with file, line, column and source line.
func Load(ctx context.Context, path string, src []byte) (*Spec, error) {
	return load(ctx, path, src, DefaultLimits)
}

func load(ctx context.Context, path string, src []byte, lim Limits) (*Spec, error) {
	l := &loader{path: path, lines: strings.Split(string(src), "\n")}
	if len(src) > maxSource {
		return nil, l.errAt(codeLua, "the spec file is larger than 1 MiB", pipeline.Pos{Line: 1, Col: 1}, "")
	}
	v, n, f := run(ctx, path, src, lim)
	if f != nil {
		if f.line < 1 || f.line > len(l.lines) {
			p := l.lastPos()
			f.line, f.col = p.Line, p.Col
		}
		col := f.col
		// The parser gives the column of a token's last byte; point at its first.
		if src, n := l.src(f.line), len(f.tok); n > 0 && col >= n && col <= len(src) && src[col-n:col] == f.tok {
			col -= n - 1
		}
		if col == 0 {
			col = l.firstCol(f.line)
		}
		return nil, l.errAt(codeLua, f.msg, pipeline.Pos{Line: f.line, Col: col}, "")
	}
	// Indexed only once the file compiled and ran, so its size and nesting are bounded.
	l.ix = buildIndex(src, l.lines)
	switch {
	case n == 0 || v == lua.LNil:
		return nil, l.errAt(codeLua, "the spec file returns nothing", l.lastPos(),
			"end it with: return { pipeline = { … }, nodes = { … } }")
	case n > 1:
		return nil, l.errAt(codeLua, "the spec file returns "+strconv.Itoa(n)+" values, not one table", l.ix.ret, "")
	}
	if l.ix.dup != nil {
		return nil, l.errAt(codeLua, "key "+strconv.Quote(last(l.ix.dup.path))+" is written twice in this table",
			l.ix.dup.pos, "Lua keeps only the last one; remove the other")
	}
	tree, err := l.convert(v, "", 0, map[*lua.LTable]bool{})
	if err != nil {
		return nil, err
	}
	top, ok := tree.(map[string]any)
	if !ok {
		return nil, l.errAt(codeLua, "the spec file must return a table with pipeline and nodes, not a "+kind(tree),
			l.ix.ret, "")
	}
	s := &Spec{Path: path}
	for _, k := range l.keys(top, "") {
		switch k {
		case "pipeline":
			err = l.pipeline(s, top[k])
		case "nodes":
			err = l.nodes(s, top[k])
		default:
			err = l.unknown(k, topKeys)
		}
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

type loader struct {
	path   string
	lines  []string
	ix     *index
	values int // converted so far
}

func (l *loader) errAt(code, msg string, p pipeline.Pos, help string) *errs.Error {
	return errs.New(code, "%s", msg).At(l.path, p.Line, p.Col).Src(l.src(p.Line)).WithHelp(help)
}

func (l *loader) src(line int) string {
	if line < 1 || line > len(l.lines) {
		return ""
	}
	return strings.TrimRight(l.lines[line-1], "\r")
}

// firstCol is the column of the first non-blank byte of line, or 1.
func (l *loader) firstCol(line int) int {
	s := l.src(line)
	if s == "" {
		return 0
	}
	return len(s) - len(strings.TrimLeft(s, " \t")) + 1
}

// lastPos is the start of the last non-blank line.
func (l *loader) lastPos() pipeline.Pos {
	for i := len(l.lines); i > 0; i-- {
		if strings.TrimSpace(l.lines[i-1]) != "" {
			return pipeline.Pos{Line: i, Col: l.firstCol(i)}
		}
	}
	return pipeline.Pos{Line: 1, Col: 1}
}

func (l *loader) valPos(path string) pipeline.Pos { return l.ix.near(path).val }

// unknown is an M3001 at the key of path.
func (l *loader) unknown(path, allowed string) error {
	k := last(path)
	help := "allowed here: " + allowed
	if k == "in" || k == "needs" || k == "edges" {
		help = "the diagram (.mmd) holds every edge; draw it there"
	}
	e := l.errAt(codeUnknown, "unknown key "+strconv.Quote(k), l.ix.near(path).key, help)
	if at, ok := l.ix.at[path]; ok {
		span := len(k)
		if src := l.src(at.key.Line); at.key.Col >= 1 && at.key.Col <= len(src) && src[at.key.Col-1] == '[' {
			span += 4 // ["key"]
		}
		e = e.WithSpan(span)
	}
	return e
}

// value is an M3201 at the value of path. A message over 99 characters is
// cut there and given whole in the help, as pipeline.Parse does.
func (l *loader) value(path, msg, detail string) error {
	help := ""
	if detail != "" {
		full := msg + ": " + detail
		msg = full
		if utf8.RuneCountInString(msg) > 99 {
			msg = strings.TrimRight(string([]rune(msg)[:99]), " .,:;(")
			help = full
		}
	}
	return l.errAt(codeValue, msg, l.valPos(path), help)
}

// convert turns a Lua value into a plain Go tree, refusing anything that is
// not data.
func (l *loader) convert(v lua.LValue, path string, depth int, open map[*lua.LTable]bool) (any, error) {
	name := path
	if name == "" {
		name = "the returned value"
	}
	bad := func(msg string) error { return l.errAt(codeLua, msg, l.valPos(path), "") }
	if l.values++; l.values > maxValues {
		return nil, bad("the result holds more than " + strconv.Itoa(maxValues) + " values")
	}
	switch v := v.(type) {
	case lua.LBool:
		return bool(v), nil
	case lua.LString:
		if !utf8.ValidString(string(v)) {
			return nil, bad("`" + name + "` is not valid UTF-8 text")
		}
		return string(v), nil
	case lua.LNumber:
		f := float64(v)
		switch {
		case math.IsNaN(f) || math.IsInf(f, 0):
			return nil, bad("`" + name + "` is not a finite number")
		case f == math.Trunc(f) && math.Abs(f) <= 1<<53:
			return int64(f), nil
		}
		return f, nil
	case *lua.LTable:
		if depth >= maxDepth {
			return nil, bad("`" + name + "` is nested deeper than " + strconv.Itoa(maxDepth) + " tables")
		}
		if open[v] {
			return nil, bad("`" + name + "` contains itself")
		}
		open[v] = true
		defer delete(open, v)
		return l.table(v, path, name, depth, open)
	}
	return nil, bad("`" + name + "` is a " + v.Type().String() +
		"; a spec file returns only strings, numbers, booleans and tables")
}

// table converts a list (keys 1..n) to []any and a table with text keys to
// map[string]any. An empty table is an empty map.
func (l *loader) table(t *lua.LTable, path, name string, depth int, open map[*lua.LTable]bool) (any, error) {
	var strs []string
	nums, other := 0, false
	t.ForEach(func(k, _ lua.LValue) {
		switch k := k.(type) {
		case lua.LString:
			strs = append(strs, string(k))
		case lua.LNumber:
			nums++
		default:
			other = true
		}
	})
	l.order(strs, path) // ForEach follows a Go map: sort, so the first error is always the same
	bad := func(msg string) error { return l.errAt(codeLua, msg, l.valPos(path), "") }
	switch {
	case other:
		return nil, bad("`" + name + "` has a key that is not text")
	case nums > 0 && len(strs) > 0:
		return nil, bad("`" + name + "` mixes list items and named keys")
	case nums > 0:
		if t.MaxN() != nums {
			return nil, bad("`" + name + "` is a list with gaps; it needs items 1 to n")
		}
		out := make([]any, 0, nums)
		for i := 1; i <= nums; i++ {
			c, err := l.convert(t.RawGetInt(i), join(path, "["+strconv.Itoa(i-1)+"]"), depth+1, open)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	}
	out := make(map[string]any, len(strs))
	for _, k := range strs {
		if !utf8.ValidString(k) {
			return nil, bad("`" + name + "` has a key that is not valid UTF-8 text")
		}
		c, err := l.convert(t.RawGetString(k), join(path, k), depth+1, open)
		if err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, nil
}

// keys returns m's keys in the order the file writes them; computed keys
// come last, by name.
func (l *loader) keys(m map[string]any, path string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	l.order(ks, path)
	return ks
}

// order sorts the keys ks of the table at path as keys does.
func (l *loader) order(ks []string, path string) {
	slices.SortFunc(ks, func(a, b string) int {
		pa, oka := l.ix.at[join(path, a)]
		pb, okb := l.ix.at[join(path, b)]
		switch {
		case oka && okb && pa.key != pb.key:
			if pa.key.Line != pb.key.Line {
				return pa.key.Line - pb.key.Line
			}
			return pa.key.Col - pb.key.Col
		case oka != okb:
			if oka {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
}

// mapAt reads v as a table with named keys. An empty list is an empty table.
func (l *loader) mapAt(v any, path, what string) (map[string]any, error) {
	switch v := v.(type) {
	case map[string]any:
		return v, nil
	case []any:
		if len(v) == 0 {
			return map[string]any{}, nil
		}
	}
	return nil, l.value(path, "`"+what+"` must be a table of named keys, not a "+kind(v), "")
}

func (l *loader) text(v any, path, what string) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", l.value(path, "`"+what+"` must be text, not a "+kind(v), "")
	}
	return s, nil
}

func (l *loader) pipeline(s *Spec, v any) error {
	m, err := l.mapAt(v, "pipeline", "pipeline")
	if err != nil {
		return err
	}
	for _, k := range l.keys(m, "pipeline") {
		p := join("pipeline", k)
		switch k {
		case "description":
			s.Description, err = l.text(m[k], p, "description")
		case "inputs":
			err = l.inputs(s, m[k])
		case "outputs":
			err = l.outputs(s, m[k])
		case "budget":
			s.Budget, err = l.budget(m[k])
		default:
			err = l.unknown(p, pipelineKeys)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (l *loader) inputs(s *Spec, v any) error {
	const path = "pipeline.inputs"
	m, err := l.mapAt(v, path, "inputs")
	if err != nil {
		return err
	}
	for _, name := range l.keys(m, path) {
		ip := join(path, name)
		d := pipeline.InputDecl{Name: name, Pos: l.ix.near(ip).key}
		fields, err := l.mapAt(m[name], ip, "input "+name)
		if err != nil {
			return err
		}
		for _, k := range l.keys(fields, ip) {
			fp := join(ip, k)
			switch k {
			case "type":
				d.Type, err = l.text(fields[k], fp, "type")
			case "description":
				d.Description, err = l.text(fields[k], fp, "description")
			case "default":
				d.Default, d.HasDefault = fields[k], true
			default:
				err = l.unknown(fp, inputKeys)
			}
			if err != nil {
				return err
			}
		}
		s.Inputs = append(s.Inputs, d)
	}
	return nil
}

func (l *loader) outputs(s *Spec, v any) error {
	const path = "pipeline.outputs"
	m, err := l.mapAt(v, path, "outputs")
	if err != nil {
		return err
	}
	for _, name := range l.keys(m, path) {
		op := join(path, name)
		e, ok := m[name].(string)
		if !ok {
			return l.value(op, "output "+strconv.Quote(name)+" must be an expression string, not a "+kind(m[name]), "")
		}
		s.Outputs = append(s.Outputs, pipeline.OutputSpec{Name: name, Expr: e, Pos: l.valPos(op)})
	}
	return nil
}

// budget reads `budget`. This version has one limit.
func (l *loader) budget(v any) (budget.Limits, error) {
	const path = "pipeline.budget"
	var b budget.Limits
	m, err := l.mapAt(v, path, "budget")
	if err != nil {
		return b, err
	}
	for _, k := range l.keys(m, path) {
		p := join(path, k)
		if k != "max_tokens" {
			return b, l.unknown(p, budgetKeys)
		}
		const msg = "`budget.max_tokens` must be a whole number above 0, or text such as 500k or 2m"
		switch t := m[k].(type) {
		case int64:
			if t < 1 {
				return b, l.value(p, msg, "")
			}
			b.MaxTokens = t
		case string:
			c, err := budget.ParseCount(t)
			if err != nil {
				return b, l.value(p, "`budget.max_tokens` is not valid", err.Error())
			}
			b.MaxTokens = c
		default:
			return b, l.value(p, msg, "")
		}
	}
	return b, nil
}

func (l *loader) nodes(s *Spec, v any) error {
	m, err := l.mapAt(v, "nodes", "nodes")
	if err != nil {
		return err
	}
	for _, id := range l.keys(m, "nodes") {
		n, err := l.node(id, m[id])
		if err != nil {
			return err
		}
		s.Nodes = append(s.Nodes, n)
	}
	return nil
}

func (l *loader) node(id string, v any) (Node, error) {
	path := join("nodes", id)
	n := Node{ID: id, Pos: l.ix.near(path).key, With: map[string]any{}, WithPos: map[string]pipeline.Pos{}}
	m, err := l.mapAt(v, path, "node "+id)
	if err != nil {
		return n, err
	}
	for _, k := range l.keys(m, path) {
		p, val := join(path, k), m[k]
		switch k {
		case "uses":
			n.UsesPos = l.valPos(p)
			n.Uses, err = l.text(val, p, "uses")
		case "model":
			n.Model, err = l.text(val, p, "model")
		case "io":
			n.IO, err = l.text(val, p, "io")
		case "with":
			n.With, err = l.mapAt(val, p, "with")
			l.withPos(n.WithPos, p, n.With, "")
		case "mode":
			if n.Mode, err = l.text(val, p, "mode"); err == nil && n.Mode != pipeline.ModeBatch && n.Mode != pipeline.ModeEach {
				err = l.value(p, "`mode` must be batch or each, not "+strconv.Quote(n.Mode), "")
			}
		case "concurrency":
			n.ConcurrencyPos = l.valPos(p)
			c, isInt := val.(int64)
			if !isInt || c < 1 || c > 1024 {
				err = l.value(p, "`concurrency` must be a whole number from 1 to 1024", "")
			}
			n.Concurrency = int(c)
		case "when":
			n.WhenPos = l.valPos(p)
			n.When, err = l.text(val, p, "when")
		case "on_error":
			if n.OnError, err = l.text(val, p, "on_error"); err == nil &&
				n.OnError != pipeline.OnErrorFail && n.OnError != pipeline.OnErrorContinue {
				err = l.value(p, "`on_error` must be fail or continue, not "+strconv.Quote(n.OnError), "")
			}
		case "retry":
			n.Retry, err = l.retry(val, p)
		case "timeout":
			n.Timeout, err = l.timeout(val, p)
		default:
			err = l.unknown(p, nodeKeys)
		}
		if err != nil {
			return n, err
		}
	}
	if n.Uses == "" {
		return n, l.errAt(codeMissing, "node "+strconv.Quote(id)+` is missing required key "uses"`, n.Pos,
			`add uses = "sh", "agent" or "stdout"`)
	}
	return n, nil
}

// withPos records the position of every value under `with`, keyed by its
// path inside `with`.
func (l *loader) withPos(out map[string]pipeline.Pos, base string, v any, rel string) {
	switch v := v.(type) {
	case map[string]any:
		for k, c := range v {
			r := join(rel, k)
			out[r] = l.valPos(join(base, r))
			l.withPos(out, base, c, r)
		}
	case []any:
		for i, c := range v {
			r := join(rel, "["+strconv.Itoa(i)+"]")
			out[r] = l.valPos(join(base, r))
			l.withPos(out, base, c, r)
		}
	}
}

// timeout reads a Go duration above zero and at most 24h.
func (l *loader) timeout(v any, path string) (time.Duration, error) {
	const msg = "`timeout` must be a duration above 0 and up to 24h, such as 30s or 2h"
	s, ok := v.(string)
	if !ok {
		return 0, l.value(path, msg, "")
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || d > maxTimeout {
		return 0, l.value(path, msg+", not "+strconv.Quote(s), "")
	}
	return d, nil
}

// retry reads an explicit retry policy; keys left out take the default
// policy's values, except Default, which stays false.
func (l *loader) retry(v any, path string) (*retry.Policy, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, l.value(path, "`retry` must be a table with "+retryKeys, "")
	}
	def := retry.DefaultPolicy()
	p := retry.Policy{Max: 2, Backoff: def.Backoff, On: def.On}
	for _, k := range l.keys(m, path) {
		kp, val := join(path, k), m[k]
		switch k {
		case "max":
			i, ok := val.(int64)
			if !ok || i < 0 || i > maxRetries {
				return nil, l.value(kp, "`retry.max` must be a whole number from 0 to "+strconv.Itoa(maxRetries), "")
			}
			p.Max = int(i)
		case "backoff":
			s, ok := val.(string)
			if !ok {
				return nil, l.value(kp, "`retry.backoff` must be text such as \"exp(2s, x2, max 5m)\"", "")
			}
			b, err := retry.ParseBackoff(s)
			if err != nil {
				return nil, l.value(kp, "`retry.backoff` is not valid", err.Error())
			}
			p.Backoff = b
		case "on":
			on, err := l.matchers(val, kp)
			if err != nil {
				return nil, err
			}
			if len(on) > 0 {
				p.On = on
			}
		default:
			return nil, l.unknown(kp, retryKeys)
		}
	}
	return &p, nil
}

// matchers reads `retry.on`: one matcher or a list of them. An empty list
// or string gives none, which means the default matchers.
func (l *loader) matchers(v any, path string) ([]retry.Matcher, error) {
	var items []any
	switch v := v.(type) {
	case string:
		if v == "" {
			return nil, nil
		}
		items = []any{v}
	case []any:
		items = v
	case map[string]any:
		if len(v) == 0 {
			return nil, nil
		}
		return nil, l.value(path, "`retry.on` must be a matcher or a list of matchers such as class:transient", "")
	default:
		return nil, l.value(path, "`retry.on` must be a matcher or a list of matchers such as class:transient", "")
	}
	var out []retry.Matcher
	for i, it := range items {
		ip := join(path, "["+strconv.Itoa(i)+"]")
		s, ok := it.(string)
		if !ok {
			return nil, l.value(ip, "`retry.on` entries must be text such as exit:7 or class:transient", "")
		}
		m, err := retry.ParseMatcher(s)
		if err != nil {
			return nil, l.value(ip, "`retry.on` entry is not valid", err.Error())
		}
		out = append(out, m)
	}
	return out, nil
}

func kind(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case int64, float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "list"
	}
	return "table"
}

// last is the last segment of a path.
func last(p string) string {
	i := strings.LastIndexAny(p, ".[")
	if i >= 0 && p[i] == '.' {
		return p[i+1:]
	}
	return p[max(i, 0):]
}

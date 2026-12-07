package pipeline

import (
	"crypto/sha256"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
	"go.yaml.in/yaml/v4"
)

const (
	codeYAML    = "M2101"
	codeUnknown = "M3001"
	codeMissing = "M3002"
	codeName    = "M1210"

	tagNull  = "!!null"
	tagBool  = "!!bool"
	tagInt   = "!!int"
	tagFloat = "!!float"
)

// kebab matches a pipeline id: lowercase letters and digits joined by single dashes.
var kebab = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const (
	topKeys    = "mill, name, description, inputs, nodes, outputs, budget"
	nodeKeys   = "uses, with, in, needs, mode, concurrency, when, on_error, io, retry, timeout"
	inputKeys  = "type, description, default"
	retryKeys  = "max, backoff, on"
	budgetKeys = "max_tokens"
)

// Parse reads the M0 pipeline subset from src. path is used in diagnostics
// and the bundle hash. Nodes, inputs and outputs keep file order; every
// diagnostic is an *errs.Error carrying file, line, column and source line.
func Parse(path string, src []byte) (*Spec, error) {
	s := &Spec{
		Path:  path,
		lines: strings.Split(string(src), "\n"),
		src:   sha256.Sum256(src),
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, s.yamlErr(err)
	}
	if len(doc.Content) == 0 {
		return nil, s.errAt(codeYAML, "empty pipeline file", 0, 0, "start with mill: 1")
	}
	root := resolve(doc.Content[0])
	pairs, err := s.pairs(root, "the pipeline file")
	if err != nil {
		return nil, err
	}
	var haveMill, haveName, haveNodes bool
	for _, p := range pairs {
		v := resolve(p.val)
		switch p.key.Value {
		case "mill":
			haveMill = true
			if err := s.parseMill(v); err != nil {
				return nil, err
			}
		case "name":
			haveName = true
			if s.Name, err = s.text(v, "name"); err != nil {
				return nil, err
			}
			if !kebab.MatchString(s.Name) {
				return nil, s.errAt(codeName, "pipeline name "+strconv.Quote(s.Name)+" must be lowercase kebab-case",
					v.Line, v.Column, "use lowercase letters, digits and dashes, e.g. issue-to-pr")
			}
		case "description":
			if s.Description, err = s.text(v, "description"); err != nil {
				return nil, err
			}
		case "inputs":
			if err := s.parseInputs(v); err != nil {
				return nil, err
			}
		case "nodes":
			haveNodes = true
			if err := s.parseNodes(v); err != nil {
				return nil, err
			}
		case "outputs":
			if err := s.parseOutputs(v); err != nil {
				return nil, err
			}
		case "budget":
			if err := s.parseBudget(v); err != nil {
				return nil, err
			}
		default:
			return nil, s.unknownKey(p.key, topKeys)
		}
	}
	if !haveMill {
		return nil, s.errAt(codeMissing, `missing required key "mill"`, 0, 0, "start the file with mill: 1")
	}
	if !haveName {
		return nil, s.errAt(codeMissing, `missing required key "name"`, 1, 1, "add: name: <kebab-case-id>")
	}
	if !haveNodes {
		return nil, s.errAt(codeMissing, `missing required key "nodes"`, 0, 0, "add a nodes: mapping of node id to definition")
	}
	return s, nil
}

type pair struct{ key, val *yaml.Node }

func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == tagNull }

func nodePos(n *yaml.Node) Pos { return Pos{Line: n.Line, Col: n.Column} }

// pairs returns the key/value pairs of mapping n in file order, rejecting
// non-scalar keys and duplicate keys.
func (s *Spec) pairs(n *yaml.Node, what string) ([]pair, error) {
	if n.Kind != yaml.MappingNode {
		return nil, s.errAt(codeYAML, what+" must be a mapping", n.Line, n.Column, "")
	}
	seen := map[string]bool{}
	out := make([]pair, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := resolve(n.Content[i])
		if k.Kind != yaml.ScalarNode {
			return nil, s.errAt(codeYAML, "mapping keys must be plain text", k.Line, k.Column, "")
		}
		if seen[k.Value] {
			return nil, s.errAt(codeYAML, "duplicate key "+strconv.Quote(k.Value), k.Line, k.Column, "")
		}
		seen[k.Value] = true
		out = append(out, pair{k, n.Content[i+1]})
	}
	return out, nil
}

func (s *Spec) unknownKey(k *yaml.Node, allowed string) *errs.Error {
	return s.errAt(codeUnknown, "unknown key "+strconv.Quote(k.Value), k.Line, k.Column,
		"allowed here: "+allowed).WithSpan(len(k.Value))
}

// text returns the string value of scalar n (empty for null).
func (s *Spec) text(n *yaml.Node, what string) (string, error) {
	if n.Kind != yaml.ScalarNode {
		return "", s.errAt(codeYAML, "`"+what+"` must be a text value", n.Line, n.Column, "")
	}
	if n.Tag == tagNull {
		return "", nil
	}
	return n.Value, nil
}

func (s *Spec) parseMill(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || n.Tag != tagInt || n.Value != "1" {
		v := n.Value
		if n.Kind != yaml.ScalarNode {
			v = "(not a number)"
		}
		return s.errAt(codeUnknown, "unsupported mill version "+v, n.Line, n.Column, "set mill: 1")
	}
	s.Mill = 1
	return nil
}

func (s *Spec) parseInputs(n *yaml.Node) error {
	if n.Tag == tagNull && n.Kind == yaml.ScalarNode {
		return nil
	}
	ps, err := s.pairs(n, "`inputs`")
	if err != nil {
		return err
	}
	for _, p := range ps {
		d := InputDecl{Name: p.key.Value, Pos: nodePos(p.key)}
		v := resolve(p.val)
		if isNull(v) {
			s.Inputs = append(s.Inputs, d)
			continue
		}
		fields, err := s.pairs(v, "input "+strconv.Quote(d.Name))
		if err != nil {
			return err
		}
		for _, f := range fields {
			fv := resolve(f.val)
			switch f.key.Value {
			case "type":
				d.Type, err = s.text(fv, "type")
			case "description":
				d.Description, err = s.text(fv, "description")
			case "default":
				d.HasDefault = true
				d.Default, err = s.tree(fv, "", map[string]Pos{})
			default:
				return s.unknownKey(f.key, inputKeys)
			}
			if err != nil {
				return err
			}
		}
		s.Inputs = append(s.Inputs, d)
	}
	return nil
}

func (s *Spec) parseNodes(n *yaml.Node) error {
	var ps []pair
	if !isNull(n) {
		var err error
		if ps, err = s.pairs(n, "`nodes`"); err != nil {
			return err
		}
	}
	if len(ps) == 0 {
		return s.errAt(codeMissing, "`nodes` must declare at least one node", n.Line, n.Column, "add a node with uses: sh")
	}
	for _, p := range ps {
		ns, err := s.parseNode(p)
		if err != nil {
			return err
		}
		s.Nodes = append(s.Nodes, ns)
	}
	return nil
}

// nodeID matches a node id. A dot is refused because `in: node.port` and
// expressions split on it.
var nodeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (s *Spec) parseNode(p pair) (NodeSpec, error) {
	ns := NodeSpec{ID: p.key.Value, Pos: nodePos(p.key), WithPos: map[string]Pos{}}
	if !nodeID.MatchString(ns.ID) {
		return ns, s.errAt(codeName, "node id "+strconv.Quote(ns.ID)+" may only have letters, digits, - and _",
			ns.Pos.Line, ns.Pos.Col, "rename the node, for example "+strconv.Quote(suggestID(ns.ID)))
	}
	v := resolve(p.val)
	var fields []pair
	if !isNull(v) {
		var err error
		if fields, err = s.pairs(v, "node "+strconv.Quote(ns.ID)); err != nil {
			return ns, err
		}
	}
	for _, f := range fields {
		fv := resolve(f.val)
		var err error
		switch f.key.Value {
		case "uses":
			ns.usesPos = leafPos(fv, s.lines)
			ns.Uses, err = s.text(fv, "uses")
		case "io":
			ns.IO, err = s.text(fv, "io")
		case "with":
			err = s.parseWith(&ns, fv)
		case "in":
			ns.In, ns.inPos, err = s.idList(fv, "in")
		case "needs":
			ns.Needs, ns.needsPos, err = s.idList(fv, "needs")
		case "mode":
			if ns.Mode, err = s.text(fv, "mode"); err == nil && ns.Mode != ModeBatch && ns.Mode != ModeEach {
				err = s.errAt(codeValue, "`mode` must be batch or each, not "+strconv.Quote(ns.Mode), fv.Line, fv.Column, "")
			}
		case "concurrency":
			ns.concurrencyPos = leafPos(fv, s.lines)
			var v any
			if v, err = s.tree(fv, "", map[string]Pos{}); err == nil {
				n, isInt := v.(int64)
				if !isInt || n < 1 || n > 1024 {
					err = s.errAt(codeValue, "`concurrency` must be a whole number from 1 to 1024", fv.Line, fv.Column, "")
				}
				ns.Concurrency = int(n)
			}
		case "when":
			ns.whenPos = leafPos(fv, s.lines)
			ns.When, err = s.text(fv, "when")
		case "on_error":
			if ns.OnError, err = s.text(fv, "on_error"); err == nil &&
				ns.OnError != OnErrorFail && ns.OnError != OnErrorContinue {
				err = s.errAt(codeValue, "`on_error` must be fail or continue, not "+strconv.Quote(ns.OnError), fv.Line, fv.Column, "")
			}
		case "retry":
			ns.Retry, err = s.parseRetry(fv)
		case "timeout":
			ns.Timeout, err = s.parseTimeout(fv)
		default:
			return ns, s.unknownKey(f.key, nodeKeys)
		}
		if err != nil {
			return ns, err
		}
	}
	if ns.Uses == "" {
		return ns, s.errAt(codeMissing, "node "+strconv.Quote(ns.ID)+` is missing required key "uses"`,
			ns.Pos.Line, ns.Pos.Col, "add uses: sh, agent or stdout")
	}
	return ns, nil
}

func (s *Spec) parseWith(ns *NodeSpec, n *yaml.Node) error {
	ns.With = map[string]any{}
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return s.errAt(codeYAML, "`with` must be a mapping", n.Line, n.Column, "")
	}
	t, err := s.tree(n, "", ns.WithPos)
	if err != nil {
		return err
	}
	ns.With = t.(map[string]any)
	return nil
}

// idList reads a node id or a list of node ids, with the position of each.
// A null value gives nil; an empty list gives an empty, non-nil slice.
func (s *Spec) idList(n *yaml.Node, key string) ([]string, []Pos, error) {
	bad := func() error {
		return s.errAt(codeYAML, "`"+key+"` must be a node id or a list of node ids", n.Line, n.Column, "")
	}
	switch {
	case isNull(n):
		return nil, nil, nil
	case n.Kind == yaml.ScalarNode:
		return []string{n.Value}, []Pos{leafPos(n, s.lines)}, nil
	case n.Kind == yaml.SequenceNode:
		ids, pos := []string{}, []Pos{}
		for _, c := range n.Content {
			c = resolve(c)
			if c.Kind != yaml.ScalarNode {
				return nil, nil, bad()
			}
			ids = append(ids, c.Value)
			pos = append(pos, leafPos(c, s.lines))
		}
		return ids, pos, nil
	}
	return nil, nil, bad()
}

func (s *Spec) parseOutputs(n *yaml.Node) error {
	if isNull(n) {
		return nil
	}
	ps, err := s.pairs(n, "`outputs`")
	if err != nil {
		return err
	}
	for _, p := range ps {
		v := resolve(p.val)
		if v.Kind != yaml.ScalarNode {
			return s.errAt(codeYAML, "output "+strconv.Quote(p.key.Value)+" must be an expression string",
				v.Line, v.Column, "")
		}
		s.Outputs = append(s.Outputs, OutputSpec{Name: p.key.Value, Expr: v.Value, Pos: leafPos(v, s.lines)})
	}
	return nil
}

// tree converts a YAML value to plain Go (map[string]any, []any, string,
// int64, float64, bool, nil) and records, for every nested value, the file
// position of its text in wp under its path.
func (s *Spec) tree(n *yaml.Node, path string, wp map[string]Pos) (any, error) {
	n = resolve(n)
	if path != "" {
		wp[path] = leafPos(n, s.lines)
	}
	switch n.Kind {
	case yaml.MappingNode:
		ps, err := s.pairs(n, "this mapping")
		if err != nil {
			return nil, err
		}
		m := make(map[string]any, len(ps))
		for _, p := range ps {
			v, err := s.tree(p.val, joinPath(path, p.key.Value), wp)
			if err != nil {
				return nil, err
			}
			m[p.key.Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		l := make([]any, 0, len(n.Content))
		for i, c := range n.Content {
			v, err := s.tree(c, path+"["+strconv.Itoa(i)+"]", wp)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		return l, nil
	case yaml.ScalarNode:
		return s.scalar(n)
	default:
		return nil, s.errAt(codeYAML, "unsupported YAML value", n.Line, n.Column, "")
	}
}

// scalar decodes a scalar by its resolved tag: whole numbers become int64,
// fractional ones float64; anything unrecognised stays text.
func (s *Spec) scalar(n *yaml.Node) (any, error) {
	var err error
	switch n.Tag {
	case tagNull:
		return nil, nil
	case tagBool:
		var b bool
		err = n.Decode(&b)
		return b, s.numErr(err, n)
	case tagInt:
		var i int64
		err = n.Decode(&i)
		return i, s.numErr(err, n)
	case tagFloat:
		var f float64
		err = n.Decode(&f)
		return f, s.numErr(err, n)
	default:
		return n.Value, nil
	}
}

func (s *Spec) numErr(err error, n *yaml.Node) error {
	if err == nil {
		return nil
	}
	return s.errAt(codeYAML, "cannot read "+strconv.Quote(n.Value)+" as a "+strings.TrimPrefix(n.Tag, "!!"),
		n.Line, n.Column, "")
}

func joinPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

// leafPos is where the text of scalar n starts in the file: after the
// opening quote of a quoted scalar, on the first content line (at the
// content's indentation) of a block scalar.
func leafPos(n *yaml.Node, lines []string) Pos {
	switch {
	case n.Kind == yaml.ScalarNode && n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		line := n.Line + 1
		for i := line; i <= len(lines); i++ {
			if t := strings.TrimLeft(lines[i-1], " "); strings.TrimSpace(t) != "" {
				return Pos{Line: line, Col: len(lines[i-1]) - len(t) + 1}
			}
		}
		return Pos{Line: line, Col: 1}
	case n.Kind == yaml.ScalarNode && n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0:
		return Pos{Line: n.Line, Col: n.Column + 1}
	default:
		return nodePos(n)
	}
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

// yamlErr converts a yaml/v4 load error to M2101 with the position it gives.
func (s *Spec) yamlErr(err error) error {
	var le *yaml.LoadError
	var les *yaml.LoadErrors
	switch {
	case errors.As(err, &le):
	case errors.As(err, &les) && len(les.Errors) > 0:
		le = les.Errors[0]
	}
	if le != nil {
		msg := le.Message
		if msg == "" {
			msg = err.Error()
		}
		return s.errAt(codeYAML, msg, le.Mark.Line, le.Mark.Column, "")
	}
	line := 0
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		line, _ = strconv.Atoi(m[1])
	}
	return s.errAt(codeYAML, strings.TrimPrefix(err.Error(), "yaml: "), line, 0, "")
}

// suggestID turns s into a legal node id by replacing every other character
// with a dash.
func suggestID(s string) string {
	b := []byte(s)
	for i, c := range b {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
		if !ok {
			b[i] = '-'
		}
	}
	id := strings.Trim(string(b), "-_")
	if id == "" {
		return "node"
	}
	return id
}

// maxRetries is the largest `retry.max` a node may set.
const maxRetries = 20

// valueErr is an M3201 at the value n. The headline stays under 100
// characters; text that would overflow it (a parser's message) is cut there
// and given whole in the help.
func (s *Spec) valueErr(n *yaml.Node, msg, detail string) *errs.Error {
	help := ""
	if detail != "" {
		full := msg + ": " + detail
		msg = full
		if utf8.RuneCountInString(msg) > 99 {
			msg = strings.TrimRight(string([]rune(msg)[:99]), " .,:;(")
			help = full
		}
	}
	return s.errAt(codeValue, msg, n.Line, n.Column, help)
}

// parseTimeout reads a Go duration above zero and at most 24h.
func (s *Spec) parseTimeout(n *yaml.Node) (time.Duration, error) {
	const msg = "`timeout` must be a duration above 0 and up to 24h, such as 30s or 2h"
	if n.Kind != yaml.ScalarNode || isNull(n) {
		return 0, s.valueErr(n, msg, "")
	}
	d, err := time.ParseDuration(n.Value)
	if err != nil || d <= 0 || d > maxTimeout {
		return 0, s.valueErr(n, msg+", not "+strconv.Quote(n.Value), "")
	}
	return d, nil
}

// parseRetry reads an explicit retry policy; keys left out take the default
// policy's values, except Default, which stays false.
func (s *Spec) parseRetry(n *yaml.Node) (*retry.Policy, error) {
	if n.Kind != yaml.MappingNode {
		return nil, s.valueErr(n, "`retry` must be a mapping with "+retryKeys, "")
	}
	ps, err := s.pairs(n, "`retry`")
	if err != nil {
		return nil, err
	}
	def := retry.DefaultPolicy()
	p := retry.Policy{Max: 2, Backoff: def.Backoff, On: def.On}
	for _, kv := range ps {
		v := resolve(kv.val)
		switch kv.key.Value {
		case "max":
			i, err := s.wholeNumber(v)
			if err != nil || i < 0 || i > maxRetries {
				return nil, s.valueErr(v, "`retry.max` must be a whole number from 0 to "+strconv.Itoa(maxRetries), "")
			}
			p.Max = int(i)
		case "backoff":
			if v.Kind != yaml.ScalarNode || isNull(v) {
				return nil, s.valueErr(v, "`retry.backoff` must be text such as \"exp(2s, x2, max 5m)\"", "")
			}
			b, err := retry.ParseBackoff(v.Value)
			if err != nil {
				return nil, s.valueErr(v, "`retry.backoff` is not valid", err.Error())
			}
			p.Backoff = b
		case "on":
			on, err := s.matchers(v)
			if err != nil {
				return nil, err
			}
			if len(on) > 0 {
				p.On = on
			}
		default:
			return nil, s.unknownKey(kv.key, retryKeys)
		}
	}
	return &p, nil
}

// matchers reads `retry.on`: one matcher string or a list of them. Null and
// an empty list or string give none, which means the default matchers.
func (s *Spec) matchers(n *yaml.Node) ([]retry.Matcher, error) {
	var items []*yaml.Node
	switch {
	case isNull(n):
		return nil, nil
	case n.Kind == yaml.ScalarNode:
		items = []*yaml.Node{n}
	case n.Kind == yaml.SequenceNode:
		for _, c := range n.Content {
			items = append(items, resolve(c))
		}
	default:
		return nil, s.valueErr(n, "`retry.on` must be a matcher or a list of matchers such as class:transient", "")
	}
	var out []retry.Matcher
	for _, it := range items {
		if it.Kind != yaml.ScalarNode || isNull(it) {
			return nil, s.valueErr(it, "`retry.on` entries must be text such as exit:7 or class:transient", "")
		}
		if it.Value == "" && n.Kind == yaml.ScalarNode {
			return nil, nil
		}
		m, err := retry.ParseMatcher(it.Value)
		if err != nil {
			return nil, s.valueErr(it, "`retry.on` entry is not valid", err.Error())
		}
		out = append(out, m)
	}
	return out, nil
}

// parseBudget reads the `budget` mapping. This version has one limit.
func (s *Spec) parseBudget(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return s.valueErr(n, "`budget` must be a mapping with "+budgetKeys, "")
	}
	ps, err := s.pairs(n, "`budget`")
	if err != nil {
		return err
	}
	for _, kv := range ps {
		v := resolve(kv.val)
		if kv.key.Value != "max_tokens" {
			return s.unknownKey(kv.key, budgetKeys)
		}
		const msg = "`budget.max_tokens` must be a whole number above 0, or text such as 500k or 2m"
		switch {
		case v.Kind != yaml.ScalarNode || isNull(v):
			return s.valueErr(v, msg, "")
		case v.Tag == tagInt:
			i, err := s.wholeNumber(v)
			if err != nil || i < 1 {
				return s.valueErr(v, msg, "")
			}
			s.Budget.MaxTokens = i
		default:
			c, err := budget.ParseCount(v.Value)
			if err != nil {
				return s.valueErr(v, "`budget.max_tokens` is not valid", err.Error())
			}
			s.Budget.MaxTokens = c
		}
	}
	return nil
}

// wholeNumber reads scalar n as a YAML integer.
func (s *Spec) wholeNumber(n *yaml.Node) (int64, error) {
	if n.Kind != yaml.ScalarNode || n.Tag != tagInt {
		return 0, errors.New("not a whole number")
	}
	var i int64
	if err := n.Decode(&i); err != nil {
		return 0, err
	}
	return i, nil
}

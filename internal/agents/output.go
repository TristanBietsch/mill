package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
)

// previewBytes is how much of unparseable stdout an error quotes.
const previewBytes = 200

// ParseOutput extracts the final text and token usage from an agent's stdout.
// stdout-text returns the trimmed stdout and zero usage. stdout-json reads
// ResultPath (a string, required) and UsageIn (summed) and UsageOut (numbers, optional)
// as dotted paths; unusable stdout is M6300 quoting its first 200 bytes. A
// document with is_error true is Normalize'd. The usage found is returned
// even with an error, so a failed call's tokens still count.
func ParseOutput(e Entry, stdout []byte) (text string, usage core.Usage, err error) {
	switch e.Output {
	case "stdout-text":
		return strings.TrimSpace(string(stdout)), core.Usage{}, nil
	case "stdout-json":
	default:
		return "", core.Usage{}, fmt.Errorf("agent %q: unknown output kind %q", e.ID, e.Output)
	}

	bad := func(why string) error {
		p := stdout
		if len(p) > previewBytes {
			p = p[:previewBytes]
		}
		return errs.Wrap(fmt.Errorf("stdout starts with %q", string(p)), "M6300", "agent %q: %s", e.ID, why).
			WithHelp("run the agent by hand with the same arguments to see what it prints")
	}

	doc, ok := decode(stdout)
	if !ok {
		return "", core.Usage{}, bad("stdout is not JSON")
	}
	usage.TokensIn = sum(doc, e.UsageIn)
	usage.TokensOut = number(doc, e.UsageOut)
	if reason, isErr := errorResult(e, doc); isErr {
		return "", usage, Normalize(e, "", reason)
	}
	v, ok := lookup(doc, e.ResultPath)
	if !ok {
		return "", usage, bad(fmt.Sprintf("no %q in stdout JSON", e.ResultPath))
	}
	text, ok = v.(string)
	if !ok {
		return "", usage, bad(fmt.Sprintf("%q in stdout JSON is not a string", e.ResultPath))
	}
	return text, usage, nil
}

// FailureInfo reads what a failed call left on stdout: its usage and, for
// stdout-json, the ResultPath of an is_error document. It never fails.
func FailureInfo(e Entry, stdout []byte) (usage core.Usage, errText string) {
	if e.Output != "stdout-json" {
		return core.Usage{}, ""
	}
	doc, ok := decode(stdout)
	if !ok {
		return core.Usage{}, ""
	}
	usage.TokensIn = sum(doc, e.UsageIn)
	usage.TokensOut = number(doc, e.UsageOut)
	errText, _ = errorResult(e, doc)
	return usage, errText
}

// decode reads the first JSON value in stdout, keeping numbers exact.
func decode(stdout []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(stdout))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, false
	}
	return doc, true
}

// errorResult is the ResultPath text of a document with is_error true. Only
// such a document carries error text; any other result is transcript.
func errorResult(e Entry, doc any) (string, bool) {
	m, isMap := doc.(map[string]any)
	if !isMap || m["is_error"] != true {
		return "", false
	}
	v, _ := lookup(doc, e.ResultPath)
	s, _ := v.(string)
	return s, true
}

// lookup follows a dotted path through nested JSON objects.
func lookup(doc any, path string) (any, bool) {
	if path == "" {
		return nil, false
	}
	cur := doc
	for _, key := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[key]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// sum adds the integers at paths.
func sum(doc any, paths []string) int64 {
	var n int64
	for _, p := range paths {
		n += number(doc, p)
	}
	return n
}

// number reads an integer at path; missing or non-numeric is 0.
func number(doc any, path string) int64 {
	v, ok := lookup(doc, path)
	if !ok {
		return 0
	}
	n, ok := v.(json.Number)
	if !ok {
		return 0
	}
	i, err := n.Int64()
	if err != nil {
		return 0
	}
	return i
}

// truncate is the first n bytes of s, cut on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

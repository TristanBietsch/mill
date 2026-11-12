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
// ResultPath (a string, required) and UsageIn/UsageOut (numbers, optional)
// as dotted paths; unusable stdout is M6300 quoting its first 200 bytes.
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
		return &errs.Error{
			Code:    "M6300",
			Message: fmt.Sprintf("agent %q: %s; stdout starts with %q", e.ID, why, string(p)),
			Help:    "run the agent by hand with the same arguments to see what it prints",
		}
	}

	dec := json.NewDecoder(bytes.NewReader(stdout))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return "", core.Usage{}, bad("stdout is not JSON")
	}
	if m, isMap := doc.(map[string]any); isMap && m["is_error"] == true {
		reason, _ := m[resultKey(e.ResultPath)].(string)
		return "", core.Usage{}, &errs.Error{
			Code:    "M6300",
			Message: fmt.Sprintf("%s reported an error: %s", e.ID, truncate(reason, previewBytes)),
			Help:    "run the agent by hand to check it is installed, signed in and has credit",
		}
	}
	v, ok := lookup(doc, e.ResultPath)
	if !ok {
		return "", core.Usage{}, bad(fmt.Sprintf("no %q in stdout JSON", e.ResultPath))
	}
	text, ok = v.(string)
	if !ok {
		return "", core.Usage{}, bad(fmt.Sprintf("%q in stdout JSON is not a string", e.ResultPath))
	}
	usage.TokensIn = number(doc, e.UsageIn)
	usage.TokensOut = number(doc, e.UsageOut)
	return text, usage, nil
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

// resultKey is the top-level key ResultPath starts with.
func resultKey(path string) string {
	k, _, _ := strings.Cut(path, ".")
	return k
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

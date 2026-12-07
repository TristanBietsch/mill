// Package agents is the registry of headless agent CLIs mill can drive and the
// code that builds their argv and reads their output (L5).
package agents

import (
	"regexp"

	"github.com/TristanBietsch/mill/internal/errs"
)

// Entry describes one headless agent CLI.
type Entry struct {
	ID           string
	Command      []string            // executable and fixed leading args
	Models       map[string][]string // model alias -> extra argv
	HeadlessArgs []string            // args that make the CLI run once and exit
	Output       string              // "stdout-json" | "stdout-text"
	ResultPath   string              // dotted JSON path of the final text (stdout-json)
	UsageIn      []string            // dotted JSON paths of input tokens, summed
	UsageOut     string              // dotted JSON path of output tokens

	// ModelFlag passes a model name not in Models as the single argv element
	// ModelFlag+"="+name. Empty: only the names in Models are accepted.
	ModelFlag string

	// PromptStdin sends the prompt on stdin; otherwise it is the last argv
	// element, after a "--" separator.
	PromptStdin bool

	// Errors classify a failed call's error text; the first match wins.
	Errors []Rule

	// ReadOnly is true only when the CLI's own arguments stop it changing
	// anything, so a failed call may be retried (spec §15.3).
	ReadOnly bool
}

// Rule maps an agent's error text to a class (spec §29.7).
type Rule struct {
	Match      *regexp.Regexp // compiled with (?i)
	Class      errs.Class
	Code       string         // "" = the class's code: rate_limited M6201, auth M6202, transient M6203, else M6300
	RetryAfter *regexp.Regexp // group 1: whole seconds, at most 6 digits
	Retryable  bool           // counts only when the entry is ReadOnly
	Help       string
}

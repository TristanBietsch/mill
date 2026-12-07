package agents

import (
	"regexp"
	"slices"
	"sort"

	"github.com/TristanBietsch/mill/internal/errs"
)

// builtins are the agents hard-coded for M1.
var builtins = map[string]Entry{
	"claude": {
		ID:      "claude",
		Command: []string{"claude"},
		// --tools and --strict-mcp-config leave claude only built-in tools
		// that read and no MCP servers; testdata/recorded holds the init
		// line of a real call that shows it. That is what makes it ReadOnly.
		// --restricted ignores the user, project and local settings files,
		// so the user's hooks and plugins do not run on each call or retry
		// (E15).
		HeadlessArgs: []string{"-p", "--output-format", "json", "--tools", "Read,Grep,Glob", "--strict-mcp-config", "--restricted"},
		Models: map[string][]string{
			"haiku":  {"--model", "haiku"},
			"sonnet": {"--model", "sonnet"},
			"opus":   {"--model", "opus"},
		},
		ModelFlag:  "--model",
		Output:     "stdout-json",
		ResultPath: "result",
		// input_tokens alone leaves out cached input, often nearly all of it.
		UsageIn:  []string{"usage.input_tokens", "usage.cache_creation_input_tokens", "usage.cache_read_input_tokens"},
		UsageOut: "usage.output_tokens",
		// The prompt is untrusted (it can carry item data), so it goes on
		// stdin where claude cannot parse it as a flag.
		PromptStdin: true,
		ReadOnly:    true,
		// Most specific first: a usage limit also says "limit".
		Errors: []Rule{
			{
				Match: regexp.MustCompile(`(?i)usage limit|\blimit\b.*\bresets?\b`),
				Class: errs.ClassRateLimited, Code: "M6204",
				Help: "the plan's usage limit resets later; rerun then, or use another agent",
			},
			{
				Match:      regexp.MustCompile(`(?i)rate.?limit|\b429\b|too many requests`),
				Class:      errs.ClassRateLimited,
				RetryAfter: regexp.MustCompile(`(?i)retry.after\D{0,3}(\d{1,6})\s*s(ec(ond)?s?)?\b`),
				Retryable:  true,
			},
			{
				Match:     regexp.MustCompile(`(?i)overloaded|\b529\b|API Error: 5\d\d|(status|http|code)\W{0,3}5\d\d\b|ECONNRESET|ETIMEDOUT`),
				Class:     errs.ClassTransient,
				Retryable: true,
			},
			{
				Match: regexp.MustCompile(`(?i)please run /login|invalid api key|not (logged|signed) in|oauth token (has )?expired`),
				Class: errs.ClassAuth,
				Help:  "run claude once by hand to sign in",
			},
		},
	},
	"echo": {
		ID:          "echo",
		Command:     []string{"mill-echo-agent"},
		Output:      "stdout-json",
		ResultPath:  "result",
		UsageIn:     []string{"usage.input_tokens"},
		UsageOut:    "usage.output_tokens",
		PromptStdin: true,
		ReadOnly:    true,
		Errors: []Rule{
			{
				Match:      regexp.MustCompile(`(?i)429 rate limit`),
				Class:      errs.ClassRateLimited,
				RetryAfter: regexp.MustCompile(`(?i)retry after (\d{1,6})s\b`),
				Retryable:  true,
			},
			{Match: regexp.MustCompile(`(?i)not signed in`), Class: errs.ClassAuth, Help: "sign in to echo"},
		},
	},
}

// Get returns the built-in agent with the given id. The returned entry is a
// copy; changing its slices or maps does not affect the registry.
func Get(id string) (Entry, bool) {
	e, ok := builtins[id]
	if !ok {
		return Entry{}, false
	}
	e.Command = slices.Clone(e.Command)
	e.HeadlessArgs = slices.Clone(e.HeadlessArgs)
	e.UsageIn = slices.Clone(e.UsageIn)
	e.Errors = slices.Clone(e.Errors) // a *regexp.Regexp is safe to share
	m := make(map[string][]string, len(e.Models))
	for k, v := range e.Models {
		m[k] = slices.Clone(v)
	}
	e.Models = m
	return e, true
}

// IDs lists the built-in agent ids, sorted.
func IDs() []string {
	ids := make([]string, 0, len(builtins))
	for id := range builtins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

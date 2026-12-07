package agents

import (
	"slices"
	"sort"
)

// builtins are the agents hard-coded for M0.
var builtins = map[string]Entry{
	"claude": {
		ID:           "claude",
		Command:      []string{"claude"},
		HeadlessArgs: []string{"-p", "--output-format", "json"},
		Models: map[string][]string{
			"haiku":  {"--model", "haiku"},
			"sonnet": {"--model", "sonnet"},
			"opus":   {"--model", "opus"},
		},
		Output:     "stdout-json",
		ResultPath: "result",
		UsageIn:    "usage.input_tokens",
		UsageOut:   "usage.output_tokens",
		// The prompt is untrusted (it can carry item data), so it goes on
		// stdin where claude cannot parse it as a flag.
		PromptStdin: true,
	},
	"echo": {
		ID:          "echo",
		Command:     []string{"mill-echo-agent"},
		Output:      "stdout-json",
		ResultPath:  "result",
		UsageIn:     "usage.input_tokens",
		UsageOut:    "usage.output_tokens",
		PromptStdin: true,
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

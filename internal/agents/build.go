package agents

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Build returns the argv (argv[0] is the executable name) and stdin for one
// headless run. An empty model adds no model args; an unknown one is an error
// that lists the known models.
func Build(e Entry, model, prompt string) (argv []string, stdin string, err error) {
	if len(e.Command) == 0 {
		return nil, "", fmt.Errorf("agent %q has no command", e.ID)
	}
	argv = slices.Clone(e.Command)
	argv = append(argv, e.HeadlessArgs...)
	if model != "" {
		args, ok := e.Models[model]
		if !ok {
			known := make([]string, 0, len(e.Models))
			for k := range e.Models {
				known = append(known, k)
			}
			sort.Strings(known)
			if len(known) == 0 {
				return nil, "", fmt.Errorf("agent %q has no models; got model %q", e.ID, model)
			}
			return nil, "", fmt.Errorf("agent %q has no model %q (known: %s)", e.ID, model, strings.Join(known, ", "))
		}
		argv = append(argv, args...)
	}
	if e.PromptStdin {
		return argv, prompt, nil
	}
	// "--" ends option parsing so a prompt like "--flag" stays a positional.
	return append(argv, "--", prompt), "", nil
}

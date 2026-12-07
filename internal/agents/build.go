package agents

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
)

// modelName is a model name passed through to the CLI. It starts with a letter
// or digit, so it can never be read as a flag.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,99}$`)

// Build returns the argv (argv[0] is the executable name) and stdin for one
// headless run. An empty model adds no model args; a name in Models adds its
// args. With a ModelFlag, any other valid name is passed as the single element
// ModelFlag=name, except one close to an alias, which is a typo; without one,
// an unknown model is an error that lists the known models.
func Build(e Entry, model, prompt string) (argv []string, stdin string, err error) {
	if len(e.Command) == 0 {
		return nil, "", fmt.Errorf("agent %q has no command", e.ID)
	}
	argv = slices.Clone(e.Command)
	argv = append(argv, e.HeadlessArgs...)
	if model != "" {
		args, err := modelArgs(e, model)
		if err != nil {
			return nil, "", err
		}
		argv = append(argv, args...)
	}
	if e.PromptStdin {
		return argv, prompt, nil
	}
	// "--" ends option parsing so a prompt like "--flag" stays a positional.
	return append(argv, "--", prompt), "", nil
}

func modelArgs(e Entry, model string) ([]string, error) {
	if args, ok := e.Models[model]; ok {
		return args, nil
	}
	known := make([]string, 0, len(e.Models))
	for k := range e.Models {
		known = append(known, k)
	}
	sort.Strings(known)
	if e.ModelFlag == "" {
		if len(known) == 0 {
			return nil, fmt.Errorf("agent %q has no models; got model %q", e.ID, model)
		}
		return nil, fmt.Errorf("agent %q has no model %q (known: %s)", e.ID, model, strings.Join(known, ", "))
	}
	if near := errs.Nearest(model, known); len(near) > 0 {
		return nil, fmt.Errorf("agent %q has no model %q; did you mean %q?", e.ID, model, near[0])
	}
	if !modelName.MatchString(model) {
		return nil, fmt.Errorf("agent %q: model %q is not a valid model name (letters, digits and ._:@/-, at most 100)", e.ID, model)
	}
	return []string{e.ModelFlag + "=" + model}, nil
}

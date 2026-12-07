// Package config is the settings registry (L5): every setting mill reads,
// with its default, range and MILL_* variable. In 1.0 the variables are the
// only source besides the defaults (spec §19.2 layers 1 and 5; decision E1).
package config

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
)

// Setting is one entry of the registry.
type Setting struct {
	ID       string // "max_concurrent_agents"
	Env      string // "MILL_MAX_CONCURRENT_AGENTS"
	Default  int
	Min, Max int
	Help     string
}

// Values are the resolved settings.
type Values struct{ MaxNodes, MaxAgents int }

// Registry lists the settings in spec §19.6 order.
func Registry() []Setting {
	return []Setting{
		{ID: "max_concurrent_nodes", Env: "MILL_MAX_CONCURRENT_NODES", Default: 16, Min: 1, Max: 256,
			Help: "node-runs that may run at once"},
		{ID: "max_concurrent_agents", Env: "MILL_MAX_CONCURRENT_AGENTS", Default: 4, Min: 1, Max: 64,
			Help: "agent calls that may run at once"},
	}
}

// notSettings are MILL_* names mill sets or reads that are not settings, so
// they never draw a near-miss warning.
var notSettings = map[string]bool{
	"MILL_RUN_ID": true, "MILL_NODE_ID": true, "MILL_DATA_DIR": true, "MILL_DEBUG": true, "MILL_SOCKET": true,
}

// Resolve reads settings from environ (KEY=value entries; the last one wins).
// A bad value is M8002 naming the variable and the range; an empty value is
// unset. Each warning is one line about an unknown MILL_* name close to a
// setting's.
func Resolve(environ []string) (v Values, warnings []string, err error) {
	reg := Registry()
	envs := make([]string, len(reg))
	known := make(map[string]bool, len(reg))
	for i, s := range reg {
		envs[i] = s.Env
		known[s.Env] = true
	}
	vals := map[string]string{}
	for _, kv := range environ {
		k, val, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(k, "MILL_") {
			continue
		}
		vals[k] = val
	}

	got := make(map[string]int, len(reg))
	for _, s := range reg {
		got[s.ID] = s.Default
		raw := vals[s.Env]
		if raw == "" {
			continue
		}
		n, ok := parse(raw)
		if !ok || n < s.Min || n > s.Max {
			return Values{}, nil, errs.New("M8002", "setting %s=%q is not a whole number from %d to %d", s.Env, raw, s.Min, s.Max).
				WithHelp(fmt.Sprintf("set %s to a number from %d to %d (default %d), or unset it", s.Env, s.Min, s.Max, s.Default))
		}
		got[s.ID] = n
	}

	for _, s := range slices.Sorted(maps.Keys(vals)) {
		if known[s] || notSettings[s] {
			continue
		}
		if near := errs.Nearest(s, envs); len(near) > 0 {
			warnings = append(warnings, fmt.Sprintf("warning: %s is not a mill setting; did you mean %s?", s, near[0]))
		}
	}
	return Values{MaxNodes: got["max_concurrent_nodes"], MaxAgents: got["max_concurrent_agents"]}, warnings, nil
}

// Load is Resolve(os.Environ()).
func Load() (Values, []string, error) {
	return Resolve(os.Environ())
}

// parse accepts decimal digits only: strconv.Atoi alone takes "+4".
func parse(s string) (int, bool) {
	if len(s) > 9 {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

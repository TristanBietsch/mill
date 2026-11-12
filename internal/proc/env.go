// Package proc is the only place mill builds and supervises child processes
// and the only place (with paths) that reads the process environment.
package proc

import (
	"os"
	"os/exec"
	"sort"
)

// allowlist is the step environment allowlist (ADR-031).
var allowlist = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TERM", "TZ"}

// StepEnv builds a step's environment: the allowlisted variables that are set
// in the process environment, then extra (sorted by key), then MILL_RUN_ID and
// MILL_NODE_ID, which extra cannot override. Nothing else is inherited.
func StepEnv(runID, node string, extra map[string]string) []string {
	env := make([]string, 0, len(allowlist)+len(extra)+2)
	for _, k := range allowlist {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		if k == "MILL_RUN_ID" || k == "MILL_NODE_ID" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+extra[k])
	}
	return append(env, "MILL_RUN_ID="+runID, "MILL_NODE_ID="+node)
}

// Command builds a command. It is the only call to exec.Command in mill;
// proc.Start binds it to a context.
func Command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

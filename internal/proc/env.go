// Package proc is the only place mill builds and supervises child processes
// and the only place (with paths) that reads the process environment.
package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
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

// EnvLookup returns the value of key in env (KEY=value entries). The last
// entry wins, as for exec. The process environment is never consulted.
func EnvLookup(env []string, key string) (string, bool) {
	val, found := "", false
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			val, found = v, true
		}
	}
	return val, found
}

// ExpandTilde expands a leading "~" or "~/" in dir against HOME from env
// only; the process environment is never consulted. ok is false when dir
// needs HOME and env has none (or an empty one).
func ExpandTilde(dir string, env []string) (string, bool) {
	if dir != "~" && !strings.HasPrefix(dir, "~/") {
		return dir, true
	}
	home, _ := EnvLookup(env, "HOME")
	if home == "" {
		return dir, false
	}
	return filepath.Join(home, strings.TrimPrefix(dir, "~")), true
}

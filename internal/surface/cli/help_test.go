package cli

import (
	"strings"
	"testing"
)

// Every command answers --help and -h on stdout with exit 0, before it
// looks at any other argument (spec §17.5).
func TestHelp_EveryCommand(t *testing.T) {
	for _, c := range commands {
		for _, flag := range []string{"--help", "-h"} {
			code, out, stderr := runMain(t, c, "--bogus", flag)
			if code != 0 || stderr != "" {
				t.Errorf("%s %s: exit %d, stderr %q", c, flag, code, stderr)
			}
			name := c
			if c == "lint" {
				name = "validate"
			}
			if !strings.HasPrefix(out, "mill "+name) || !strings.Contains(out, "\n\n") {
				t.Errorf("%s %s: no usage and description:\n%s", c, flag, out)
			}
		}
	}
}

func TestHelp_Top(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}} {
		code, out, _ := runMain(t, args...)
		if code != 0 {
			t.Errorf("%v: exit %d", args, code)
		}
		for _, c := range commands {
			if !strings.Contains(out, c) {
				t.Errorf("%v: %q missing from:\n%s", args, c, out)
			}
		}
	}
	// `mill help <command>` is `mill <command> --help`.
	_, a, _ := runMain(t, "help", "render")
	_, b, _ := runMain(t, "render", "--help")
	if a != b || a == "" {
		t.Errorf("help render differs from render --help:\n%s\n---\n%s", a, b)
	}
	if code, _, stderr := runMain(t, "help", "nope"); code != 5 || !strings.Contains(stderr, "M1306") {
		t.Errorf("help nope: exit %d, stderr %q", code, stderr)
	}
}

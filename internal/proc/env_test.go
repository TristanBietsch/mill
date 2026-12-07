package proc_test

import (
	"path/filepath"
	"testing"

	"github.com/TristanBietsch/mill/internal/proc"
)

func TestEnvLookup(t *testing.T) {
	env := []string{"PATH=/a:/b", "EMPTY=", "HOME=/first", "HOME=/second", "NOEQ"}
	for _, tc := range []struct {
		key  string
		want string
		ok   bool
	}{
		{"PATH", "/a:/b", true},
		{"EMPTY", "", true},
		{"HOME", "/second", true}, // last one wins, as for exec
		{"PAT", "", false},        // a prefix is not a match
		{"NOEQ", "", false},
		{"MISSING", "", false},
	} {
		got, ok := proc.EnvLookup(env, tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("EnvLookup(%q) = %q, %v; want %q, %v", tc.key, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := proc.EnvLookup(nil, "HOME"); ok {
		t.Error("nil env found HOME")
	}
}

func TestExpandTilde(t *testing.T) {
	t.Setenv("HOME", "/process/home") // must never be consulted
	env := []string{"HOME=/step/home"}
	for _, tc := range []struct {
		dir  string
		env  []string
		want string
		ok   bool
	}{
		{"~", env, filepath.FromSlash("/step/home"), true}, // Join uses the OS separator
		{"~/code/app", env, filepath.FromSlash("/step/home/code/app"), true},
		{"/abs/dir", env, "/abs/dir", true},
		{"", env, "", true},
		{"~user/x", env, "~user/x", true}, // only "~" and "~/" expand
		{"rel/~/x", env, "rel/~/x", true},
		{"/abs/dir", nil, "/abs/dir", true}, // no HOME needed
		{"~/x", nil, "~/x", false},
		{"~", []string{"PATH=/bin"}, "~", false},
		{"~/x", []string{"HOME="}, "~/x", false},
	} {
		got, ok := proc.ExpandTilde(tc.dir, tc.env)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ExpandTilde(%q, %v) = %q, %v; want %q, %v", tc.dir, tc.env, got, ok, tc.want, tc.ok)
		}
	}
}

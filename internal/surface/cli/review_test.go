package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A bool flag given a value says so, instead of a did-you-mean to itself.
func TestParseArgs_BoolWithValue(t *testing.T) {
	code, _, stderr := runMain(t, "validate", "x.mmd", "--strict=1")
	if code != 5 || !strings.Contains(stderr, "--strict takes no value") {
		t.Errorf("exit %d, %q", code, stderr)
	}
}

// new never writes through a symlink, even a dangling one.
func TestNew_RefusesSymlink(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join(".mill", "pipelines"), 0o750); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(target, filepath.Join(".mill", "pipelines", "x.lua")); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runMain(t, "new", "x"); code != 5 || !strings.Contains(stderr, "M2205") {
		t.Errorf("exit %d, %q", code, stderr)
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("wrote through the symlink")
	}
	if _, err := os.Stat(filepath.Join(".mill", "pipelines", "x.mmd")); err == nil {
		t.Error("left half a pair")
	}
}

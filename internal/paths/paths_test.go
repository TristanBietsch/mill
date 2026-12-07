package paths_test

import (
	"path/filepath"
	"testing"

	"github.com/TristanBietsch/mill/internal/paths"
)

func TestDataDir(t *testing.T) {
	t.Setenv("MILL_DATA_DIR", "/a")
	t.Setenv("XDG_DATA_HOME", "/b")
	got, err := paths.DataDir()
	if err != nil || got != "/a" {
		t.Fatalf("got %q, %v; want /a", got, err)
	}

	t.Setenv("MILL_DATA_DIR", "")
	got, err = paths.DataDir()
	if err != nil || got != filepath.Join("/b", "mill") {
		t.Fatalf("got %q, %v; want /b/mill", got, err)
	}

	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/h")
	got, err = paths.DataDir()
	if err != nil || got != filepath.Join("/h", ".local", "share", "mill") {
		t.Fatalf("got %q, %v; want /h/.local/share/mill", got, err)
	}
}

//go:build !windows

package paths_test

import (
	"testing"

	"github.com/TristanBietsch/mill/internal/paths"
)

func TestDataDir(t *testing.T) {
	t.Setenv("MILL_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "/b")
	got, err := paths.DataDir()
	if err != nil || got != "/b/mill" {
		t.Fatalf("got %q, %v; want /b/mill", got, err)
	}

	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/h")
	got, err = paths.DataDir()
	if err != nil || got != "/h/.local/share/mill" {
		t.Fatalf("got %q, %v; want /h/.local/share/mill", got, err)
	}
}

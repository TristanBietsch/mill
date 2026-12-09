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

func TestConfigDir(t *testing.T) {
	t.Setenv("MILL_CONFIG_DIR", "/m")
	if got, err := paths.ConfigDir(); err != nil || got != "/m" {
		t.Fatalf("got %q, %v; want /m", got, err)
	}
	t.Setenv("MILL_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "/c")
	if got, err := paths.ConfigDir(); err != nil || got != "/c/mill" {
		t.Fatalf("got %q, %v; want /c/mill", got, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	if got, err := paths.ConfigDir(); err != nil || got != "/h/.config/mill" {
		t.Fatalf("got %q, %v; want /h/.config/mill", got, err)
	}
}

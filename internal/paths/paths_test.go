package paths_test

import (
	"testing"

	"github.com/TristanBietsch/mill/internal/paths"
)

// TestDataDir_Override: MILL_DATA_DIR wins on every platform, over XDG too.
func TestDataDir_Override(t *testing.T) {
	t.Setenv("MILL_DATA_DIR", "/a")
	t.Setenv("XDG_DATA_HOME", "/b")
	got, err := paths.DataDir()
	if err != nil || got != "/a" {
		t.Fatalf("got %q, %v; want /a", got, err)
	}
}

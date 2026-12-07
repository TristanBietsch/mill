//go:build windows

package paths_test

import (
	"testing"

	"github.com/TristanBietsch/mill/internal/paths"
)

func TestDataDir(t *testing.T) {
	t.Setenv("MILL_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", `C:\xdg`) // ignored on Windows (spec §20)
	t.Setenv("HOME", `C:\h`)            // ignored too
	t.Setenv("APPDATA", `C:\ad`)
	got, err := paths.DataDir()
	if err != nil || got != `C:\ad\mill` {
		t.Fatalf(`got %q, %v; want C:\ad\mill`, got, err)
	}
}

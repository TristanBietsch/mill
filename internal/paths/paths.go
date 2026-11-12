// Package paths resolves mill's on-disk locations; the only reader of path env vars.
package paths

import (
	"os"
	"path/filepath"
)

// DataDir returns mill's data directory: $MILL_DATA_DIR, else
// $XDG_DATA_HOME/mill, else ~/.local/share/mill. Empty vars count as unset.
func DataDir() (string, error) {
	if d := os.Getenv("MILL_DATA_DIR"); d != "" {
		return d, nil
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "mill"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "mill"), nil
}

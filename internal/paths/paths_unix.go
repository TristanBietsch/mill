//go:build !windows

package paths

import (
	"os"
	"path/filepath"
)

// defaultDataDir is $XDG_DATA_HOME/mill, else ~/.local/share/mill. XDG is
// honored on macOS too (spec §20).
func defaultDataDir() (string, error) {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "mill"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "mill"), nil
}

// defaultConfigDir is $XDG_CONFIG_HOME/mill, else ~/.config/mill.
func defaultConfigDir() (string, error) {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "mill"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "mill"), nil
}

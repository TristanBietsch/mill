// Package paths resolves mill's on-disk locations; the only reader of path env vars.
package paths

import "os"

// DataDir returns mill's data directory: $MILL_DATA_DIR, else the platform
// default (spec §20): $XDG_DATA_HOME/mill or ~/.local/share/mill on Unix,
// %APPDATA%\mill on Windows. Empty vars count as unset.
func DataDir() (string, error) {
	if d := os.Getenv("MILL_DATA_DIR"); d != "" {
		return d, nil
	}
	return defaultDataDir()
}

// ConfigDir returns mill's config directory: $MILL_CONFIG_DIR, else
// $XDG_CONFIG_HOME/mill or ~/.config/mill on Unix, %APPDATA%\mill on
// Windows (spec §20). User pipelines live in its pipelines/ folder.
func ConfigDir() (string, error) {
	if d := os.Getenv("MILL_CONFIG_DIR"); d != "" {
		return d, nil
	}
	return defaultConfigDir()
}

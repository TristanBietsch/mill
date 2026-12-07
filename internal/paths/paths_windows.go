//go:build windows

package paths

import (
	"os"
	"path/filepath"
)

// defaultDataDir is %APPDATA%\mill (spec §20, storage.md). Windows has no
// XDG, so XDG_DATA_HOME is ignored.
func defaultDataDir() (string, error) {
	base, err := os.UserConfigDir() // %AppData%
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "mill"), nil
}

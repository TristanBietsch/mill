package config

import "os"

// displayVars are the standard terminal and editor variables the CLI reads
// (spec §18.1 rule 8, §17.8): color, width and the editor. Nothing else
// outside MILL_* is read.
var displayVars = map[string]bool{
	"NO_COLOR": true, "CLICOLOR_FORCE": true, "TERM": true, "COLUMNS": true,
	"VISUAL": true, "EDITOR": true,
}

// Display returns one of the terminal and editor variables (NO_COLOR,
// CLICOLOR_FORCE, TERM, COLUMNS, VISUAL, EDITOR), or "" for any other name.
func Display(name string) string {
	if !displayVars[name] {
		return ""
	}
	return os.Getenv(name)
}

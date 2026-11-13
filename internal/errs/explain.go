package errs

import (
	"embed"
	"strings"
)

//go:embed explain/*.md
var pages embed.FS

// Explain returns the explain page for code (spec §29.5), without a trailing
// newline. The code may be lowercase or lack its M: "m3012" and "3012" work.
func Explain(code string) (string, bool) {
	b, err := pages.ReadFile("explain/" + Normalize(code) + ".md")
	if err != nil {
		return "", false
	}
	return strings.TrimRight(string(b), "\n"), true
}

// Normalize turns "m3012" and "3012" into "M3012". Other input is returned
// uppercased.
func Normalize(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) == 4 && strings.Trim(code, "0123456789") == "" {
		return "M" + code
	}
	return code
}

// PageCodes lists the codes that have an explain page, for the checks that
// keep pages and the registry in step.
func PageCodes() []string {
	entries, err := pages.ReadDir("explain")
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	return out
}

// AreaOf returns the area a code belongs to.
func AreaOf(code string) (Area, bool) {
	for _, a := range Areas() {
		if strings.HasPrefix(code, a.Prefix) {
			return a, true
		}
	}
	return Area{}, false
}

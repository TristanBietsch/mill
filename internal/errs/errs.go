// Package errs defines mill's coded, positioned errors and their rendering.
package errs

import (
	"errors"
	"strconv"
	"strings"
)

// Error is a mill error with a stable MXXXX code and optional source position.
type Error struct {
	Code    string
	Message string
	File    string
	Line    int
	Col     int
	Source  string // the offending source line, optional
	Help    string
}

// Error returns the single-line form "MXXXX message".
func (e *Error) Error() string { return e.Code + " " + e.Message }

// Format renders err in the §29 shape. A non-*Error renders as "error: <msg>".
func Format(err error) string {
	var e *Error
	if !errors.As(err, &e) {
		return "error: " + err.Error()
	}
	var b strings.Builder
	b.WriteString("error[" + e.Code + "]: " + e.Message)

	if e.File != "" {
		pos := e.File
		if e.Line > 0 {
			pos += ":" + strconv.Itoa(e.Line)
			if e.Col > 0 {
				pos += ":" + strconv.Itoa(e.Col)
			}
		}
		// Always 3 spaces before corner and bars
		b.WriteString("\n   ┌─ " + pos)

		// Source line with right-aligned line number in 2-char field
		if e.Line > 0 && e.Source != "" {
			b.WriteString("\n   │")
			num := strconv.Itoa(e.Line)
			var linePrefix string
			if len(num) == 1 {
				linePrefix = " " + num + " "
			} else {
				linePrefix = num + " "
			}
			b.WriteString("\n" + linePrefix + "│ " + e.Source)
			b.WriteString("\n   │")
		}
	}
	if e.Help != "" {
		b.WriteString("\n  help: " + e.Help)
	}
	return b.String()
}

// ExitCode maps err to a process exit code: 5 for argument, parse and
// compile errors (codes M1xxx-M3xxx), 1 for everything else.
func ExitCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		for _, p := range []string{"M1", "M2", "M3"} {
			if strings.HasPrefix(e.Code, p) {
				return 5
			}
		}
	}
	return 1
}

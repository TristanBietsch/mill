// Package errs defines mill's coded errors (spec §29): one type with a stable
// MXXXX code, a class, a position and a next command, plus its renderers.
package errs

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Where names the thing an error is about. Every field is optional.
type Where struct {
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
	// Span is how many bytes from Col the caret line underlines; 0 means 1.
	Span     int    `json:"span,omitempty"`
	Pipeline string `json:"pipeline,omitempty"`
	Node     string `json:"node,omitempty"`
	Run      string `json:"run,omitempty"`
	Part     string `json:"part,omitempty"`
	Setting  string `json:"setting,omitempty"`
	// Source is the offending source line, shown under the position.
	Source string `json:"-"`
}

// Error is a mill error. Build one with New or Wrap so the code is checked
// against the registry and the class comes from one place.
type Error struct {
	Code        string
	Class       Class
	Message     string // headline: lowercase start, no period, under 100 chars
	Where       Where
	Notes       []string // detail lines under the headline ("looked in …")
	Suggestions []string // did-you-mean candidates
	Fix         *Fix     // the safe fix, when there is exactly one
	Help        []string // next commands
	Retryable   bool
	RetryAfter  time.Duration
	Cause       error
}

// New returns an error with a registered code; its class is the registry's.
// It panics on an unregistered code, which is a bug caught by any test that
// reaches the call.
func New(code, format string, args ...any) *Error {
	info, ok := Lookup(code)
	if !ok {
		panic("errs: unregistered code " + code)
	}
	return &Error{Code: code, Class: info.Class, Message: fmt.Sprintf(format, args...)}
}

// Wrap is New with cause kept as the error's cause.
func Wrap(cause error, code, format string, args ...any) *Error {
	e := New(code, format, args...)
	e.Cause = cause
	return e
}

// Internal wraps cause as M0001. Boundaries use it for errors that arrive
// without an *Error in their chain.
func Internal(cause error) *Error {
	return Wrap(cause, "M0001", "internal error: this is a bug in mill").
		WithHelp("report it at https://github.com/TristanBietsch/mill/issues")
}

// At sets the file position. Line and col are 1-based; 0 means unknown.
func (e *Error) At(file string, line, col int) *Error {
	e.Where.File, e.Where.Line, e.Where.Col = file, line, col
	return e
}

// WithSpan sets how many bytes from the column the caret line underlines.
func (e *Error) WithSpan(n int) *Error { e.Where.Span = n; return e }

// Src sets the offending source line.
func (e *Error) Src(line string) *Error { e.Where.Source = line; return e }

// InNode names the node the error is about.
func (e *Error) InNode(id string) *Error { e.Where.Node = id; return e }

// WithHelp appends next commands. Empty strings are dropped.
func (e *Error) WithHelp(cmds ...string) *Error {
	for _, c := range cmds {
		if c != "" {
			e.Help = append(e.Help, c)
		}
	}
	return e
}

// Note appends a detail line shown under the headline.
func (e *Error) Note(format string, args ...any) *Error {
	e.Notes = append(e.Notes, fmt.Sprintf(format, args...))
	return e
}

// Suggest appends did-you-mean candidates.
func (e *Error) Suggest(s ...string) *Error {
	e.Suggestions = append(e.Suggestions, s...)
	return e
}

// Fix is a safe fix (spec §7.8): the text Old, at the error's position or
// up to two bytes after it (a quote or `["`), becomes New. `mill validate
// --fix` applies it.
type Fix struct{ Old, New string }

// FixTypo records the safe fix for a typo: when near holds exactly one
// candidate, old becomes it. With none or several it does nothing, since
// picking one would be a guess.
func (e *Error) FixTypo(old string, near []string) *Error {
	if len(near) == 1 {
		e.Fix = &Fix{Old: old, New: near[0]}
	}
	return e
}

// WithClass overrides the registry's class, for codes whose class depends on
// the failure (a failed part).
func (e *Error) WithClass(c Class) *Error { e.Class = c; return e }

// Error returns the single-line form "MXXXX message".
func (e *Error) Error() string { return e.Code + " " + e.Message }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Cause }

// As finds the first *Error in err's chain.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// ClassOf returns the class of the first *Error in err's chain. Without one,
// a cancelled context is ClassCancelled, a passed deadline ClassTimeout and
// anything else ClassInternal.
func ClassOf(err error) Class {
	if e, ok := As(err); ok {
		return e.Class
	}
	switch {
	case errors.Is(err, context.Canceled):
		return ClassCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return ClassTimeout
	}
	return ClassInternal
}

// Nearest returns up to three entries of have within edit distance 2 of
// want, closest first. It backs every did-you-mean.
func Nearest(want string, have []string) []string {
	type cand struct {
		s string
		d int
	}
	var cs []cand
	for _, h := range have {
		if d := distance(want, h); d <= 2 && h != want {
			cs = append(cs, cand{h, d})
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].d != cs[j].d {
			return cs[i].d < cs[j].d
		}
		return cs[i].s < cs[j].s
	})
	if len(cs) > 3 {
		cs = cs[:3]
	}
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.s
	}
	return out
}

// distance is the Levenshtein distance between a and b, by rune.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

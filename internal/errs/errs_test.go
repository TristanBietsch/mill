package errs_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

func TestFormatWithPosition(t *testing.T) {
	err := &errs.Error{
		Code:    "M3012",
		Message: `unknown node "plann" in expression`,
		File:    "p.mill.yaml",
		Line:    41,
		Col:     13,
		Source:  "      show: ${{ nodes.plann.item }}",
		Help:    "did you mean nodes.plan",
	}
	out := errs.Format(err)
	want := []string{
		`error[M3012]: unknown node "plann" in expression`,
		`┌─ p.mill.yaml:41:13`,
		`41 │       show: ${{ nodes.plann.item }}`,
		`help: did you mean nodes.plan`,
	}
	rest := out
	for _, w := range want {
		i := strings.Index(rest, w)
		if i < 0 {
			t.Fatalf("%q not found in order in:\n%s", w, out)
		}
		rest = rest[i+len(w):]
	}
}

func TestFormatPlain(t *testing.T) {
	if got := errs.Format(errors.New("boom")); got != "error: boom" {
		t.Errorf("got %q", got)
	}
	out := errs.Format(&errs.Error{Code: "M1201", Message: "file not found"})
	if out != "error[M1201]: file not found" {
		t.Errorf("got %q", out)
	}
	// wrapped *Error is still found
	w := fmt.Errorf("ctx: %w", &errs.Error{Code: "M1201", Message: "x"})
	if !strings.HasPrefix(errs.Format(w), "error[M1201]: x") {
		t.Errorf("wrapped: %q", errs.Format(w))
	}
}

func TestErrorString(t *testing.T) {
	e := &errs.Error{Code: "M5201", Message: "part failed", Help: "ignored"}
	if e.Error() != "M5201 part failed" {
		t.Errorf("got %q", e.Error())
	}
}

func TestFormatGutterWidth(t *testing.T) {
	cases := []struct {
		name string
		err  *errs.Error
		want string
	}{
		{
			name: "2-digit line with source",
			err: &errs.Error{
				Code:    "M3012",
				Message: "test error",
				File:    "test.yaml",
				Line:    41,
				Col:     13,
				Source:  "some source line",
			},
			want: "error[M3012]: test error\n   ┌─ test.yaml:41:13\n   │\n41 │ some source line\n   │",
		},
		{
			name: "1-digit line with source",
			err: &errs.Error{
				Code:    "M3012",
				Message: "test error",
				File:    "test.yaml",
				Line:    7,
				Col:     13,
				Source:  "some source line",
			},
			want: "error[M3012]: test error\n   ┌─ test.yaml:7:13\n   │\n 7 │ some source line\n   │",
		},
		{
			name: "File-only error (no line or source)",
			err: &errs.Error{
				Code:    "M1201",
				Message: "file not found",
				File:    "missing.yaml",
			},
			want: "error[M1201]: file not found\n   ┌─ missing.yaml",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := errs.Format(c.err)
			if got != c.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, c.want)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{&errs.Error{Code: "M3020"}, 5},
		{&errs.Error{Code: "M1301"}, 5},
		{&errs.Error{Code: "M2101"}, 5},
		{&errs.Error{Code: "M5201"}, 1},
		{errors.New("x"), 1},
		{fmt.Errorf("w: %w", &errs.Error{Code: "M3020"}), 5},
	}
	for _, c := range cases {
		if got := errs.ExitCode(c.err); got != c.want {
			t.Errorf("ExitCode(%v) = %d, want %d", c.err, got, c.want)
		}
	}
}

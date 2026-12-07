package errs_test

import (
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

func TestExplain_EveryCodeHasPage(t *testing.T) {
	for _, in := range errs.All() {
		page, ok := errs.Explain(in.Code)
		if !ok {
			t.Errorf("%s: no explain page (internal/errs/explain/%s.md)", in.Code, in.Code)
			continue
		}
		lines := strings.Split(page, "\n")
		if want := in.Code + "  " + in.Title; lines[0] != want {
			t.Errorf("%s: line 1 = %q, want %q", in.Code, lines[0], want)
		}
		if len(lines) < 3 || lines[1] != "" || lines[2] == "" {
			t.Errorf("%s: want a blank line then a paragraph after the title", in.Code)
		}
		if !strings.Contains(page, "\nFix\n") {
			t.Errorf("%s: no Fix section", in.Code)
		}
		for i, l := range lines {
			if len([]rune(l)) > 80 {
				t.Errorf("%s: line %d is over 80 columns", in.Code, i+1)
			}
		}
	}
}

func TestExplain_EveryPageHasCode(t *testing.T) {
	for _, code := range errs.PageCodes() {
		if _, ok := errs.Lookup(code); !ok {
			t.Errorf("explain/%s.md has no registered code", code)
		}
	}
}

func TestExplain_Normalize(t *testing.T) {
	for _, in := range []string{"M3012", "m3012", "3012", " m3012 "} {
		if _, ok := errs.Explain(in); !ok {
			t.Errorf("Explain(%q) not found", in)
		}
	}
	if _, ok := errs.Explain("M9999"); ok {
		t.Error("M9999 found")
	}
	if a, ok := errs.AreaOf("M6101"); !ok || a.Name != "agents" {
		t.Errorf("AreaOf: %+v", a)
	}
}

package errs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

// caretOf returns the line after the source line of Human(e).
func caretOf(t *testing.T, e *errs.Error) string {
	t.Helper()
	lines := strings.Split(errs.Human(e), "\n")
	for i, l := range lines {
		if strings.Contains(l, " │ ") && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	t.Fatalf("no source line in:\n%s", strings.Join(lines, "\n"))
	return ""
}

// TestHuman_Caret pins the caret art for spec §29.2's source line. The
// spec's own art disagrees with itself (col 13, carets at 19); here col 23
// and span 5 put the carets under "plann".
func TestHuman_Caret(t *testing.T) {
	e := errs.New("M3012", `unknown node "plann" in expression`).
		At("review.mill.yaml", 41, 23).WithSpan(5).
		Src("      show: ${{ nodes.plann.item.plan }}").Suggest("nodes.plan")
	got := []byte(errs.Human(e) + "\n")
	path := filepath.Join("testdata", "caret.txt")
	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/errs/ -update)", err)
	}
	if string(got) != string(want) {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	src, caret := "      show: ${{ nodes.plann.item.plan }}", caretOf(t, e)
	if i := strings.Index(caret, "^"); strings.Index(src, "plann") != i-len("   │ ") || strings.Count(caret, "^") != 5 {
		t.Errorf("carets not under plann: %q", caret)
	}
}

func TestHuman_CaretTab(t *testing.T) {
	e := errs.New("M3001", "unknown key").At("p.yaml", 3, 3).Src("\t\tx: 1").WithSpan(1)
	if got, want := caretOf(t, e), "   │ \t\t^"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHuman_CaretMultibyte(t *testing.T) {
	// "é" and "日" are 2 and 3 bytes but one terminal column each.
	src := "é日: ${{ nodes.zz }}"
	col := strings.Index(src, "zz") + 1
	e := errs.New("M3012", "unknown node").At("p.yaml", 3, col).Src(src).WithSpan(2)
	if got, want := caretOf(t, e), "   │ "+strings.Repeat(" ", 14)+"^^"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// A span over multibyte runes counts runes, not bytes.
	e = errs.New("M3001", "unknown key").At("p.yaml", 3, 1).Src(src).WithSpan(len("é日"))
	if got, want := caretOf(t, e), "   │ ^^"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHuman_CaretPastEnd(t *testing.T) {
	e := errs.New("M3001", "unknown key").At("p.yaml", 3, 3).Src("  ab").WithSpan(10)
	if got, want := caretOf(t, e), "   │   ^^"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// A column past the end puts one caret at the end of the line.
	e = errs.New("M3001", "unknown key").At("p.yaml", 3, 9).Src("  ab").WithSpan(3)
	if got, want := caretOf(t, e), "   │   "+"  ^"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHuman_NoSourceNoCaret(t *testing.T) {
	for _, e := range []*errs.Error{
		errs.New("M3001", "unknown key").At("p.yaml", 3, 3).WithSpan(4),
		errs.New("M3001", "unknown key").At("p.yaml", 0, 0).Src("  abcd").WithSpan(4),
		errs.New("M3001", "unknown key").At("p.yaml", 3, 0).Src("  abcd").WithSpan(4),
	} {
		if got := errs.Human(e); strings.Contains(got, "^") {
			t.Errorf("caret without source or column:\n%s", got)
		}
	}
}

func TestWarning_Header(t *testing.T) {
	e := errs.New("M3030", `port "false" of node "t" is not read by any node`).At("p.yaml", 4, 3).Src("  t:").WithSpan(1)
	w, h := errs.Warning(e), errs.Human(e)
	if !strings.HasPrefix(w, `warning[M3030]: port "false"`) {
		t.Errorf("header: %s", w)
	}
	if strings.TrimPrefix(w, "warning") != strings.TrimPrefix(h, "error") {
		t.Errorf("rest differs:\n%s\nvs\n%s", w, h)
	}
}

func TestJSON_Span(t *testing.T) {
	with := string(errs.JSON(errs.New("M3001", "unknown key").At("p.yaml", 3, 3).WithSpan(4)))
	if !strings.Contains(with, `"col":3,"span":4`) {
		t.Errorf("span missing: %s", with)
	}
	without := string(errs.JSON(errs.New("M3001", "unknown key").At("p.yaml", 3, 3)))
	if strings.Contains(without, "span") {
		t.Errorf("span present when unset: %s", without)
	}
}

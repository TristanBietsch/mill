package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/term"

	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// fakeTerminal makes every *os.File a w×h terminal for the test.
func fakeTerminal(t *testing.T, w, h int, rawErr error) {
	t.Helper()
	oi, os_, om, or := isTerminal, termSize, makeRaw, restoreTTY
	t.Cleanup(func() { isTerminal, termSize, makeRaw, restoreTTY = oi, os_, om, or })
	isTerminal = func(int) bool { return true }
	termSize = func(int) (int, int, error) { return w, h, nil }
	makeRaw = func(int) (*term.State, error) { return &term.State{}, rawErr }
	restoreTTY = func(int, *term.State) error { return nil }
}

// streams returns stdin holding in, and stdout and stderr files, all *os.File.
func streams(t *testing.T, in string) (stdin, stdout, stderr *os.File) {
	t.Helper()
	dir := t.TempDir()
	open := func(name, s string) *os.File {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	return open("in", in), open("out", ""), open("err", "")
}

func contents(t *testing.T, f *os.File) string {
	t.Helper()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// On a terminal smaller than the diagram, render opens the pager on the
// alternate screen and quits on q; the width is the terminal's.
func TestRender_PagerOnTerminal(t *testing.T) {
	fakeTerminal(t, 30, 8, nil)
	t.Setenv("COLUMNS", "200") // the terminal's width wins
	in, out, errf := streams(t, "q")
	if code := Main([]string{"render", example}, in, out, errf); code != 0 {
		t.Fatalf("exit %d: %s", code, contents(t, errf))
	}
	s := contents(t, out)
	if !strings.HasPrefix(s, "\x1b[?1049h") || !strings.HasSuffix(s, "\x1b[?1049l") || !strings.Contains(s, "arrows or hjkl") {
		t.Errorf("pager output = %q", s)
	}
	// Raw mode refused: print the whole diagram instead.
	fakeTerminal(t, 30, 8, errors.New("no raw mode"))
	in, out, errf = streams(t, "")
	if code := Main([]string{"render", example, "--no-color"}, in, out, errf); code != 0 || !strings.Contains(contents(t, out), "◇ tests") {
		t.Errorf("fallback: exit %d, %q", code, contents(t, out))
	}
}

// A run on a terminal sizes the live diagram from stderr.
func TestRun_LiveSizeFromTerminal(t *testing.T) {
	fakeTerminal(t, 100, 40, nil)
	if w, h, ok := stderrSize(core.IO{Err: os.Stderr}); !ok || w != 100 || h != 40 {
		t.Errorf("size = %d×%d %v", w, h, ok)
	}
	if !stdoutTTY(core.IO{Out: os.Stdout}) {
		t.Error("stdout should count as a terminal")
	}
	// cut leaves a short bar alone.
	if got := cut("abc", 10); got != "abc" {
		t.Errorf("cut = %q", got)
	}
}

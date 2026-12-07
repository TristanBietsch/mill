package mermaid

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

var update = flag.Bool("update", false, "rewrite the .golden and .err files")

// TestGolden_OK: every v1 form parses, prints canonically, and the canonical
// form parses to the same AST and prints to the same bytes.
func TestGolden_OK(t *testing.T) {
	files, _ := filepath.Glob("testdata/ok/*.mmd")
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, in := range files {
		t.Run(filepath.Base(in), func(t *testing.T) {
			f, err := Parse(in, read(t, in))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got := Print(f)
			golden := strings.TrimSuffix(in, ".mmd") + ".golden"
			if *update {
				write(t, golden, got)
			}
			if want := read(t, golden); !bytes.Equal(got, want) {
				t.Errorf("print:\n%s\nwant:\n%s", got, want)
			}
			roundTrip(t, f, got)
		})
	}
}

// TestGolden_Err: every rejected form gives its code at the right line:col,
// with the file and the source line.
func TestGolden_Err(t *testing.T) {
	files, _ := filepath.Glob("testdata/err/*.mmd")
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, in := range files {
		t.Run(filepath.Base(in), func(t *testing.T) {
			src := read(t, in)
			_, err := Parse(in, src)
			var e *errs.Error
			if !errors.As(err, &e) {
				t.Fatalf("want a coded error, got %v", err)
			}
			got := fmt.Sprintf("%s %d:%d\n", e.Code, e.Where.Line, e.Where.Col)
			want := strings.TrimSuffix(in, ".mmd") + ".err"
			if *update {
				write(t, want, []byte(got))
			}
			if w := string(read(t, want)); got != w {
				t.Errorf("got %q (%s), want %q", got, e.Message, w)
			}
			lines := strings.Split(strings.TrimSuffix(string(src), "\n"), "\n")
			if e.Where.File != in || (e.Where.Line <= len(lines) && e.Where.Source != strings.TrimSuffix(lines[e.Where.Line-1], "\r")) {
				t.Errorf("where = %+v: want the file and the source line", e.Where)
			}
		})
	}
}

// FuzzParse: Parse never panics, every error has a position, and whatever
// parses round-trips through Print.
func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob("testdata/*/*.mmd")
	for _, in := range files {
		src, err := os.ReadFile(in)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		ast, err := Parse("f.mmd", src)
		if err != nil {
			var e *errs.Error
			if !errors.As(err, &e) || e.Where.Line < 1 || e.Where.Col < 1 {
				t.Fatalf("error without a position: %#v", err)
			}
			return
		}
		roundTrip(t, ast, Print(ast))
	})
}

func roundTrip(t *testing.T, want *File, printed []byte) {
	t.Helper()
	again, err := Parse("canonical.mmd", printed)
	if err != nil {
		t.Fatalf("canonical form does not parse: %v\n%s", err, printed)
	}
	if !reflect.DeepEqual(strip(again), strip(want)) {
		t.Fatalf("parse(print(x)) != x\n%s", printed)
	}
	if p2 := Print(again); !bytes.Equal(p2, printed) {
		t.Fatalf("print is not idempotent:\n%s\nthen:\n%s", printed, p2)
	}
}

// strip returns a copy of f without positions, which Print changes.
func strip(f *File) *File {
	c := *f
	c.Body = stripScope(f.Body)
	return &c
}

func stripScope(s Scope) Scope {
	out := Scope{Trailing: s.Trailing}
	for _, it := range s.Items {
		switch it := it.(type) {
		case *Node:
			n := *it
			n.Pos = Pos{}
			out.Items = append(out.Items, &n)
		case *Subgraph:
			g := *it
			g.Pos, g.Body = Pos{}, stripScope(it.Body)
			out.Items = append(out.Items, &g)
		}
	}
	for _, e := range s.Edges {
		c := *e
		c.Pos = Pos{}
		out.Edges = append(out.Edges, &c)
	}
	return out
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

package errscheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

// allowed maps a code range to the layers that may create it (errors.md §2).
// M0xxx may be created anywhere.
var allowed = map[string]string{
	"M1": "367",
	"M2": "23567",
	"M3": "2",
	"M4": "45",
	"M5": "5",
	"M6": "5",
	"M7": "056",
	"M8": "5",
	"M9": "245",
}

var codeRe = regexp.MustCompile(`^M\d{4}$`)

// input is everything the checks look at, so fixtures can be built in memory.
type input struct {
	registered []string
	used       map[string][]string // code → package dirs that mention it
	pages      []string
	goldens    map[string]bool // "M1201.txt", "M1201.json"
	layerOf    func(pkg string) (string, bool)
	exceptions map[string]bool // "pkg code"
}

// check returns one line per problem, each starting with its check id.
func check(in input) []string {
	var out []string
	reg := map[string]bool{}
	for _, c := range in.registered {
		reg[c] = true
	}
	for code, pkgs := range in.used {
		if !reg[code] {
			out = append(out, fmt.Sprintf("E1 %s is used in %s but not registered in internal/errs/codes.go", code, pkgs[0]))
			continue
		}
		layers, ranged := allowed[code[:2]]
		for _, pkg := range pkgs {
			if !ranged || in.exceptions[pkg+" "+code] {
				continue
			}
			l, ok := in.layerOf(pkg)
			if !ok {
				out = append(out, fmt.Sprintf("E5 %s: package %s has no layer in internal/archtest/layers.txt", code, pkg))
			} else if !strings.Contains(layers, l) {
				out = append(out, fmt.Sprintf("E5 %s is created in %s (L%s); its range allows layers %s (errors.md §2)", code, pkg, l, layers))
			}
		}
	}
	pages := map[string]bool{}
	for _, p := range in.pages {
		pages[p] = true
		if !reg[p] {
			out = append(out, fmt.Sprintf("E4 internal/errs/explain/%s.md has no registered code", p))
		}
	}
	for _, code := range in.registered {
		if len(in.used[code]) == 0 {
			out = append(out, fmt.Sprintf("E2 %s is registered but never used", code))
		}
		if !pages[code] {
			out = append(out, fmt.Sprintf("E3 %s has no explain page internal/errs/explain/%s.md", code, code))
		}
		for _, ext := range []string{".txt", ".json"} {
			if !in.goldens[code+ext] {
				out = append(out, fmt.Sprintf("E3 %s has no golden internal/errs/testdata/golden/%s%s", code, code, ext))
			}
		}
	}
	sort.Strings(out)
	return out
}

func TestCheck_Fixtures(t *testing.T) {
	layer := func(pkg string) (string, bool) {
		l, ok := map[string]string{"internal/pipeline": "2", "internal/engine": "4", "internal/surface/cli": "7"}[pkg]
		return l, ok
	}
	clean := func() input {
		return input{
			registered: []string{"M1201", "M3012"},
			used:       map[string][]string{"M1201": {"internal/surface/cli"}, "M3012": {"internal/pipeline"}},
			pages:      []string{"M1201", "M3012"},
			goldens:    map[string]bool{"M1201.txt": true, "M1201.json": true, "M3012.txt": true, "M3012.json": true},
			layerOf:    layer,
			exceptions: map[string]bool{},
		}
	}
	if got := check(clean()); len(got) != 0 {
		t.Fatalf("clean input reports %v", got)
	}
	cases := []struct {
		name string
		edit func(*input)
		want string
	}{
		{"used, not registered", func(in *input) { in.used["M4101"] = []string{"internal/engine"} },
			"E1 M4101 is used in internal/engine"},
		{"registered, never used", func(in *input) { delete(in.used, "M3012") },
			"E2 M3012 is registered but never used"},
		{"no page", func(in *input) { in.pages = in.pages[:1] },
			"E3 M3012 has no explain page"},
		{"no golden", func(in *input) { delete(in.goldens, "M1201.json") },
			"E3 M1201 has no golden internal/errs/testdata/golden/M1201.json"},
		{"page without a code", func(in *input) { in.pages = append(in.pages, "M7001") },
			"E4 internal/errs/explain/M7001.md has no registered code"},
		{"wrong layer", func(in *input) { in.used["M3012"] = []string{"internal/engine"} },
			"E5 M3012 is created in internal/engine (L4)"},
		{"unmapped package", func(in *input) { in.used["M3012"] = []string{"internal/nowhere"} },
			"E5 M3012: package internal/nowhere has no layer"},
	}
	for _, c := range cases {
		in := clean()
		c.edit(&in)
		got := check(in)
		if len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
			t.Errorf("%s: got %v, want one problem starting %q", c.name, got, c.want)
		}
	}

	// An exception silences E5 for that package and code only.
	in := clean()
	in.used["M3012"] = []string{"internal/engine"}
	in.exceptions["internal/engine M3012"] = true
	if got := check(in); len(got) != 0 {
		t.Errorf("exception ignored: %v", got)
	}
}

func TestScan(t *testing.T) {
	used, err := scan("testdata/scan")
	if err != nil {
		t.Fatal(err)
	}
	// A literal counts wherever it sits: a constant, a call argument, a
	// helper's argument. Test files, testdata and non-codes do not count.
	want := map[string][]string{"M1201": {"a"}, "M3012": {"a", "b"}}
	if fmt.Sprint(used) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", used, want)
	}
}

// TestCheck_Module is the gate: the real module has no problems.
func TestCheck_Module(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	used, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	layerOf, err := loadLayers(filepath.Join(root, "internal", "archtest", "layers.txt"))
	if err != nil {
		t.Fatal(err)
	}
	exceptions, err := loadExceptions("exceptions.txt")
	if err != nil {
		t.Fatal(err)
	}
	var registered []string
	for _, in := range errs.All() {
		registered = append(registered, in.Code)
	}
	goldens := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join("..", "testdata", "golden"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		goldens[e.Name()] = true
	}
	for key := range exceptions {
		pkg, code, _ := strings.Cut(key, " ")
		if !contains(used[code], pkg) {
			t.Errorf("exceptions.txt: %s no longer creates %s; remove the line", pkg, code)
		}
	}
	for _, p := range check(input{
		registered: registered, used: used, pages: errs.PageCodes(),
		goldens: goldens, layerOf: layerOf, exceptions: exceptions,
	}) {
		t.Error(p)
	}
}

// scan returns, for every MXXXX string literal in the non-test Go files
// under root, the package directories (relative to root, slash-separated)
// that contain it. The registry file itself is skipped: being listed there
// is not a use.
func scan(root string) (map[string][]string, error) {
	seen := map[string]map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || name == "mockups" || name == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "internal/errs/codes.go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if s, err := strconv.Unquote(lit.Value); err == nil && codeRe.MatchString(s) {
				if seen[s] == nil {
					seen[s] = map[string]bool{}
				}
				seen[s][pkg] = true
			}
			return true
		})
		return nil
	})
	out := make(map[string][]string, len(seen))
	for code, pkgs := range seen {
		for p := range pkgs {
			out[code] = append(out[code], p)
		}
		sort.Strings(out[code])
	}
	return out, err
}

// loadLayers reads archtest's layers.txt: `<prefix> <layer>`, longest
// prefix wins.
func loadLayers(path string) (func(string) (string, bool), error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	prefixes := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(f[0], "#") || f[0] == "ext" {
			continue
		}
		prefixes[f[0]] = f[1]
	}
	return func(pkg string) (string, bool) {
		for p := pkg; p != "." && p != "/" && p != ""; p = filepath.ToSlash(filepath.Dir(p)) {
			if l, ok := prefixes[p]; ok {
				return l, true
			}
		}
		return "", false
	}, nil
}

// loadExceptions reads exceptions.txt into a set of "pkg code" keys.
func loadExceptions(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for i, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 || !codeRe.MatchString(f[1]) {
			return nil, fmt.Errorf("%s:%d: want `package code until reason`", path, i+1)
		}
		out[f[0]+" "+f[1]] = true
	}
	return out, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

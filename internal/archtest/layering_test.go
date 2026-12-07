package archtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func loadRules(t *testing.T) (layers, exceptions, milestone string) {
	t.Helper()
	return readFile(t, "layers.txt"), readFile(t, "exceptions.txt"),
		readFile(t, filepath.Join("..", "version", "milestone.txt"))
}

func newChecker(t *testing.T) *Checker {
	t.Helper()
	layers, exceptions, milestone := loadRules(t)
	c, err := NewChecker(layers, exceptions, milestone)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheck_Fixtures(t *testing.T) {
	// A fixture runs against the real layers.txt and milestone.txt, with no
	// exceptions unless the case sets them.
	tests := []struct {
		fixture    string
		exceptions *string
		real       bool // use the real exceptions.txt
		milestone  string
		want       []Violation // Check, From and To only; Msg is checked separately
	}{
		{fixture: "clean", real: true},
		{fixture: "a1-unmapped", want: []Violation{{Check: "A1", From: "internal/mystery"}}},
		{fixture: "a2-upward", want: []Violation{{Check: "A2", From: "internal/store", To: "internal/engine"}}},
		{fixture: "a3-closed-surface", want: []Violation{{Check: "A3", From: "internal/surface/cli", To: "internal/store"}}},
		{fixture: "a6-builtin-internals", want: []Violation{{Check: "A6", From: "internal/parts/builtin/sh", To: "internal/engine"}}},
		{fixture: "a8-impure-core", want: []Violation{
			{Check: "A8", From: "internal/core/ids", To: "github.com/google/uuid"},
			{Check: "A8", From: "internal/core/ids", To: "internal/clock"},
		}},
		{fixture: "a10-testutil-in-prod", want: []Violation{{Check: "A10", From: "internal/store", To: "internal/testutil/echoagent"}}},
		{fixture: "a4-store-imports-pipeline", want: []Violation{{Check: "A4", From: "internal/store", To: "internal/pipeline"}}},
		{fixture: "a7-config-imports-engine", want: []Violation{{Check: "A7", From: "internal/config", To: "internal/engine"}}},
		{fixture: "a9-unlisted-module", want: []Violation{{Check: "A9", From: "internal/store", To: "github.com/evil/lib"}}},
		{fixture: "a9-test-import-exempt"},
		{fixture: "a14-second-root", real: true, want: []Violation{{Check: "A14", From: "internal/gateway", To: "internal/engine + internal/parthost"}}},
		{fixture: "a11-stale-exception", exceptions: ptr(exLocalEngine), want: []Violation{{Check: "A11", From: "internal/surface/cli/local", To: "internal/engine"}}},
		{fixture: "a11-expired-exception", exceptions: ptr(exLocalEngine), milestone: "M2", want: []Violation{{Check: "A11", From: "internal/surface/cli/local", To: "internal/engine"}}},
		{fixture: "a11-expired-exception", exceptions: ptr(exLocalEngine), milestone: "M1"},
		{fixture: "a11-dash-never-expires", exceptions: ptr(strings.Replace(exLocalEngine, " M2 ", " - ", 1)), milestone: "M99"},
	}
	for _, tc := range tests {
		t.Run(tc.fixture+"/"+tc.milestone, func(t *testing.T) {
			layers, exceptions, milestone := loadRules(t)
			if !tc.real {
				exceptions = ""
			}
			if tc.exceptions != nil {
				exceptions = *tc.exceptions
			}
			if tc.milestone != "" {
				milestone = tc.milestone
			}
			c, err := NewChecker(layers, exceptions, milestone)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(filepath.Join("testdata", tc.fixture+".json"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			pkgs, err := decodePackages(f)
			if err != nil {
				t.Fatal(err)
			}
			got := c.Check(pkgs)
			var gotKeys []Violation
			for _, v := range got {
				if v.Msg == "" {
					t.Errorf("%s: violation has no next-step message", v)
				}
				gotKeys = append(gotKeys, Violation{Check: v.Check, From: v.From, To: v.To})
			}
			if !reflect.DeepEqual(gotKeys, tc.want) {
				t.Errorf("violations:\n got  %v\n want %v\n full: %v", gotKeys, tc.want, got)
			}
		})
	}
}

const exLocalEngine = "internal/surface/cli/local internal/engine M2 test\n"

func ptr(s string) *string { return &s }

func TestCheck_ViolationFormat(t *testing.T) {
	v := Violation{Check: "A2", From: "internal/store", To: "internal/engine", FromLayer: "L3", ToLayer: "L4", Msg: "move it down"}
	want := "A2 internal/store → internal/engine (L3 → L4): move it down"
	if got := v.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestCheck_ExceptionAllowsImport(t *testing.T) {
	layers, _, milestone := loadRules(t)
	pkgs := []Package{
		{ImportPath: modulePath + "/internal/surface/cli/local", Imports: []string{modulePath + "/internal/engine"}},
		{ImportPath: modulePath + "/internal/engine"},
	}
	without, err := NewChecker(layers, "", milestone)
	if err != nil {
		t.Fatal(err)
	}
	if got := without.Check(pkgs); len(got) != 1 || got[0].Check != "A3" {
		t.Fatalf("without exception: got %v, want one A3", got)
	}
	with, err := NewChecker(layers, exLocalEngine, milestone)
	if err != nil {
		t.Fatal(err)
	}
	if got := with.Check(pkgs); len(got) != 0 {
		t.Fatalf("with exception: got %v, want none", got)
	}
}

func TestNewChecker_RejectsBadRules(t *testing.T) {
	tests := map[string]struct{ layers, exceptions, milestone string }{
		"layer line without layer":   {"internal/errs\n", "", "M1"},
		"unknown layer":              {"internal/errs 9\n", "", "M1"},
		"duplicate prefix":           {"internal/errs 0\ninternal/errs 1\n", "", "M1"},
		"exception missing until":    {"internal/errs 0\n", "a b\n", "M1"},
		"exception without a reason": {"internal/errs 0\n", "a b M2\n", "M1"},
		"bad milestone":              {"internal/errs 0\n", "", "one"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := NewChecker(tc.layers, tc.exceptions, tc.milestone); err == nil {
				t.Error("NewChecker accepted bad rules")
			}
		})
	}
}

// TestLayering runs the checker on the real module. It passes trivially until
// packages exist, then enforces layers.md §8.1 on every commit.
func TestLayering(t *testing.T) {
	root := filepath.Join("..", "..")
	cmd := exec.CommandContext(t.Context(), "go", "list", "-json", "./...")
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -json ./...: %v\n%s", err, stderr.String())
	}
	pkgs, err := decodePackages(strings.NewReader(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list reported no packages")
	}
	for _, v := range newChecker(t).Check(pkgs) {
		t.Error(v)
	}
}

// ---------------------------------------------------------------------------
// The checker. It lives in this test file because it is test support: no
// production package may import archtest (check A10).
// ---------------------------------------------------------------------------

const modulePath = "github.com/TristanBietsch/mill"

// Package is the part of `go list -json` the checker reads. Imports lists the
// imports of non-test files only; test imports are exempt from every check
// (TestImports is decoded so a fixture can show that, and is never read).
type Package struct {
	ImportPath  string
	Imports     []string
	TestImports []string
}

// decodePackages reads the stream of JSON objects `go list -json` prints.
func decodePackages(r io.Reader) ([]Package, error) {
	var pkgs []Package
	dec := json.NewDecoder(r)
	for {
		var p Package
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

// Violation is one broken rule. From and To are import paths relative to the
// module (an external module keeps its full path).
type Violation struct {
	Check     string // A1, A2, ...
	From, To  string
	FromLayer string // "L3", "T", or "" when unknown
	ToLayer   string
	Msg       string // the next step, spec §29.1 rule 3
}

func (v Violation) String() string {
	var b strings.Builder
	b.WriteString(v.Check + " " + v.From)
	if v.To != "" {
		b.WriteString(" → " + v.To)
	}
	if v.FromLayer != "" && v.ToLayer != "" {
		fmt.Fprintf(&b, " (%s → %s)", v.FromLayer, v.ToLayer)
	}
	b.WriteString(": " + v.Msg)
	return b.String()
}

// layer is 0..7 for the stack and layerT for test support, which sits outside
// it: any test may import it, no production code may (A10).
type layer int

const layerT layer = -1

func (l layer) inStack() bool { return l != layerT }

func (l layer) String() string {
	if l == layerT {
		return "T"
	}
	return "L" + strconv.Itoa(int(l))
}

func parseLayer(s string) (layer, error) {
	if s == "T" {
		return layerT, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 7 {
		return 0, fmt.Errorf("layer %q is not 0-7 or T", s)
	}
	return layer(n), nil
}

type prefixLayer struct {
	prefix string
	layer  layer
}

type exception struct {
	from, to string
	until    string // "-" or "M<n>"
}

// Checker holds layers.txt, exceptions.txt and the current milestone.
type Checker struct {
	prefixes   []prefixLayer
	exceptions []exception
	ext        map[layer][]string // module prefixes each layer adds (layers.txt `ext` lines)
	milestone  int
}

var untilRe = regexp.MustCompile(`^(-|M\d+)$`)
var milestoneRe = regexp.MustCompile(`^M(\d+)$`)

// untilNumber returns n for "M<n>"; ok is false for "-" (never expires).
func untilNumber(until string) (n int, ok bool) {
	m := milestoneRe.FindStringSubmatch(until)
	if m == nil {
		return 0, false
	}
	n, _ = strconv.Atoi(m[1])
	return n, true
}

// NewChecker parses the contents of layers.txt, exceptions.txt and
// internal/version/milestone.txt (one line, `M<n>`).
func NewChecker(layersTxt, exceptionsTxt, milestoneTxt string) (*Checker, error) {
	c := &Checker{ext: map[layer][]string{}}
	m := milestoneRe.FindStringSubmatch(strings.TrimSpace(milestoneTxt))
	if m == nil {
		return nil, fmt.Errorf("milestone.txt: %q: want `M<number>`", strings.TrimSpace(milestoneTxt))
	}
	c.milestone, _ = strconv.Atoi(m[1])
	seen := map[string]bool{}
	for i, line := range ruleLines(layersTxt) {
		f := strings.Fields(line)
		if f[0] == "ext" { // third-party allowlist of one layer (A9); `-` means none
			if len(f) < 3 {
				return nil, fmt.Errorf("layers.txt: %q: want `ext <layer> <modules...>`", line)
			}
			l, err := parseLayer(f[1])
			if err != nil {
				return nil, fmt.Errorf("layers.txt: %q: %w", line, err)
			}
			for _, mod := range f[2:] {
				if mod != "-" {
					c.ext[l] = append(c.ext[l], mod)
				}
			}
			continue
		}
		if len(f) != 2 {
			return nil, fmt.Errorf("layers.txt entry %d: %q: want `<prefix> <layer>`", i+1, line)
		}
		l, err := parseLayer(f[1])
		if err != nil {
			return nil, fmt.Errorf("layers.txt: %q: %w", line, err)
		}
		if seen[f[0]] {
			return nil, fmt.Errorf("layers.txt: duplicate prefix %q", f[0])
		}
		seen[f[0]] = true
		c.prefixes = append(c.prefixes, prefixLayer{f[0], l})
	}
	for _, line := range ruleLines(exceptionsTxt) {
		f := strings.Fields(line)
		if len(f) < 4 {
			return nil, fmt.Errorf("exceptions.txt: %q: want `from to until reason`", line)
		}
		if !untilRe.MatchString(f[2]) {
			return nil, fmt.Errorf("exceptions.txt: %q: until must be a milestone like M2, or -", line)
		}
		c.exceptions = append(c.exceptions, exception{from: f[0], to: f[1], until: f[2]})
	}
	return c, nil
}

// ruleLines returns the non-blank, non-comment lines.
func ruleLines(txt string) []string {
	var out []string
	for line := range strings.SplitSeq(txt, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// hasPrefix reports whether rel is prefix or lies below it, on path
// boundaries: internal/core matches internal/core/event, not internal/coreutil.
func hasPrefix(rel, prefix string) bool {
	return rel == prefix || strings.HasPrefix(rel, prefix+"/")
}

func hasAnyPrefix(rel string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return hasPrefix(rel, p) })
}

// layerOf returns the layer of the longest matching prefix.
func (c *Checker) layerOf(rel string) (layer, bool) {
	best, found := prefixLayer{}, false
	for _, p := range c.prefixes {
		if hasPrefix(rel, p.prefix) && (!found || len(p.prefix) > len(best.prefix)) {
			best, found = p, true
		}
	}
	return best.layer, found
}

func (c *Checker) excepted(from, to string) bool {
	return slices.ContainsFunc(c.exceptions, func(e exception) bool {
		return hasPrefix(from, e.from) && hasPrefix(to, e.to)
	})
}

// moduleRel returns the module-relative path of an import path in this module.
func moduleRel(importPath string) (string, bool) {
	return strings.CutPrefix(importPath, modulePath+"/")
}

// isStdlib reports whether an import path belongs to the standard library:
// its first element has no dot.
func isStdlib(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

// Check runs A1-A4, A6-A11 and A14 over pkgs. Violations come sorted by
// package, import, then check, so output is stable.
func (c *Checker) Check(pkgs []Package) []Violation {
	out := c.checkExceptions(pkgs)
	for _, p := range pkgs {
		from, ok := moduleRel(p.ImportPath)
		if !ok {
			from = p.ImportPath
		}
		fl, mapped := c.layerOf(from)
		if !ok || !mapped {
			out = append(out, Violation{Check: "A1", From: from,
				Msg: "add its prefix to internal/archtest/layers.txt (layers.md §5)"})
			continue
		}
		for _, imp := range p.Imports {
			out = append(out, c.checkImport(from, fl, imp)...)
		}
		out = append(out, c.checkRoot(from, p.Imports)...)
	}
	slices.SortStableFunc(out, func(a, b Violation) int {
		return strings.Compare(a.From+"\x00"+a.To+"\x00"+a.Check, b.From+"\x00"+b.To+"\x00"+b.Check)
	})
	return out
}

// checkRoot is A14: only composition roots wire the engine to the part host.
func (c *Checker) checkRoot(from string, imports []string) []Violation {
	if hasAnyPrefix(from, "internal/surface/cli/local", "internal/daemon/boot", "internal/assemble") {
		return nil
	}
	has := func(prefix string) bool {
		return slices.ContainsFunc(imports, func(imp string) bool {
			to, ok := moduleRel(imp)
			return ok && hasPrefix(to, prefix)
		})
	}
	if !has("internal/engine") || !has("internal/parthost") {
		return nil
	}
	return []Violation{{Check: "A14", From: from, To: "internal/engine + internal/parthost",
		Msg: "only daemon/boot, assemble and surface/cli/local construct the engine with a part host (CA ch. 26)"}}
}

// checkExceptions is A11: an exception must still be needed and not expired.
func (c *Checker) checkExceptions(pkgs []Package) []Violation {
	var out []Violation
	rel := func(p Package) string {
		r, _ := moduleRel(p.ImportPath)
		return r
	}
	for _, e := range c.exceptions {
		violate := func(msg string) {
			out = append(out, Violation{Check: "A11", From: e.from, To: e.to, Msg: msg})
		}
		if n, ok := untilNumber(e.until); ok && n <= c.milestone {
			violate(fmt.Sprintf("expired: until %s, current milestone M%d; remove the import and the line from exceptions.txt", e.until, c.milestone))
			continue
		}
		targetExists, imported := false, false
		for _, p := range pkgs {
			if hasPrefix(rel(p), e.to) {
				targetExists = true
			}
			if hasPrefix(rel(p), e.from) && slices.ContainsFunc(p.Imports, func(imp string) bool {
				to, ok := moduleRel(imp)
				return ok && hasPrefix(to, e.to)
			}) {
				imported = true
			}
		}
		if targetExists && !imported {
			violate("stale: no such import exists any more; delete the line from exceptions.txt")
		}
	}
	return out
}

func (c *Checker) checkImport(from string, fl layer, imp string) []Violation {
	var out []Violation
	to, internal := moduleRel(imp)
	if !internal {
		to = imp
	}
	if hasPrefix(from, "internal/core") && !isStdlib(imp) && // A8
		(!internal || !hasAnyPrefix(to, "internal/errs", "internal/core")) {
		v := Violation{Check: "A8", From: from, To: to,
			Msg: "core is pure: it imports stdlib, errs and core only (layers.md §8.1 A8)"}
		if tl, ok := c.layerOf(to); internal && ok {
			v.FromLayer, v.ToLayer = fl.String(), tl.String()
		}
		out = append(out, v)
	}
	if !internal {
		if !isStdlib(imp) && !c.extAllowed(fl, imp) && !hasPrefix(from, "internal/core") { // A9; A8 already reports core
			out = append(out, Violation{Check: "A9", From: from, To: to, FromLayer: fl.String(),
				Msg: "add the module to this layer's `ext` line in internal/archtest/layers.txt, or drop the import (layers.md §3 rule 8)"})
		}
		return out
	}
	tl, mapped := c.layerOf(to)
	if !mapped { // the target is listed as a package itself, where A1 reports it
		return out
	}
	viol := func(check, msg string) Violation {
		return Violation{Check: check, From: from, To: to, FromLayer: fl.String(), ToLayer: tl.String(), Msg: msg}
	}
	if fl.inStack() && tl.inStack() && tl > fl && !c.excepted(from, to) { // A2
		out = append(out, viol("A2", "move the shared code down (layers.md §3) or add a port"))
	}
	if fl == 3 && tl == 2 { // A4
		out = append(out, viol("A4", "persistence sits below the language; move the shared type down to core (layers.md §2)"))
	}
	if hasPrefix(from, "internal/config") && // A7
		hasAnyPrefix(to, "internal/engine", "internal/parthost", "internal/trigger", "internal/plugins") {
		out = append(out, viol("A7", "config is data: take values from the composition root (layers.md §3 rule 5)"))
	}
	if fl == 7 && tl >= 3 && tl <= 6 && // A3
		!hasAnyPrefix(to, "internal/wire/client", "internal/daemonctl", "internal/config") &&
		!c.excepted(from, to) {
		out = append(out, viol("A3", "the surface reaches execution only through surface/cli/local (layers.md §3 rule 6)"))
	}
	if hasPrefix(from, "internal/parts/builtin") && builtinForbids(to, tl) { // A6
		out = append(out, viol("A6", "built-ins get runners, workspaces, secrets and storage through partproto.HostServices (layers.md §3 rule 4)"))
	}
	if !hasAnyPrefix(from, "internal/testutil", "internal/archtest") && // A10
		hasAnyPrefix(to, "internal/testutil", "internal/archtest") {
		out = append(out, viol("A10", "test helpers stay in tests; move the import into a _test.go file"))
	}
	return out
}

// extAllowed reports whether imp is in the ext list of layer fl or of a lower
// one. Layer T inherits every list.
func (c *Checker) extAllowed(fl layer, imp string) bool {
	for l, mods := range c.ext {
		if (fl == layerT || (l != layerT && l <= fl)) && hasAnyPrefix(imp, mods...) {
			return true
		}
	}
	return false
}

// builtinForbids reports whether a built-in may not import to (layer tl): any
// of L3, L4, L6, or an L5 package other than builtin/**, agents/** and luaapi.
func builtinForbids(to string, tl layer) bool {
	switch tl {
	case 3, 4, 6:
		return true
	case 5:
		return !hasAnyPrefix(to, "internal/parts/builtin", "internal/agents", "internal/luaapi")
	default:
		return false
	}
}

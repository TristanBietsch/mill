package errs_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/TristanBietsch/mill/internal/errs"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestNew_UnregisteredPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic for an unregistered code")
		}
	}()
	_ = errs.New("M9999", "nope")
}

func TestNew_ClassFromRegistry(t *testing.T) {
	e := errs.New("M1201", "pipeline %q not found", "x")
	if e.Class != errs.ClassNotFound || e.Message != `pipeline "x" not found` {
		t.Errorf("got class %q message %q", e.Class, e.Message)
	}
	if e.Error() != `M1201 pipeline "x" not found` {
		t.Errorf("Error() = %q", e.Error())
	}
	if got := errs.New("M5201", "x").WithClass(errs.ClassTransient).Class; got != errs.ClassTransient {
		t.Errorf("WithClass: %q", got)
	}
}

func TestWrap_UnwrapAndAs(t *testing.T) {
	root := errors.New("disk on fire")
	inner := errs.Wrap(root, "M5201", "part sh failed")
	wrapped := fmt.Errorf("node build: %w", fmt.Errorf("attempt 1: %w", inner))

	e, ok := errs.As(wrapped)
	if !ok || e.Code != "M5201" {
		t.Fatalf("As: %v %v", e, ok)
	}
	if !errors.Is(wrapped, root) {
		t.Error("errors.Is does not reach the root cause")
	}
}

func TestClassOf(t *testing.T) {
	if c := errs.ClassOf(errors.New("boom")); c != errs.ClassInternal {
		t.Errorf("plain: %q", c)
	}
	if c := errs.ClassOf(fmt.Errorf("x: %w", errs.New("M1301", "unknown flag"))); c != errs.ClassUser {
		t.Errorf("wrapped: %q", c)
	}
}

func TestRegistry_SortedUniqueTitlesFollowRules(t *testing.T) {
	all := errs.All()
	if !sort.SliceIsSorted(all, func(i, j int) bool { return all[i].Code < all[j].Code }) {
		t.Error("All() is not sorted")
	}
	classes := map[errs.Class]bool{}
	for _, c := range errs.Classes() {
		classes[c] = true
	}
	for _, in := range all {
		if len(in.Code) != 5 || in.Code[0] != 'M' {
			t.Errorf("%s: code is not M plus four digits", in.Code)
		}
		if !classes[in.Class] {
			t.Errorf("%s: unknown class %q", in.Code, in.Class)
		}
		checkHeadline(t, in.Code+" title", in.Title)
	}
}

// checkHeadline applies spec §29.1 rule 5. A headline may start with an
// uppercase acronym (YAML), a quote or a digit, but not a capitalized word.
func checkHeadline(t *testing.T, what, s string) {
	t.Helper()
	r := []rune(s)
	if len(r) == 0 || len(r) >= 100 {
		t.Errorf("%s: length %d, want 1..99: %q", what, len(r), s)
		return
	}
	if strings.HasSuffix(s, ".") {
		t.Errorf("%s: trailing period: %q", what, s)
	}
	if unicode.IsUpper(r[0]) && len(r) > 1 && unicode.IsLower(r[1]) {
		t.Errorf("%s: starts with a capitalized word: %q", what, s)
	}
}

func TestNearest(t *testing.T) {
	have := []string{"issue-to-pr", "morning-brief", "run", "runs"}
	if got := errs.Nearest("isue-to-pr", have); len(got) != 1 || got[0] != "issue-to-pr" {
		t.Errorf("typo: %v", got)
	}
	if got := errs.Nearest("rnu", have); len(got) == 0 || got[0] != "run" {
		t.Errorf("transposition: %v", got)
	}
	if got := errs.Nearest("zzzzzz", have); len(got) != 0 {
		t.Errorf("far: %v", got)
	}
	if got := errs.Nearest("a", []string{"b", "c", "d", "e"}); len(got) != 3 {
		t.Errorf("cap of three: %v", got)
	}
}

func TestExitCode_ByClass(t *testing.T) {
	want := map[errs.Class]int{
		errs.ClassUser: 5, errs.ClassNotFound: 2, errs.ClassAmbiguous: 3, errs.ClassConflict: 6,
		errs.ClassRefused: 6, errs.ClassUnreachable: 4, errs.ClassTransient: 1, errs.ClassRateLimited: 1,
		errs.ClassAuth: 1, errs.ClassTimeout: 7, errs.ClassBudget: 9, errs.ClassCancelled: 1,
		errs.ClassAgent: 1, errs.ClassInternal: 1,
	}
	if len(want) != len(errs.Classes()) {
		t.Fatalf("table has %d classes, Classes() has %d", len(want), len(errs.Classes()))
	}
	for c, code := range want {
		if got := errs.ExitCode(errs.New("M5201", "x").WithClass(c)); got != code {
			t.Errorf("%s: exit %d, want %d", c, got, code)
		}
	}
	if errs.ExitCode(nil) != 0 || errs.ExitCode(errors.New("boom")) != 1 {
		t.Error("nil must be 0 and a plain error 1")
	}
}

func TestHuman_PlainErrorBecomesInternal(t *testing.T) {
	got := errs.Human(errors.New("boom"))
	for _, w := range []string{"error[M0001]: internal error: this is a bug in mill", "caused by: boom", "mill explain M0001"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func TestHuman_Position(t *testing.T) {
	e := errs.New("M3012", `unknown node "plann" in expression`).
		At("p.mill.yaml", 41, 13).Src("      show: ${{ nodes.plann.item }}").
		Suggest("nodes.plan")
	want := strings.Join([]string{
		`error[M3012]: unknown node "plann" in expression`,
		`   ┌─ p.mill.yaml:41:13`,
		`   │`,
		`41 │       show: ${{ nodes.plann.item }}`,
		`   │             ^`,
		`  did you mean  nodes.plan`,
		`  help: mill explain M3012`,
	}, "\n")
	if got := errs.Human(e); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// One-digit line numbers keep the bar in the same column.
	one := errs.Human(errs.New("M3001", "unknown key").At("p.yaml", 7, 3).Src("  x: 1"))
	if !strings.Contains(one, "\n 7 │   x: 1\n") {
		t.Errorf("gutter:\n%s", one)
	}
}

func TestWrap_ChainRendersThreeLevels(t *testing.T) {
	l5 := errors.New("connection refused")
	l4 := errs.Wrap(l5, "M6300", "agent failed")
	l3 := errs.Wrap(l4, "M5201", "part agent failed")
	l2 := errs.Wrap(l3, "M5201", "node triage failed")
	top := errs.Wrap(l2, "M5201", "run stopped")

	got := errs.Human(top)
	want := []string{
		"error[M5201]: run stopped",
		"  caused by: node triage failed   [M5201]",
		"  caused by: part agent failed   [M5201]",
		"  caused by: agent failed   [M6300]",
		"  … 1 more",
	}
	for i, line := range strings.Split(got, "\n")[:len(want)] {
		if line != want[i] {
			t.Errorf("line %d: %q, want %q", i, line, want[i])
		}
	}
	if strings.Contains(got, "connection refused") {
		t.Errorf("fourth level shown:\n%s", got)
	}
}

// specObject is every field of spec §29.3.
type specObject struct {
	Code    string `json:"code"`
	Class   string `json:"class"`
	Message string `json:"message"`
	Where   struct {
		File     string `json:"file"`
		Line     int    `json:"line"`
		Col      int    `json:"col"`
		Pipeline string `json:"pipeline"`
		Node     string `json:"node"`
		Run      string `json:"run"`
		Part     string `json:"part"`
		Setting  string `json:"setting"`
	} `json:"where"`
	Suggestions []string        `json:"suggestions"`
	Help        []string        `json:"help"`
	Retryable   bool            `json:"retryable"`
	Cause       json.RawMessage `json:"cause"`
	Docs        string          `json:"docs"`
}

func TestJSON_ShapeMatchesSpec(t *testing.T) {
	e := errs.Wrap(errors.New("boom"), "M3012", `unknown node "plann" in expression`).
		At("p.mill.yaml", 41, 13).InNode("scope").Suggest("nodes.plan.item.plan").WithHelp("mill lint --fix")
	raw := errs.JSON(e)
	if bytes.ContainsRune(raw, '\n') {
		t.Error("JSON is not one line")
	}
	var got struct {
		Error specObject `json:"error"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	o := got.Error
	if o.Code != "M3012" || o.Class != "user" || o.Where.Line != 41 || o.Where.Node != "scope" ||
		len(o.Suggestions) != 1 || len(o.Help) != 1 || o.Retryable || o.Docs != "mill explain M3012" {
		t.Errorf("fields: %+v", o)
	}
	if string(o.Cause) != `{"message":"boom"}` {
		t.Errorf("cause: %s", o.Cause)
	}

	// Empty lists are [], a missing cause is null: scripts never see a missing key.
	bare := string(errs.JSON(errs.New("M1301", "unknown flag")))
	for _, w := range []string{`"suggestions":[]`, `"help":[]`, `"cause":null`, `"where":{}`} {
		if !strings.Contains(bare, w) {
			t.Errorf("missing %s in %s", w, bare)
		}
	}
	// A coded cause nests the same object.
	nested := string(errs.JSON(errs.Wrap(errs.New("M6300", "agent failed"), "M5201", "part failed")))
	if !strings.Contains(nested, `"cause":{"code":"M6300","class":"agent"`) {
		t.Errorf("nested cause: %s", nested)
	}
}

// TestGolden pins the human and JSON form of one sample per registered code
// (spec §29.11). Run with -update to rewrite the files.
func TestGolden(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range samples() {
		seen[e.Code] = true
		checkHeadline(t, e.Code+" sample", e.Message)
		for ext, got := range map[string][]byte{
			".txt":  []byte(errs.Human(e) + "\n"),
			".json": append(errs.JSON(e), '\n'),
		} {
			path := filepath.Join("testdata", "golden", e.Code+ext)
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("%s: %v (run go test ./internal/errs/ -update)", e.Code, err)
				continue
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs:\n got: %s\nwant: %s", path, got, want)
			}
		}
	}
	for _, in := range errs.All() {
		if !seen[in.Code] {
			t.Errorf("%s has no sample in samples_test.go", in.Code)
		}
	}
}

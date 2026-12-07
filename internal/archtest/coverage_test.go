package archtest

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Coverage floors (open-decisions D39, M1 plan F13). `make cover` runs the
// whole suite with -coverpkg=./... and hands the profile to TestCoverageFloors
// through MILL_COVERPROFILE. Plain `go test ./...` skips it.

var updateCoverage = flag.Bool("update", false, "rewrite coverage.txt from MILL_COVERPROFILE (never lowers a line)")

// layerFloors are D39's per-layer floors in percent.
var layerFloors = map[layer]float64{0: 85, 1: 95, 2: 85, 3: 85, 4: 85, 5: 75, 6: 75, 7: 70}

// pkgCover is the statement count of one package.
type pkgCover struct{ covered, total int }

func (p pkgCover) percent() float64 { return 100 * float64(p.covered) / float64(p.total) }

// parseProfile reads a `go test -coverprofile` file and sums statements per
// package (module-relative path). With -coverpkg a block appears once per test
// binary, so blocks are merged first: covered when any listing has count > 0.
// `set`, `count` and `atomic` modes all parse.
func parseProfile(r io.Reader) (map[string]pkgCover, error) {
	type block struct{ stmts, count int }
	blocks := map[string]block{}
	sc := bufio.NewScanner(r)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if mode, ok := strings.CutPrefix(line, "mode: "); ok {
				if mode != "set" && mode != "count" && mode != "atomic" {
					return nil, fmt.Errorf("coverage profile: unknown mode %q", mode)
				}
				continue
			}
			return nil, fmt.Errorf("coverage profile: first line %q is not `mode: ...`", line)
		}
		// file:startLine.startCol,endLine.endCol numStmt count
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("coverage profile: bad line %q", line)
		}
		stmts, err1 := strconv.Atoi(f[1])
		count, err2 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("coverage profile: bad numbers in %q", line)
		}
		b := blocks[f[0]]
		b.stmts = stmts
		b.count += count
		blocks[f[0]] = b
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if first {
		return nil, fmt.Errorf("coverage profile is empty")
	}
	out := map[string]pkgCover{}
	for key, b := range blocks {
		file, _, ok := strings.Cut(key, ":")
		if !ok {
			return nil, fmt.Errorf("coverage profile: bad block %q", key)
		}
		pkg := path.Dir(file)
		if rel, ok := moduleRel(pkg); ok {
			pkg = rel
		}
		p := out[pkg]
		p.total += b.stmts
		if b.count > 0 {
			p.covered += b.stmts
		}
		out[pkg] = p
	}
	return out, nil
}

// parseBaseline reads coverage.txt: `package percent` per line.
func parseBaseline(txt string) (map[string]int, error) {
	out := map[string]int{}
	for _, line := range ruleLines(txt) {
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("coverage.txt: %q: want `<package> <percent>`", line)
		}
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 0 || n > 100 {
			return nil, fmt.Errorf("coverage.txt: %q: percent must be a whole number 0-100", line)
		}
		if _, dup := out[f[0]]; dup {
			return nil, fmt.Errorf("coverage.txt: duplicate package %q", f[0])
		}
		out[f[0]] = n
	}
	return out, nil
}

// skipCoverage reports packages the floors do not cover: test support (layer
// T) and the cmd/* mains.
func skipCoverage(pkg string, l layer) bool {
	return l == layerT || hasPrefix(pkg, "cmd")
}

// checkCoverage returns one message per broken rule, sorted.
func checkCoverage(c *Checker, measured map[string]pkgCover, baseline map[string]int) []string {
	var out []string
	for _, pkg := range slices.Sorted(maps.Keys(measured)) {
		m := measured[pkg]
		l, ok := c.layerOf(pkg)
		if !ok {
			out = append(out, fmt.Sprintf("%s: no layer in layers.txt", pkg))
			continue
		}
		if skipCoverage(pkg, l) || m.total == 0 {
			continue
		}
		floor := layerFloors[l]
		pct := m.percent()
		if pct < floor {
			out = append(out, fmt.Sprintf("%s: %.1f%% is under the %s floor of %.0f%%; add direct tests", pkg, pct, l, floor))
		}
		base, ok := baseline[pkg]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s: no line in coverage.txt; run `make cover` with -update (go test ./internal/archtest -run TestCoverageFloors -update)", pkg))
		case pct < float64(base):
			out = append(out, fmt.Sprintf("%s: %.1f%% dropped under its baseline of %d%%", pkg, pct, base))
		}
	}
	for _, pkg := range slices.Sorted(maps.Keys(baseline)) {
		m, ok := measured[pkg]
		l, mapped := c.layerOf(pkg)
		switch {
		case !ok || m.total == 0:
			out = append(out, fmt.Sprintf("%s: coverage.txt line for a package with no measured statements; delete it", pkg))
		case mapped && float64(baseline[pkg]) < layerFloors[l]:
			out = append(out, fmt.Sprintf("%s: coverage.txt line %d%% is under the %s floor of %.0f%% (D39)", pkg, baseline[pkg], l, layerFloors[l]))
		}
	}
	return out
}

// updatedBaseline returns the new coverage.txt: each measured percent rounded
// down, never lower than the line it replaces. Skipped packages get no line.
func updatedBaseline(c *Checker, measured map[string]pkgCover, old map[string]int) map[string]int {
	out := map[string]int{}
	for pkg, m := range measured {
		if l, ok := c.layerOf(pkg); !ok || skipCoverage(pkg, l) || m.total == 0 {
			continue
		}
		out[pkg] = max(int(math.Floor(m.percent())), old[pkg])
	}
	return out
}

const baselineHeader = `# coverage.txt: package (relative to github.com/TristanBietsch/mill/) and its coverage baseline in whole percent.
# Floors per layer: open-decisions D39. A package may not drop under its line, and no line may sit under its layer's floor.
# Rewrite with: make cover, then MILL_COVERPROFILE=<profile> go test ./internal/archtest -run TestCoverageFloors -update
`

func formatBaseline(b map[string]int) string {
	var sb strings.Builder
	sb.WriteString(baselineHeader)
	for _, pkg := range slices.Sorted(maps.Keys(b)) {
		fmt.Fprintf(&sb, "%s %d\n", pkg, b[pkg])
	}
	return sb.String()
}

func TestCoverageFloors(t *testing.T) {
	profile := os.Getenv("MILL_COVERPROFILE")
	if profile == "" {
		t.Skip("MILL_COVERPROFILE not set; `make cover` sets it")
	}
	f, err := os.Open(profile) //nolint:gosec // the profile path comes from make cover
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	measured, err := parseProfile(f)
	if err != nil {
		t.Fatal(err)
	}
	c := newChecker(t)
	baseline, err := parseBaseline(readFile(t, "coverage.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if *updateCoverage {
		baseline = updatedBaseline(c, measured, baseline)
		if err := os.WriteFile("coverage.txt", []byte(formatBaseline(baseline)), 0o644); err != nil { //nolint:gosec // a tracked text file
			t.Fatal(err)
		}
	}
	for _, msg := range checkCoverage(c, measured, baseline) {
		t.Error(msg)
	}
}

func TestCoverageFloors_Synthetic(t *testing.T) {
	c, err := NewChecker("internal/errs 0\ninternal/engine 4\ninternal/testutil T\ncmd 7\n", "", "M1")
	if err != nil {
		t.Fatal(err)
	}
	// 1000 statements: 849 covered is 84.9 %, 850 is 85.0 %.
	l4 := func(covered int) map[string]pkgCover {
		return map[string]pkgCover{"internal/engine": {covered: covered, total: 1000}}
	}
	tests := []struct {
		name     string
		measured map[string]pkgCover
		baseline map[string]int
		want     string // substring of the one expected message; "" means none
	}{
		{"L4 at 84.9 fails", l4(849), map[string]int{"internal/engine": 85}, "under the L4 floor"},
		{"L4 at 85.0 passes", l4(850), map[string]int{"internal/engine": 85}, ""},
		{"unmapped package fails", map[string]pkgCover{"internal/mystery": {900, 1000}}, nil, "no layer"},
		{"baseline line under its floor fails", l4(900), map[string]int{"internal/engine": 80}, "line 80% is under the L4 floor"},
		{"stale line fails", l4(900), map[string]int{"internal/engine": 85, "internal/gone": 90}, "internal/gone: coverage.txt line for a package"},
		{"drop under baseline fails", l4(900), map[string]int{"internal/engine": 95}, "dropped under its baseline of 95%"},
		{"measured package without a line fails", l4(900), nil, "no line in coverage.txt"},
		{"test support is skipped", map[string]pkgCover{"internal/testutil": {0, 100}}, nil, ""},
		{"cmd is skipped", map[string]pkgCover{"cmd/mill": {0, 100}}, nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkCoverage(c, tc.measured, tc.baseline)
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("want no failure, got %v", got)
			case tc.want != "" && !slices.ContainsFunc(got, func(m string) bool { return strings.Contains(m, tc.want) }):
				t.Errorf("want a failure containing %q, got %v", tc.want, got)
			}
		})
	}
}

func TestUpdatedBaseline_NeverLowers(t *testing.T) {
	c, err := NewChecker("internal/engine 4\ninternal/testutil T\ncmd 7\n", "", "M1")
	if err != nil {
		t.Fatal(err)
	}
	measured := map[string]pkgCover{
		"internal/engine":   {covered: 8999, total: 10000}, // 89.99 rounds down to 89
		"internal/testutil": {covered: 1, total: 2},
	}
	got := updatedBaseline(c, measured, map[string]int{"internal/engine": 88})
	if want := map[string]int{"internal/engine": 89}; !maps.Equal(got, want) {
		t.Errorf("rise: got %v, want %v", got, want)
	}
	got = updatedBaseline(c, measured, map[string]int{"internal/engine": 92})
	if want := map[string]int{"internal/engine": 92}; !maps.Equal(got, want) {
		t.Errorf("never lowers: got %v, want %v", got, want)
	}
}

func TestParseBaseline_Rejects(t *testing.T) {
	for name, txt := range map[string]string{
		"no percent":   "internal/errs\n",
		"not a number": "internal/errs high\n",
		"over 100":     "internal/errs 101\n",
		"duplicate":    "internal/errs 90\ninternal/errs 91\n",
	} {
		if _, err := parseBaseline(txt); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCoverageProfile_Merge(t *testing.T) {
	const m = modulePath + "/internal/core/"
	// Two test binaries list the same blocks: a.go:1 is covered only by the
	// second, a.go:2 by neither. The package counts a.go:1 once, as covered.
	atomic := "mode: atomic\n" +
		m + "a.go:1.1,2.2 3 0\n" +
		m + "a.go:3.1,4.2 2 0\n" +
		m + "a.go:1.1,2.2 3 5\n" +
		m + "a.go:3.1,4.2 2 0\n" +
		m + "sub/b.go:1.1,2.2 4 1\n"
	got, err := parseProfile(strings.NewReader(atomic))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]pkgCover{
		"internal/core":     {covered: 3, total: 5},
		"internal/core/sub": {covered: 4, total: 4},
	}
	if !maps.Equal(got, want) {
		t.Errorf("atomic: got %v, want %v", got, want)
	}
	set := "mode: set\n" + m + "a.go:1.1,2.2 3 1\n" + m + "a.go:3.1,4.2 2 0\n"
	got, err = parseProfile(strings.NewReader(set))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]pkgCover{"internal/core": {covered: 3, total: 5}}; !maps.Equal(got, want) {
		t.Errorf("set: got %v, want %v", got, want)
	}
	for name, bad := range map[string]string{
		"empty":        "",
		"no mode":      m + "a.go:1.1,2.2 3 1\n",
		"unknown mode": "mode: weird\n",
		"bad line":     "mode: set\nnonsense\n",
		"bad numbers":  "mode: set\n" + m + "a.go:1.1,2.2 x 1\n",
	} {
		if _, err := parseProfile(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

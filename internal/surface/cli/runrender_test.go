package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runOnce runs pipeline p in a fresh data dir and returns the run's id.
func runOnce(t *testing.T, data, p string) string {
	t.Helper()
	t.Setenv("MILL_DATA_DIR", data)
	if code, _, stderr := runMain(t, "run", p); code != 0 {
		t.Fatalf("run %s: exit %d\n%s", p, code, stderr)
	}
	ids, err := os.ReadDir(filepath.Join(data, "runs"))
	if err != nil || len(ids) != 1 {
		t.Fatalf("want one run dir: %v %v", ids, err)
	}
	return ids[0].Name()
}

// `mill render <run>` draws the diagram the run used, frozen in its run
// dir, with each node's state (spec §17.1).
func TestRender_Run(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, stderr := runMain(t, "new", "p", "--from", "template:branch"); code != 0 {
		t.Fatal(stderr)
	}
	data := filepath.Join(t.TempDir(), "data")
	id := runOnce(t, data, "p")
	if fileThere(filepath.Join(data, "runs", id, "pipeline", "p.mmd")) == false ||
		fileThere(filepath.Join(data, "runs", id, "pipeline", "p.lua")) == false {
		t.Fatal("the run dir has no frozen copy of the pair")
	}
	// The pipeline changes after the run: the run's diagram does not.
	pd := filepath.Join(".mill", "pipelines", "p.mmd")
	if err := os.WriteFile(pd, []byte(strings.Replace(read(t, pd), "passed[passed]", "passed[renamed]", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{id, id[:8]} {
		code, out, stderr := runMain(t, "render", arg, "--width", "80")
		if code != 0 {
			t.Fatalf("render %s: exit %d\n%s", arg, code, stderr)
		}
		if !strings.Contains(out, "passed") || strings.Contains(out, "renamed") {
			t.Errorf("render %s is not the run's diagram:\n%s", arg, out)
		}
		// test and passed are done; failed never ran.
		if strings.Count(out, "✓") != 2 || strings.Count(out, "–") != 1 {
			t.Errorf("render %s: want 2 done and 1 skipped:\n%s", arg, out)
		}
		if !strings.Contains(stderr, "run "+id+" · p · done") {
			t.Errorf("render %s: no run line on stderr: %q", arg, stderr)
		}
	}
	// --store points somewhere else: the run is not there.
	if code, _, stderr := runMain(t, "render", id, "--store", t.TempDir()); code != 2 || !strings.Contains(stderr, "M1201") {
		t.Errorf("other store: exit %d, stderr %q", code, stderr)
	}
	// A pipeline name still wins over a run.
	if code, out, _ := runMain(t, "render", "p"); code != 0 || !strings.Contains(out, "renamed") {
		t.Errorf("render p: exit %d\n%s", code, out)
	}
}

// A run made before runs froze their pipeline cannot be drawn.
func TestRender_RunWithoutCopy(t *testing.T) {
	t.Chdir(t.TempDir())
	data := t.TempDir()
	t.Setenv("MILL_DATA_DIR", data)
	id := "0123456789abcdef0123456789abcdef"
	if err := os.MkdirAll(filepath.Join(data, "runs", id), 0o700); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runMain(t, "render", id)
	if code != 2 || !strings.Contains(stderr, "M1201") || !strings.Contains(stderr, "no copy of its pipeline") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

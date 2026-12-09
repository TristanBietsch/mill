package local_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

func TestReadPair_Errors(t *testing.T) {
	dir := t.TempDir()
	mmd := filepath.Join(dir, "p.mmd")
	if err := os.WriteFile(mmd, []byte("%% mill: 1\nflowchart TD\n    a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := local.Lint(mmd); code(t, err) != "M2130" {
		t.Errorf("no spec: %v", err)
	}
	// A spec that is a directory cannot be read: M2003, not M2130.
	if err := os.Mkdir(filepath.Join(dir, "p.lua"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := local.ReadPair(mmd, ""); code(t, err) != "M2003" {
		t.Errorf("unreadable spec: %v", err)
	}
	if _, err := local.ReadPair(mmd, filepath.Join(dir, "other.lua")); code(t, err) != "M1201" {
		t.Errorf("named spec missing: %v", err)
	}
	if _, err := local.ReadDiagram(dir); code(t, err) != "M2003" {
		t.Errorf("diagram is a directory: %v", err)
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("MILL_CONFIG_DIR", filepath.Join(dir, "cfg"))
	if got := local.Resolve("x.mmd"); got != "x.mmd" {
		t.Errorf("a path stays: %q", got)
	}
	if got := local.Resolve("sub/x"); got != "sub/x" {
		t.Errorf("a path stays: %q", got)
	}
	project := filepath.Join(".mill", "pipelines", "triage.mmd")
	if got := local.Resolve("triage"); got != project {
		t.Errorf("unknown name = %q, want the project path %q", got, project)
	}
	user := filepath.Join(dir, "cfg", "pipelines", "triage.mmd")
	if err := os.MkdirAll(filepath.Dir(user), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := local.Resolve("triage"); got != user {
		t.Errorf("user name = %q, want %q", got, user)
	}
	if err := os.MkdirAll(filepath.Dir(project), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(project, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := local.Resolve("triage"); got != project {
		t.Errorf("project shadows user: %q", got)
	}
}

func TestCheck_DiagramOnly(t *testing.T) {
	g, w, err := local.Check(local.Pair{Diagram: "d.mmd", DiagramSrc: []byte("%% mill: 1\nflowchart TD\n    a --> b\n")})
	if err != nil || g != nil || len(w) != 0 {
		t.Errorf("g=%v w=%v err=%v", g, w, err)
	}
	if _, _, err := local.Check(local.Pair{Diagram: "d.mmd", DiagramSrc: []byte("flowchart TD\n")}); code(t, err) != "M2110" {
		t.Errorf("err = %v", err)
	}
}

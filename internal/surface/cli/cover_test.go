package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// Error paths of the authoring commands that need a file system state.
func TestAuthor_FileErrors(t *testing.T) {
	hello, err := filepath.Abs("../../../examples/hello.mmd")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())

	// --width=N inline, and export to the current directory.
	if code, out, stderr := runMain(t, "render", "--width=60", hello); code != 0 || out == "" {
		t.Errorf("render: exit %d, %q", code, stderr)
	}
	writeProject(t, "p", "%% mill: 1\nflowchart TD\n    a\n", `return { nodes = { a = { uses = "sh" } } }`)
	if code, _, stderr := runMain(t, "export", "p"); code != 0 || !fileThere("p.lua") {
		t.Errorf("export to .: exit %d, %q", code, stderr)
	}

	// fmt -w on a file it may not write.
	ro := filepath.Join(t.TempDir(), "ro.mmd")
	if err := os.WriteFile(ro, []byte("%% mill: 1\nflowchart TD\n  a\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runMain(t, "fmt", "-w", ro); code != 6 || !strings.Contains(stderr, "M2003") {
		t.Errorf("fmt -w read-only: exit %d, %q", code, stderr)
	}

	// --scope user with no way to find the config dir.
	t.Setenv("MILL_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if code, _, stderr := runMain(t, "new", "x", "--scope", "user"); code != 6 || !strings.Contains(stderr, "M2003") {
		t.Errorf("no config dir: exit %d, %q", code, stderr)
	}

	// The pipelines directory cannot be made: .mill is a file.
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".mill", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runMain(t, "new", "x"); code != 6 || !strings.Contains(stderr, "M2003") {
		t.Errorf("mkdir: exit %d, %q", code, stderr)
	}
}

func fileThere(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// The editor gets the process's own streams when they are files.
func TestEdit_FileStreams(t *testing.T) {
	writeProject(t, "p", "%% mill: 1\nflowchart TD\n    a\n", `return { nodes = { a = { uses = "sh" } } }`)
	t.Setenv("VISUAL", "true") // exits at once, saving nothing
	files := make([]*os.File, 3)
	for i := range files {
		f, err := os.Create(filepath.Join(t.TempDir(), "s"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		files[i] = f
	}
	if code := Main([]string{"edit", "p"}, files[0], files[1], files[2]); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// With a terminal, a run whose diagram is missing draws nothing.
func TestRun_LiveMissingFile(t *testing.T) {
	old := stderrSize
	stderrSize = func(core.IO) (int, int, bool) { return 100, 40, true }
	t.Cleanup(func() { stderrSize = old })
	code, _, stderr := runMain(t, "run", filepath.Join(t.TempDir(), "nope.mmd"))
	if code != 2 || strings.Contains(stderr, "\x1b[") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if _, _, ok := old(core.IO{Err: &strings.Builder{}}); ok {
		t.Error("a buffer is not a terminal")
	}
}

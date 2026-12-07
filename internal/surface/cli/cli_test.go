package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/TristanBietsch/mill/internal/surface/cli"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"mill": func() {
			os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
		},
	})
}

func TestScript(t *testing.T) {
	examples, err := filepath.Abs("../../../examples")
	if err != nil {
		t.Fatal(err)
	}
	// The echo agent is built once and put on PATH by scripts that need it.
	echoBin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(echoBin, "mill-echo-agent"),
		"github.com/TristanBietsch/mill/internal/testutil/echoagent")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build echo agent: %v\n%s", err, out)
	}
	testscript.Run(t, testscript.Params{
		Dir: "testdata/script",
		Setup: func(e *testscript.Env) error {
			// Runs never touch the real data dir.
			e.Setenv("MILL_DATA_DIR", e.WorkDir+"/data")
			e.Setenv("EXAMPLES", examples)
			e.Setenv("ECHOBIN", echoBin)
			return nil
		},
	})
}

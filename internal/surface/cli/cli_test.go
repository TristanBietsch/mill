package cli_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
	"go.uber.org/goleak"

	"github.com/TristanBietsch/mill/internal/surface/cli"
)

// leakCheck runs the package's tests, then fails it when a goroutine leaked.
// testscript.Main calls Run only in the test process, never in the re-exec'd
// mill subprocesses, so those are not checked.
type leakCheck struct{ m *testing.M }

func (l leakCheck) Run() int {
	code := l.m.Run()
	if code == 0 {
		if err := goleak.Find(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return code
}

func TestMain(m *testing.M) {
	testscript.Main(leakCheck{m}, map[string]func(){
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

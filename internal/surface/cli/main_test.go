package cli

import (
	"bytes"
	"strings"
	"testing"
)

func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestMainVersion(t *testing.T) {
	code, stdout, stderr := runMain(t, "--version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if want := "mill 0.0.0-dev\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestMainUnknownCommand(t *testing.T) {
	code, stdout, stderr := runMain(t, "nope")
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty (errors go to stderr)", stdout)
	}
	if want := `error[M1306]: unknown command "nope"`; !strings.HasPrefix(stderr, want) {
		t.Errorf("stderr = %q, want prefix %q", stderr, want)
	}
}

func TestMainRunStub(t *testing.T) {
	code, stdout, stderr := runMain(t, "run")
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "not implemented") {
		t.Errorf("stderr = %q, want it to say \"not implemented\"", stderr)
	}
}

func TestMainNoArgs(t *testing.T) {
	code, _, stderr := runMain(t)
	if code != 5 {
		t.Fatalf("exit code = %d, want 5", code)
	}
	if !strings.HasPrefix(stderr, "error[M1306]") {
		t.Errorf("stderr = %q, want an M1306 error", stderr)
	}
}

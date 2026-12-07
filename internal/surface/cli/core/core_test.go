package core_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

func newIO(asJSON bool) (core.IO, *bytes.Buffer, *bytes.Buffer) {
	var out, errw bytes.Buffer
	return core.IO{Out: &out, Err: &errw, JSON: asJSON}, &out, &errw
}

func TestFail_Human(t *testing.T) {
	o, out, errw := newIO(false)
	code := o.Fail(errs.New("M1201", "pipeline file not found").At("x.mill.yaml", 0, 0))
	if code != 2 {
		t.Errorf("exit %d, want 2 (not_found)", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out)
	}
	if !strings.HasPrefix(errw.String(), "error[M1201]: pipeline file not found\n") || !strings.HasSuffix(errw.String(), "\n") {
		t.Errorf("stderr = %q", errw)
	}
}

func TestIO_WarnKeepsExit(t *testing.T) {
	o, out, errw := newIO(false)
	o.Warn(errs.New("M3030", "port %q of node %q is not read by any node", "false", "t").At("p.yaml", 4, 3).Src("  t:"))
	if out.Len() != 0 || !strings.HasPrefix(errw.String(), "warning[M3030]: ") || !strings.HasSuffix(errw.String(), "\n") {
		t.Errorf("stdout %q stderr %q", out, errw)
	}
	// A warning is not a failure: the next error still decides the exit code.
	if code := o.Fail(errs.New("M1201", "pipeline file not found")); code != 2 {
		t.Errorf("exit %d after a warning, want 2", code)
	}
}

func TestFail_JSONOnStdout(t *testing.T) {
	o, out, errw := newIO(true)
	if code := o.Fail(errs.New("M1301", `unknown flag "--x"`)); code != 5 {
		t.Errorf("exit %d, want 5", code)
	}
	if errw.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errw)
	}
	var got struct {
		Error struct{ Code, Class string } `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if got.Error.Code != "M1301" || got.Error.Class != "user" || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("stdout = %q", out)
	}
}

func TestFail_UncodedBecomesInternal(t *testing.T) {
	o, _, errw := newIO(false)
	if code := o.Fail(errors.New("boom")); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	for _, w := range []string{"error[M0001]: internal error: this is a bug in mill", "caused by: boom"} {
		if !strings.Contains(errw.String(), w) {
			t.Errorf("missing %q in %q", w, errw)
		}
	}
}

func TestLine_NoHTMLEscape(t *testing.T) {
	o, out, _ := newIO(false)
	if err := o.Line(map[string]string{"a": "<b>&"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\"a\":\"<b>&\"}\n" {
		t.Errorf("got %q", out)
	}
}

package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

func TestRun_PipelineNotFromStdin(t *testing.T) {
	code, _, stderr := runMain(t, "run", "-")
	if code != 5 || !strings.Contains(stderr, "M1312") || !strings.Contains(stderr, "stdin is for items") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

// keys returns one key per Read, as a raw-mode terminal does.
type keys []string

func (k *keys) Read(p []byte) (int, error) {
	if len(*k) == 0 {
		return 0, io.EOF
	}
	n := copy(p, (*k)[0])
	*k = (*k)[1:]
	return n, nil
}

func TestPan(t *testing.T) {
	src := "%% mill: 1\nflowchart LR\n    a[one] --> b[two] --> c[three] --> d[four] --> e[five]\n"
	f, err := mermaid.Parse("p.mmd", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	d, err := render.Layout(graphOf(f), 20)
	if err != nil {
		t.Fatal(err)
	}
	k := keys{"l", "\x1b[C", "j", "h", "\x1b[A", "\x1b[B", "k", "\x1b[D", "x", "q"}
	var out bytes.Buffer
	if code := pan(core.IO{In: &k, Out: &out}, d, nil, true, 30, 6); code != 0 {
		t.Fatalf("exit %d", code)
	}
	s := out.String()
	if !strings.Contains(s, " 8,0 of ") || !strings.Contains(s, " 16,0 of ") || !strings.Contains(s, "arrows or hjkl") {
		t.Errorf("pan output lacks the moves or the bar:\n%q", s)
	}
	// Input ends without q: the loop stops too.
	k = keys{"l"}
	if code := pan(core.IO{In: &k, Out: &bytes.Buffer{}}, d, nil, false, 30, 6); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestAuthor_ArgErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"import"}, 5, "M1308"},
		{[]string{"import", "a.mmd", "b.mmd"}, 5, "M1312"},
		{[]string{"import", "--scop", "user"}, 5, "M1301"},
		{[]string{"import", "nope.mmd"}, 2, "M1201"},
		{[]string{"export"}, 5, "M1308"},
		{[]string{"export", "--dri"}, 5, "M1301"},
		{[]string{"edit"}, 5, "M1308"},
		{[]string{"edit", "--x"}, 5, "M1301"},
		{[]string{"new", "--x"}, 5, "M1301"},
		{[]string{"fmt", "--x"}, 5, "M1301"},
		{[]string{"fmt"}, 5, "M1308"},
		{[]string{"validate", "--x"}, 5, "M1301"},
	}
	for _, c := range cases {
		code, _, stderr := runMain(t, c.args...)
		if code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%v: exit %d, stderr %q; want %d and %s", c.args, code, stderr, c.code, c.want)
		}
	}
}

// preview reports each kind of problem a save can bring.
func TestPreview(t *testing.T) {
	dir := t.TempDir()
	mmd := filepath.Join(dir, "p.mmd")
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var errOut bytes.Buffer
	o := core.IO{Err: &errOut}
	write("p.mmd", "%% mill: 1\nflowchart TD\n    a\n")
	preview(o, mmd) // no spec file yet
	if !strings.Contains(errOut.String(), "M2130") || !strings.Contains(errOut.String(), "┌ a") {
		t.Errorf("no spec:\n%s", errOut.String())
	}
	errOut.Reset()
	write("p.lua", `return { nodes = { a = { uses = "sh", with = { run = "echo" } } } }`)
	preview(o, mmd)
	if !strings.HasSuffix(errOut.String(), "ok\n") {
		t.Errorf("clean:\n%s", errOut.String())
	}
	errOut.Reset()
	write("p.mmd", "%% mill: 1\nflowchart TD\n    a[oops\n")
	preview(o, mmd)
	if !strings.Contains(errOut.String(), "M2110") {
		t.Errorf("bad diagram:\n%s", errOut.String())
	}
	errOut.Reset()
	preview(o, filepath.Join(dir, "gone.mmd"))
	if !strings.Contains(errOut.String(), "M1201") {
		t.Errorf("gone:\n%s", errOut.String())
	}
	if mtime(filepath.Join(dir, "gone.mmd")) != 0 {
		t.Error("mtime of a missing file is not 0")
	}
}

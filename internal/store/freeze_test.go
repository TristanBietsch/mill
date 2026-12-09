package store

import (
	"os"
	"path/filepath"
	"testing"
)

// Freeze copies the pipeline into <run dir>/pipeline/, files 0600.
func TestFreeze(t *testing.T) {
	d, _ := newDir(t)
	if err := d.Freeze(map[string][]byte{"p.mmd": []byte("m"), "p.lua": []byte("l")}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"p.mmd": "m", "p.lua": "l"} {
		p := filepath.Join(d.Path, "pipeline", name)
		b, err := os.ReadFile(p)
		if err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm() != fileMode {
			t.Errorf("%s: mode %v", name, fi.Mode().Perm())
		}
	}
	// A name that would leave the directory is refused.
	if err := d.Freeze(map[string][]byte{"../x": nil}); err == nil {
		t.Error("../x accepted")
	}
}

func TestFreeze_DirIsAFile(t *testing.T) {
	d, _ := newDir(t)
	if err := os.WriteFile(filepath.Join(d.Path, "pipeline"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.Freeze(map[string][]byte{"p.mmd": nil}); err == nil {
		t.Error("no error when pipeline/ is a file")
	}
}

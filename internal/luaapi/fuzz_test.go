package luaapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
)

// FuzzLoad: any bytes load to a Spec or to a positioned, coded error, never
// a panic or a plain error, and loading twice gives the same result.
func FuzzLoad(f *testing.F) {
	files, _ := filepath.Glob("testdata/*/*.lua")
	for _, p := range files {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(b)
		}
	}
	f.Add([]byte(`return { nodes = { a = { uses = "sh", with = { run = "echo ${{ inputs.x }}" } } } }`))
	f.Add([]byte(`local t = {} for i = 1, 3 do t["n" .. i] = { uses = "sh" } end return { nodes = t }`))
	lim := Limits{Instructions: 20_000, Memory: 16 << 20, Timeout: time.Second}
	codes := map[string]bool{codeLua: true, codeUnknown: true, codeMissing: true, codeValue: true}
	f.Fuzz(func(t *testing.T, src []byte) {
		s, err := load(context.Background(), "f.lua", src, lim)
		if err != nil {
			e, ok := errs.As(err)
			if !ok || !codes[e.Code] || e.Where.File != "f.lua" || e.Where.Line < 0 || e.Where.Col < 0 {
				t.Fatalf("bad error %#v", err)
			}
			return
		}
		a, err := json.Marshal(view(s))
		if err != nil {
			t.Fatal(err)
		}
		s2, err := load(context.Background(), "f.lua", src, lim)
		if err != nil {
			// A limit hit on the second run only is timing; anything else is not.
			if e, _ := errs.As(err); e == nil || e.Code != codeLua {
				t.Fatalf("second load: %v", err)
			}
			return
		}
		if b, _ := json.Marshal(view(s2)); string(a) != string(b) {
			t.Fatalf("not deterministic:\n%s\n%s", a, b)
		}
	})
}

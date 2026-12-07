package luaapi

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
	"go.uber.org/goleak"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// view is a Spec as golden JSON: durations and retry policies as text.
func view(s *Spec) any {
	type node struct {
		Node
		Timeout string `json:",omitempty"`
		Retry   any    `json:",omitempty"`
	}
	nodes := make([]node, 0, len(s.Nodes))
	for _, n := range s.Nodes {
		v := node{Node: n}
		if n.Timeout != 0 {
			v.Timeout = n.Timeout.String()
		}
		if n.Retry != nil {
			on := make([]string, len(n.Retry.On))
			for i, m := range n.Retry.On {
				on[i] = m.String()
			}
			v.Retry = map[string]any{"max": n.Retry.Max, "backoff": n.Retry.Backoff.String(), "on": on}
		}
		nodes = append(nodes, v)
	}
	return map[string]any{"description": s.Description, "inputs": s.Inputs, "outputs": s.Outputs,
		"budget": s.Budget, "nodes": nodes}
}

func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil { //nolint:gosec // path is a testdata glob match
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/luaapi -update)", err)
	}
	if string(want) != string(got) {
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

func TestGood(t *testing.T) {
	files, _ := filepath.Glob("testdata/good/*.lua")
	if len(files) == 0 {
		t.Fatal("no testdata/good/*.lua")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			s, err := Load(context.Background(), f, src)
			if err != nil {
				t.Fatalf("Load: %s", errs.Human(err))
			}
			if s.Path != f {
				t.Errorf("Path = %q", s.Path)
			}
			b, err := json.MarshalIndent(view(s), "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			golden(t, strings.TrimSuffix(f, ".lua")+".json", append(b, '\n'))
		})
	}
}

var want = regexp.MustCompile(`^-- want: (M\d{4}) (\d+):(\d+)`)

func TestBad(t *testing.T) {
	files, _ := filepath.Glob("testdata/bad/*.lua")
	if len(files) == 0 {
		t.Fatal("no testdata/bad/*.lua")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			w := want.FindStringSubmatch(string(src))
			if w == nil {
				t.Fatal("first line must be -- want: <code> <line>:<col>")
			}
			_, err = load(context.Background(), f, src, testLimits)
			e, ok := errs.As(err)
			if !ok {
				t.Fatalf("Load = %v, want an *errs.Error", err)
			}
			got := e.Code + " " + itoa(e.Where.Line) + ":" + itoa(e.Where.Col)
			if got != w[1]+" "+w[2]+":"+w[3] {
				t.Errorf("got %s, want %s %s:%s\n%s", got, w[1], w[2], w[3], errs.Human(err))
			}
			if e.Where.File != f || e.Where.Source == "" {
				t.Errorf("Where = %+v, want file %s and a source line", e.Where, f)
			}
			golden(t, strings.TrimSuffix(f, ".lua")+".txt", []byte(errs.Human(err)))
		})
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// testLimits keep the runaway cases fast under the race detector.
var testLimits = Limits{Instructions: 100_000, Memory: 32 << 20, Timeout: 2 * time.Second}

func TestSandboxRefuses(t *testing.T) {
	cases := map[string]string{
		"os":         `return os.execute("true")`,
		"io":         `return io.open("/etc/passwd")`,
		"require":    `return require("x")`,
		"package":    `return package.loaded`,
		"load":       `return load("return 1")()`,
		"loadstring": `return loadstring("return 1")()`,
		"dofile":     `return dofile("/etc/passwd")`,
		"loadfile":   `return loadfile("/etc/passwd")`,
		"debug":      `return debug.getinfo(1)`,
		"getmeta":    `return getmetatable("")`,
		"setmeta":    `return setmetatable({}, {})`,
		"rawset":     `rawset(_G, "os", 1) return {}`,
		"pcall":      `return pcall(error)`,
		"coroutine":  `return coroutine.create(print)`,
		"print":      `print("x") return {}`,
		"gsub":       `return { nodes = { a = { uses = ("x"):gsub("x", "y") } } }`,
		"random":     `return { n = math.random() }`,
		"rep":        `return { pipeline = { description = string.rep("x", 2^21) } }`,
		"loop":       `while true do end`,
		"recursion":  `local function f() return f() end return f()`,
		"deep":       `local function f(n) return 1 + f(n) end return f(1)`,
		"memory":     `local t = {} for i = 1, 1e9 do t[i] = ("x"):rep(1000) .. i end`,
		"doubling":   `local s = "x" for i = 1, 64 do s = s .. s end`,
		"function":   `return { nodes = { a = { uses = "sh", with = { f = function() end } } } }`,
		"ret-func":   `return print`,
		// from the sandbox review
		"shared":    `local t = {1} for i = 1, 40 do t = {t, t} end return { nodes = { a = { uses = "sh", with = { x = t } } } }`,
		"far-index": `local t = {} t[33554432] = 1 return { nodes = { a = { uses = "sh", with = { x = t } } } }`,
		"insert":    `local t = {} table.insert(t, 33554431, 1) return { nodes = { a = { uses = "sh", with = { x = t } } } }`,
		"nesting":   "return " + strings.Repeat("{", 20000) + strings.Repeat("}", 20000),
		"big":       "return {} --" + strings.Repeat("x", 1<<20),
		"addr":      `return { nodes = { a = { uses = tostring({}) } } }`,
		"err-table": `error({})`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now() //nolint:forbidigo // the test measures the sandbox's own time limit
			_, err := load(context.Background(), "x.lua", []byte(src), testLimits)
			e, ok := errs.As(err)
			if !ok || e.Code != codeLua {
				t.Fatalf("got %v, want %s", err, codeLua)
			}
			if d := time.Since(start); d > testLimits.Timeout+time.Second { //nolint:forbidigo // as above
				t.Errorf("took %v", d)
			}
			t.Log(errs.Human(err))
		})
	}
}

func TestLimitsMessages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		name, src, want string
		lim             Limits
		ctx             context.Context
	}{
		{"instructions", "while true do end", "ran past its limit of 100000 instructions", testLimits, context.Background()},
		{"memory", `local s = ("x"):rep(2^20) local t = {} for i = 1, 1e6 do t[i] = s .. i end`, "used more than 1 MiB",
			Limits{Instructions: 1e9, Memory: 1 << 20, Timeout: 5 * time.Second}, context.Background()},
		{"timeout", "while true do end", "time limit of 50ms",
			Limits{Instructions: 1e12, Memory: 1 << 40, Timeout: 50 * time.Millisecond}, context.Background()},
		{"cancel", "while true do end", "was cancelled", testLimits, ctx},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := load(c.ctx, "x.lua", []byte(c.src), c.lim) //nolint:contextcheck // the case's own context
			e, ok := errs.As(err)
			if !ok || e.Code != codeLua || !strings.Contains(e.Message, c.want) || e.Where.Line != 1 {
				t.Fatalf("got %v at %+v, want %s %q on line 1", err, e.Where, codeLua, c.want)
			}
		})
	}
}

// The line comes from the failing frame, not from text passed to error().
func TestErrorLine(t *testing.T) {
	for src, line := range map[string]int{
		"local a = 1\nerror('boom', 0)":              2,
		"local a = 1\n\nerror('x.lua:7: forged', 0)": 3,
		"local a = 1\nerror({})":                     2,
	} {
		_, err := load(context.Background(), "x.lua", []byte(src), testLimits)
		if e, ok := errs.As(err); !ok || e.Where.Line != line || e.Where.Col != 1 {
			t.Errorf("%q: got %v at %+v, want line %d col 1", src, err, e.Where, line)
		}
	}
}

// A plain error never escapes Load: every failure is coded.
func TestLoadErrorsAreCoded(t *testing.T) {
	for _, src := range []string{"", "return", "return 1", "x =", "return {}, {}", "\x00"} {
		_, err := Load(context.Background(), "x.lua", []byte(src))
		if _, ok := errs.As(err); !ok {
			t.Errorf("%q: %v", src, err)
		}
	}
}

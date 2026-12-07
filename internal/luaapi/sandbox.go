// Package luaapi evaluates Lua in mill's sandboxes. Today that is one: the
// data-only sandbox that loads a pipeline's node spec file (<name>.lua,
// spec §7.1, §19.5, §19.7) into plain Go values.
package luaapi

import (
	"context"
	"errors"
	"fmt"
	"runtime/metrics"
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"
)

// Limits caps one evaluation of a spec file (§19.5).
type Limits struct {
	Instructions int64         // VM instructions
	Memory       uint64        // bytes the process allocates while the file runs
	Timeout      time.Duration // wall clock
}

// DefaultLimits are generous for a data file and small for a machine.
var DefaultLimits = Limits{Instructions: 1_000_000, Memory: 32 << 20, Timeout: 2 * time.Second}

const (
	maxString = 1 << 20 // longest string one call to rep, format or table.concat may build
	// maxConcat is the most values one `..` chain may join. Memory is checked
	// between instructions, so one chain can pass Limits.Memory by up to this factor.
	maxConcat = 8
)

// gopher-lua fills an array up to a far index with nils in one instruction
// (t[33554432] = 1 allocates gigabytes). luaapi is its only user in mill.
func init() { lua.MaxArrayIndex = 1 << 16 }

// A sandbox refusal that ends the run. Each carries the reason shown to the user.
var (
	errInstructions = errors.New("instruction limit")
	errMemory       = errors.New("memory limit")
)

// meter is the VM's context. gopher-lua calls Done before every instruction,
// so counting those calls is an instruction budget, and reading the
// allocation counter there caps memory between instructions.
type meter struct {
	context.Context
	lim    Limits
	n      int64
	base   uint64
	sample []metrics.Sample
	err    error
	closed chan struct{}
}

func newMeter(parent context.Context, lim Limits) *meter {
	m := &meter{Context: parent, lim: lim, closed: make(chan struct{}),
		sample: []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}}
	close(m.closed)
	m.base = m.allocs()
	return m
}

func (m *meter) allocs() uint64 {
	metrics.Read(m.sample)
	if m.sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return m.sample[0].Value.Uint64()
}

func (m *meter) Done() <-chan struct{} {
	if m.err != nil {
		return m.closed
	}
	m.n++
	switch {
	case m.n > m.lim.Instructions:
		m.err = errInstructions
	case m.allocs()-m.base > m.lim.Memory:
		// shortcut: the counter is process-wide, so another goroutine allocating
		// during the load counts too; move the load to a child process if that bites.
		m.err = errMemory
	default:
		return m.Context.Done()
	}
	return m.closed
}

func (m *meter) Err() error {
	if m.err != nil {
		return m.err
	}
	return m.Context.Err()
}

// The base functions a spec file keeps. Everything else in _G goes:
// load, loadstring, dofile, loadfile, require, module, getfenv, setfenv,
// getmetatable, setmetatable, raw*, pcall, xpcall, print, collectgarbage,
// newproxy.
var keepBase = map[string]bool{
	"assert": true, "error": true, "ipairs": true, "next": true, "pairs": true,
	"select": true, "tonumber": true, "tostring": true, "type": true, "unpack": true,
	"_G": true, "_VERSION": true,
}

// Library functions a spec file may not call, with why.
var refused = map[string]string{
	"string.find":     "pattern matching has no time bound",
	"string.match":    "pattern matching has no time bound",
	"string.gmatch":   "pattern matching has no time bound",
	"string.gfind":    "pattern matching has no time bound",
	"string.gsub":     "pattern matching has no time bound",
	"string.dump":     "a spec file has no functions to dump",
	"math.random":     "a spec file must give the same result every time",
	"math.randomseed": "a spec file must give the same result every time",
}

// newState builds a VM with only string, table, math and keepBase, and a
// _G that refuses unknown names.
func newState() *lua.LState {
	ls := lua.NewState(lua.Options{SkipOpenLibs: true, CallStackSize: 200, RegistrySize: 256 * 20})
	for _, lib := range []struct {
		name string
		open lua.LGFunction
	}{{lua.BaseLibName, lua.OpenBase}, {lua.StringLibName, lua.OpenString},
		{lua.TabLibName, lua.OpenTable}, {lua.MathLibName, lua.OpenMath}} {
		ls.Push(ls.NewFunction(lib.open))
		ls.Push(lua.LString(lib.name))
		ls.Call(1, 0)
	}
	g := ls.G.Global
	var drop []lua.LValue
	g.ForEach(func(k, _ lua.LValue) {
		if s, ok := k.(lua.LString); !ok || !keepBase[string(s)] && !isLib(string(s)) {
			drop = append(drop, k)
		}
	})
	for _, k := range drop {
		g.RawSet(k, lua.LNil)
	}
	for name, why := range refused {
		lib, fn, _ := strings.Cut(name, ".")
		ls.GetGlobal(lib).(*lua.LTable).RawSetString(fn, ls.NewFunction(refuse(name, why)))
	}
	ls.SetGlobal("tostring", ls.NewFunction(capTostring(ls.GetGlobal("tostring").(*lua.LFunction))))
	str := ls.GetGlobal(lua.StringLibName).(*lua.LTable)
	str.RawSetString("rep", ls.NewFunction(capRep))
	str.RawSetString("format", ls.NewFunction(capFormat(str.RawGetString("format").(*lua.LFunction))))
	tab := ls.GetGlobal(lua.TabLibName).(*lua.LTable)
	tab.RawSetString("concat", ls.NewFunction(capConcat(tab.RawGetString("concat").(*lua.LFunction))))

	mt := ls.NewTable()
	mt.RawSetString("__index", ls.NewFunction(func(ls *lua.LState) int {
		ls.RaiseError("%s", unknownGlobal(ls.CheckAny(2).String()))
		return 0
	}))
	ls.SetMetatable(g, mt)
	return ls
}

func isLib(s string) bool {
	return s == lua.StringLibName || s == lua.TabLibName || s == lua.MathLibName
}

func unknownGlobal(name string) string {
	switch name {
	case "io", "os", "require", "package", "load", "loadstring", "loadfile", "dofile", "debug",
		"module", "print", "coroutine", "channel", "pcall", "xpcall", "getmetatable", "setmetatable",
		"rawget", "rawset", "rawequal", "getfenv", "setfenv", "collectgarbage", "newproxy":
		return "`" + name + "` is not available in a spec file: it holds data, with only string, table and math"
	}
	return "`" + name + "` is not defined"
}

func refuse(name, why string) lua.LGFunction {
	return func(ls *lua.LState) int {
		ls.RaiseError("`%s` is not available in a spec file: %s", name, why)
		return 0
	}
}

func tooLong(ls *lua.LState, fn string) {
	ls.RaiseError("`%s` would build text longer than %d bytes", fn, maxString)
}

// capTostring refuses tables and functions, whose text is a memory address
// that would differ on every run.
func capTostring(orig *lua.LFunction) lua.LGFunction {
	return func(ls *lua.LState) int {
		switch ls.CheckAny(1).(type) {
		case *lua.LTable, *lua.LFunction, *lua.LUserData, *lua.LState:
			ls.RaiseError("`tostring` takes text, numbers, booleans and nil in a spec file")
		}
		return call(ls, orig)
	}
}

// capRep is string.rep with a length cap.
func capRep(ls *lua.LState) int {
	s, n := ls.CheckString(1), ls.CheckInt64(2)
	if n > 0 && int64(len(s)) > maxString/n {
		tooLong(ls, "string.rep")
	}
	if n <= 0 || s == "" {
		ls.Push(lua.LString(""))
		return 1
	}
	ls.Push(lua.LString(strings.Repeat(s, int(n))))
	return 1
}

// capFormat refuses widths and precisions over two digits, as C Lua does,
// and results that could pass maxString.
func capFormat(orig *lua.LFunction) lua.LGFunction {
	return func(ls *lua.LState) int {
		f := ls.CheckString(1)
		size := len(f)
		for i := 0; i < len(f); i++ {
			if f[i] != '%' {
				continue
			}
			digits := 0
			for i++; i < len(f) && strings.IndexByte("-+ #0123456789.", f[i]) >= 0; i++ {
				if f[i] >= '0' && f[i] <= '9' {
					if digits++; digits > 2 {
						ls.RaiseError("`string.format`: width or precision too long")
					}
				} else {
					digits = 0
				}
			}
			size += 100
		}
		for i := 2; i <= ls.GetTop(); i++ {
			if s, ok := ls.Get(i).(lua.LString); ok {
				size += 2 * len(s) // %q can double it
			}
		}
		if size > maxString {
			tooLong(ls, "string.format")
		}
		return call(ls, orig)
	}
}

// capConcat is table.concat with a length cap.
func capConcat(orig *lua.LFunction) lua.LGFunction {
	return func(ls *lua.LState) int {
		t := ls.CheckTable(1)
		sep := len(ls.OptString(2, ""))
		size := 0
		t.ForEach(func(_, v lua.LValue) {
			if s, ok := v.(lua.LString); ok {
				size += len(s)
			}
			size += sep + 24 // a number's text, a separator
		})
		if size > maxString {
			tooLong(ls, "table.concat")
		}
		return call(ls, orig)
	}
}

// call runs a Go library function on the current arguments.
func call(ls *lua.LState, fn *lua.LFunction) int {
	n := ls.GetTop()
	ls.Insert(fn, 1)
	ls.Call(n, lua.MultRet)
	return ls.GetTop()
}

// failure is a Lua error with the line it happened on (0 when unknown).
type failure struct {
	line, col int
	tok, msg  string // tok: the token a syntax error is near
}

// run compiles and runs src in a fresh sandbox and returns its results.
func run(ctx context.Context, path string, src []byte, lim Limits) (lua.LValue, int, *failure) {
	chunk, err := parse.Parse(strings.NewReader(string(src)), path)
	if err != nil {
		var pe *parse.Error
		if errors.As(err, &pe) {
			msg := pe.Message
			if pe.Token != "" {
				msg += " near " + strconv.Quote(pe.Token)
			}
			line := max(pe.Pos.Line, 0)
			return nil, 0, &failure{line: line, col: pe.Pos.Column, tok: pe.Token, msg: "Lua syntax error: " + msg}
		}
		return nil, 0, &failure{msg: "Lua syntax error: " + err.Error()}
	}
	proto, err := lua.Compile(chunk, path)
	if err != nil {
		return nil, 0, &failure{line: lineOf(path, err.Error()), msg: "Lua compile error: " + trimWhere(path, err.Error())}
	}
	if f := checkConcat(proto); f != nil {
		return nil, 0, f
	}
	ls := newState()
	defer ls.Close()
	tctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	m := newMeter(tctx, lim)
	ls.SetContext(m) //nolint:contextcheck // m wraps tctx, which derives from ctx
	ls.Push(ls.NewFunctionFromProto(proto))
	if err := ls.PCall(0, lua.MultRet, nil); err != nil {
		msg, line := err.Error(), 0
		var ae *lua.ApiError
		if errors.As(err, &ae) {
			if _, ok := ae.Object.(lua.LString); ok {
				msg = ae.Object.String()
			} else {
				msg = "the spec file raised an error that is not text" // a table's text is its address
			}
			line = traceLine(path, ae.StackTrace)
		}
		if line == 0 {
			line = lineOf(path, msg)
		}
		msg = trimWhere(path, msg)
		switch {
		case errors.Is(m.err, errInstructions):
			msg = fmt.Sprintf("the spec file ran past its limit of %d instructions", lim.Instructions)
		case errors.Is(m.err, errMemory):
			msg = fmt.Sprintf("the spec file used more than %d MiB", lim.Memory>>20)
		case errors.Is(tctx.Err(), context.DeadlineExceeded):
			msg = "the spec file ran past its time limit of " + lim.Timeout.String()
		case ctx.Err() != nil:
			msg = "loading the spec file was cancelled"
		}
		return nil, 0, &failure{line: line, msg: msg}
	}
	n := ls.GetTop()
	if n == 0 {
		return lua.LNil, 0, nil
	}
	return ls.Get(1), n, nil
}

// checkConcat refuses `..` chains of more than maxConcat values: memory is
// checked between instructions, so one instruction may only grow it so far.
func checkConcat(p *lua.FunctionProto) *failure {
	for pc, inst := range p.Code {
		if int(inst>>26) != lua.OP_CONCAT {
			continue
		}
		b, c := int(inst&0x1ff), int(inst>>9)&0x1ff
		if c-b+1 > maxConcat {
			line := 0
			if pc < len(p.DbgSourcePositions) {
				line = p.DbgSourcePositions[pc]
			}
			return &failure{line: line, msg: fmt.Sprintf(
				"a `..` chain joins %d values; the limit is %d (use table.concat)", c-b+1, maxConcat)}
		}
	}
	for _, sub := range p.FunctionPrototypes {
		if f := checkConcat(sub); f != nil {
			return f
		}
	}
	return nil
}

// traceLine is the line of the innermost Lua frame in a stack traceback,
// which a message passed to error() cannot forge.
func traceLine(path, trace string) int {
	for _, l := range strings.Split(trace, "\n") {
		if n := lineOf(path, strings.TrimSpace(l)); n > 0 {
			return n
		}
	}
	return 0
}

// lineOf reads the line from a "path:12: message" Lua error.
func lineOf(path, msg string) int {
	rest, ok := strings.CutPrefix(msg, path+":")
	if !ok {
		return 0
	}
	d, _, _ := strings.Cut(rest, ":")
	n, _ := strconv.Atoi(d)
	return n
}

// trimWhere drops the "path:12:" prefix and any stack traceback.
func trimWhere(path, msg string) string {
	if rest, ok := strings.CutPrefix(msg, path+":"); ok {
		if _, after, ok := strings.Cut(rest, ":"); ok {
			msg = after
		}
	}
	msg, _, _ = strings.Cut(msg, "\nstack traceback:")
	return strings.TrimSpace(msg)
}

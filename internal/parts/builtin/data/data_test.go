package data_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
	"github.com/TristanBietsch/mill/internal/parts/builtin/data"
)

// fields is a fake Evaluator: each field is a Go function of the item's
// decoded data.
type fields map[string]func(item map[string]any) (any, error)

func (f fields) Eval(field string, it core.Item) (any, error) {
	fn, ok := f[field]
	if !ok {
		return nil, nil
	}
	var m map[string]any
	_ = json.Unmarshal(it.Data, &m)
	return fn(m)
}

func (f fields) Source(field string) string {
	if _, ok := f[field]; ok {
		return "${{ " + field + " source }}"
	}
	return ""
}

func get(key string) func(map[string]any) (any, error) {
	return func(m map[string]any) (any, error) { return m[key], nil }
}

var in = conformance.Items(`{"n":1,"ok":true}`, `{"n":2,"ok":false}`, `{"n":3,"ok":true}`)

func call(t *testing.T, p partproto.Part, c conformance.Case) (conformance.Result, error) {
	t.Helper()
	return conformance.Call(context.Background(), p, c)
}

func joined(items []json.RawMessage) string {
	s := make([]string, len(items))
	for i, it := range items {
		s[i] = string(it)
	}
	return strings.Join(s, " ")
}

func wantCode(t *testing.T, err error, code string) *errs.Error {
	t.Helper()
	e, ok := errs.As(err)
	if !ok || e.Code != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
	return e
}

func TestMap_EachItem(t *testing.T) {
	ev := fields{"expr": func(m map[string]any) (any, error) {
		return map[string]any{"double": m["n"].(float64) * 2}, nil
	}}
	res, err := call(t, data.NewMap(), conformance.Case{In: in, Expr: ev})
	if err != nil {
		t.Fatal(err)
	}
	if got := joined(res.Items); got != `{"double":2} {"double":4} {"double":6}` {
		t.Errorf("items %s", got)
	}
}

func TestMap_ZeroItems(t *testing.T) {
	ev := fields{"expr": func(map[string]any) (any, error) { return nil, errors.New("must not run") }}
	res, err := call(t, data.NewMap(), conformance.Case{Expr: ev})
	if err != nil || len(res.Items) != 0 {
		t.Errorf("items %v err %v", res.Items, err)
	}
}

func TestMap_KeepsWorkspaceAndFiles(t *testing.T) {
	item := core.Item{Data: json.RawMessage(`{"n":1}`), WS: &core.WorkspaceRef{ID: "w1"}, Files: []core.FileRef{{Name: "a.diff"}}}
	rec := conformance.Drive(context.Background(), t, data.NewMap(), conformance.Case{In: []core.Item{item}, Expr: fields{"expr": get("n")}})
	got := rec.Items()
	if len(got) != 1 || got[0].Item.WS == nil || got[0].Item.WS.ID != "w1" || len(got[0].Item.Files) != 1 || string(got[0].Item.Data) != "1" {
		t.Errorf("item = %+v", got)
	}
}

func TestRequiredField(t *testing.T) {
	for name, p := range map[string]partproto.Part{"map": data.NewMap(), "filter": data.NewFilter(), "if": data.NewIf(), "assert": data.NewAssert()} {
		_, err := call(t, p, conformance.Case{In: in, Expr: fields{}})
		if e := wantCode(t, err, "M5201"); !strings.Contains(e.Message, "is required") {
			t.Errorf("%s: %q", name, e.Message)
		}
	}
}

func TestFilter(t *testing.T) {
	res, err := call(t, data.NewFilter(), conformance.Case{In: in, Expr: fields{"where": get("ok")}})
	if err != nil || joined(res.Items) != `{"n":1,"ok":true} {"n":3,"ok":true}` {
		t.Errorf("items %s err %v", joined(res.Items), err)
	}
	// A value that is not true or false is an error, not "falsy".
	_, err = call(t, data.NewFilter(), conformance.Case{In: in, Expr: fields{"where": get("n")}})
	if e := wantCode(t, err, "M5201"); !strings.Contains(e.Message, `"where" must be true or false, got a number`) {
		t.Errorf("message %q", e.Message)
	}
}

func TestIf_Routes(t *testing.T) {
	res, err := call(t, data.NewIf(), conformance.Case{In: in, Expr: fields{"cond": get("ok")}})
	if err != nil {
		t.Fatal(err)
	}
	if joined(res.Ports["true"]) != `{"n":1,"ok":true} {"n":3,"ok":true}` || joined(res.Ports["false"]) != `{"n":2,"ok":false}` || len(res.Items) != 0 {
		t.Errorf("true %s · false %s · out %s", joined(res.Ports["true"]), joined(res.Ports["false"]), joined(res.Items))
	}
}

func TestAssert_Route(t *testing.T) {
	ev := fields{"that": get("ok")}
	res, err := call(t, data.NewAssert(), conformance.Case{In: in, Expr: ev, With: map[string]any{"else": "route"}})
	if err != nil || len(res.Items) != 2 || joined(res.Ports["else"]) != `{"n":2,"ok":false}` {
		t.Errorf("out %s · else %s · err %v", joined(res.Items), joined(res.Ports["else"]), err)
	}
	res, err = call(t, data.NewAssert(), conformance.Case{In: in, Expr: ev, With: map[string]any{"else": "drop"}})
	if err != nil || len(res.Items) != 2 || len(res.Ports["else"]) != 0 {
		t.Errorf("drop: out %s · else %s · err %v", joined(res.Items), joined(res.Ports["else"]), err)
	}
	_, err = call(t, data.NewAssert(), conformance.Case{In: in, Expr: ev, With: map[string]any{"else": "explode"}})
	_ = wantCode(t, err, "M5201")
}

func TestAssert_FailMessage(t *testing.T) {
	res, err := call(t, data.NewAssert(), conformance.Case{In: in, Expr: fields{"that": get("ok")}})
	e := wantCode(t, err, "M5203")
	// The expression is in the headline, the item in the cause.
	if !strings.Contains(e.Message, "assertion failed: ${{ that source }}") || e.Cause == nil || !strings.Contains(e.Cause.Error(), `{"n":2,"ok":false}`) {
		t.Errorf("message %q cause %v", e.Message, e.Cause)
	}
	if len(res.Items) != 1 {
		t.Errorf("items before the failure: %s, want the first one", joined(res.Items))
	}
	if strings.Contains(e.Message, "\n") || len(e.Message) >= 100 {
		t.Errorf("headline breaks the rules: %q", e.Message)
	}
}

func TestFail(t *testing.T) {
	_, err := call(t, data.NewFail(), conformance.Case{With: map[string]any{"message": "plan is out of scope"}})
	if e := wantCode(t, err, "M5201"); !strings.Contains(e.Message, "plan is out of scope") {
		t.Errorf("message %q", e.Message)
	}
	_, err = call(t, data.NewFail(), conformance.Case{})
	if e := wantCode(t, err, "M5201"); !strings.Contains(e.Message, "failed on purpose") {
		t.Errorf("default message %q", e.Message)
	}
}

func TestNoop(t *testing.T) {
	res, err := call(t, data.NewNoop(), conformance.Case{In: in})
	if err != nil || len(res.Items) != 3 {
		t.Errorf("items %s err %v", joined(res.Items), err)
	}
}

func TestConformance(t *testing.T) {
	always := func(map[string]any) (any, error) { return true, nil }
	for name, c := range map[string]struct {
		part partproto.Part
		ev   fields
	}{
		"map":    {data.NewMap(), fields{"expr": get("n")}},
		"filter": {data.NewFilter(), fields{"where": always}},
		"if":     {data.NewIf(), fields{"cond": always}},
		"assert": {data.NewAssert(), fields{"that": always}},
		"noop":   {data.NewNoop(), nil},
	} {
		t.Run(name, func(t *testing.T) {
			conformance.Run(t, c.part, conformance.Case{In: in, Expr: c.ev})
		})
	}
}

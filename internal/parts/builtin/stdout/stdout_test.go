package stdout_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/partproto/conformance"
	"github.com/TristanBietsch/mill/internal/parts/builtin/stdout"
)

func TestStdout(t *testing.T) {
	var out bytes.Buffer
	res, err := conformance.Call(context.Background(), stdout.New(),
		conformance.Case{In: conformance.Items(`{"a":1}`, `{ "b": 2 }`), Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"a\":1}\n{\"b\":2}\n"; out.String() != want {
		t.Fatalf("Out = %q, want %q", out.String(), want)
	}
	if len(res.Items) != 2 || string(res.Items[0]) != `{"a":1}` || string(res.Items[1]) != `{ "b": 2 }` {
		t.Fatalf("Items = %q, want input unchanged", res.Items)
	}
}

func TestStdout_NoStream(t *testing.T) {
	_, err := conformance.Call(context.Background(), stdout.New(), conformance.Case{In: conformance.Items(`1`)})
	if e, ok := errs.As(err); !ok || e.Code != "M5201" {
		t.Fatalf("err = %v, want M5201", err)
	}
}

func TestConformance(t *testing.T) {
	conformance.Run(t, stdout.New(), conformance.Case{In: conformance.Items(`1`), Stdout: &bytes.Buffer{}})
}

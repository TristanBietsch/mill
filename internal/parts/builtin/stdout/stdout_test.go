package stdout_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/parts/builtin/stdout"
)

func TestStdout(t *testing.T) {
	var out bytes.Buffer
	in := []json.RawMessage{json.RawMessage(`{"a":1}`), json.RawMessage(`{ "b": 2 }`)}
	res, err := stdout.New().Run(context.Background(), partproto.Call{Node: "p", Input: in, Out: &out})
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

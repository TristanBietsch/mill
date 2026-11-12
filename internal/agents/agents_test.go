package agents_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/agents"
	"github.com/TristanBietsch/mill/internal/errs"
)

func TestBuildClaude(t *testing.T) {
	e, ok := agents.Get("claude")
	if !ok {
		t.Fatal("claude not registered")
	}
	argv, stdin, err := agents.Build(e, "haiku", "hi")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "-p", "--output-format", "json", "--model", "haiku", "hi"}
	if !slices.Equal(argv, want) || stdin != "" {
		t.Fatalf("argv = %q stdin = %q, want %q and empty", argv, stdin, want)
	}
}

func TestBuildNoModel(t *testing.T) {
	e, _ := agents.Get("claude")
	argv, _, err := agents.Build(e, "", "hi")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "-p", "--output-format", "json", "hi"}
	if !slices.Equal(argv, want) {
		t.Fatalf("argv = %q, want %q", argv, want)
	}
}

func TestBuildUnknownModel(t *testing.T) {
	e, _ := agents.Get("claude")
	_, _, err := agents.Build(e, "gpt", "hi")
	if err == nil || !strings.Contains(err.Error(), "haiku, opus, sonnet") {
		t.Fatalf("err = %v, want known models listed", err)
	}
}

func TestBuildEchoStdin(t *testing.T) {
	e, _ := agents.Get("echo")
	argv, stdin, err := agents.Build(e, "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(argv, []string{"mill-echo-agent"}) || stdin != "hello" {
		t.Fatalf("argv = %q stdin = %q", argv, stdin)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	e, _ := agents.Get("claude")
	e.Command[0] = "evil"
	e.Models["haiku"][1] = "evil"
	again, _ := agents.Get("claude")
	if again.Command[0] != "claude" || again.Models["haiku"][1] != "haiku" {
		t.Fatalf("registry mutated: %+v", again)
	}
	if _, ok := agents.Get("nope"); ok {
		t.Fatal("unknown id found")
	}
}

func TestParseClaude(t *testing.T) {
	e, _ := agents.Get("claude")
	out := `{"type":"result","result":"done","usage":{"input_tokens":12,"output_tokens":3}}`
	text, u, err := agents.ParseOutput(e, []byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if text != "done" || u.TokensIn != 12 || u.TokensOut != 3 {
		t.Fatalf("text = %q usage = %+v", text, u)
	}
}

func TestParseClaudeBad(t *testing.T) {
	e, _ := agents.Get("claude")
	for name, out := range map[string]string{
		"empty":      "",
		"not json":   "Please sign in first",
		"no result":  `{"type":"result"}`,
		"non-string": `{"result":5}`,
	} {
		_, _, err := agents.ParseOutput(e, []byte(out))
		var ee *errs.Error
		if !errors.As(err, &ee) || ee.Code != "M6300" {
			t.Errorf("%s: err = %v, want M6300", name, err)
		}
	}
	long := strings.Repeat("x", 500)
	_, _, err := agents.ParseOutput(e, []byte(long))
	if err == nil || !strings.Contains(err.Error(), strings.Repeat("x", 200)) || strings.Contains(err.Error(), strings.Repeat("x", 201)) {
		t.Fatalf("want exactly first 200 bytes quoted, got %v", err)
	}
}

func TestParseText(t *testing.T) {
	e, _ := agents.Get("echo")
	text, u, err := agents.ParseOutput(e, []byte("echo: hi\n"))
	if err != nil || text != "echo: hi" || u.TokensIn != 0 {
		t.Fatalf("text = %q usage = %+v err = %v", text, u, err)
	}
}

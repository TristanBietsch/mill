package agents_test

import (
	"errors"
	"os"
	"path/filepath"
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
	want := []string{"claude", "-p", "--output-format", "json", "--tools", "Read,Grep,Glob", "--strict-mcp-config", "--restricted", "--model", "haiku"}
	if !slices.Equal(argv, want) || stdin != "hi" {
		t.Fatalf("argv = %q stdin = %q, want %q and %q", argv, stdin, want, "hi")
	}
}

func TestBuildNoModel(t *testing.T) {
	e, _ := agents.Get("claude")
	argv, _, err := agents.Build(e, "", "hi")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "-p", "--output-format", "json", "--tools", "Read,Grep,Glob", "--strict-mcp-config", "--restricted"}
	if !slices.Equal(argv, want) {
		t.Fatalf("argv = %q, want %q", argv, want)
	}
}

// A prompt that looks like a flag must never be parsed as one.
func TestBuildPromptNeverAFlag(t *testing.T) {
	const evil = "--some-flag x"

	// stdin entry: the prompt is not in argv at all.
	for _, id := range []string{"claude", "echo"} {
		e, _ := agents.Get(id)
		argv, stdin, err := agents.Build(e, "", evil)
		if err != nil {
			t.Fatal(err)
		}
		if stdin != evil {
			t.Errorf("%s: stdin = %q, want %q", id, stdin, evil)
		}
		for _, a := range argv {
			if strings.Contains(a, "some-flag") {
				t.Errorf("%s: prompt leaked into argv: %q", id, argv)
			}
		}
	}

	// argv entry: the prompt is the last element, after "--".
	e := agents.Entry{ID: "argvagent", Command: []string{"x"}, HeadlessArgs: []string{"-p"}, Models: map[string][]string{"m": {"--model", "m"}}}
	argv, stdin, err := agents.Build(e, "m", evil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"x", "-p", "--model", "m", "--", evil}
	if !slices.Equal(argv, want) || stdin != "" {
		t.Fatalf("argv = %q stdin = %q, want %q and empty", argv, stdin, want)
	}
}

// An entry with no ModelFlag keeps a closed model list.
func TestBuildUnknownModel(t *testing.T) {
	e, _ := agents.Get("echo")
	_, _, err := agents.Build(e, "gpt", "hi")
	if err == nil || !strings.Contains(err.Error(), `"gpt"`) {
		t.Fatalf("err = %v, want the model named", err)
	}
	e.Models = map[string][]string{"a": nil, "b": nil}
	_, _, err = agents.Build(e, "gpt", "hi")
	if err == nil || !strings.Contains(err.Error(), "known: a, b") {
		t.Fatalf("err = %v, want known models listed", err)
	}
}

func TestBuildModelPassThrough(t *testing.T) {
	e, _ := agents.Get("claude")
	argv, _, err := agents.Build(e, "claude-opus-5", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if argv[len(argv)-1] != "--model=claude-opus-5" || slices.Contains(argv, "claude-opus-5") {
		t.Fatalf("argv = %q, want --model=claude-opus-5 as one element", argv)
	}
}

func TestBuildModelPassThrough_RejectsFlag(t *testing.T) {
	e, _ := agents.Get("claude")
	for _, m := range []string{"--dangerously-skip-permissions", "-c x=y", " ", "a b", strings.Repeat("a", 101), "x\nY"} {
		if argv, _, err := agents.Build(e, m, "hi"); err == nil {
			t.Errorf("model %q: argv = %q, want an error", m, argv)
		}
	}
	// 100 characters is the longest name.
	if _, _, err := agents.Build(e, strings.Repeat("a", 100), "hi"); err != nil {
		t.Errorf("100 chars: %v", err)
	}
}

func TestBuildModelTypoSuggests(t *testing.T) {
	e, _ := agents.Get("claude")
	_, _, err := agents.Build(e, "hiaku", "hi")
	if err == nil || !strings.Contains(err.Error(), `did you mean "haiku"`) {
		t.Fatalf("err = %v, want a did-you-mean for haiku", err)
	}
}

// Both built-ins may be retried: claude runs with read-only tools (E-0
// recorded the tool list), echo changes nothing.
func TestReadOnly(t *testing.T) {
	for _, id := range agents.IDs() {
		if e, _ := agents.Get(id); !e.ReadOnly {
			t.Errorf("%s: ReadOnly false", id)
		}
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
	// The preview is the cause, not the headline (spec §29.1 rule 5).
	text := errs.Human(err)
	if err == nil || !strings.Contains(text, strings.Repeat("x", 200)) || strings.Contains(text, strings.Repeat("x", 201)) {
		t.Fatalf("want exactly first 200 bytes quoted, got %v", err)
	}
}

func TestParseClaudeIsError(t *testing.T) {
	e, _ := agents.Get("claude")
	out := `{"type":"result","is_error":true,"result":"API Error: 429 rate limit","usage":{"input_tokens":3,"output_tokens":1}}`
	_, u, err := agents.ParseOutput(e, []byte(out))
	var ee *errs.Error
	if !errors.As(err, &ee) || ee.Code != "M6201" || ee.Class != errs.ClassRateLimited || !ee.Retryable {
		t.Fatalf("err = %v, want retryable M6201", err)
	}
	if u.TokensIn != 3 || u.TokensOut != 1 {
		t.Errorf("usage = %+v, want the failed call's usage", u)
	}

	// An error matching no rule is M6300; the vendor text is the cause, not the headline.
	out = `{"type":"result","is_error":true,"result":"Credit balance is too low"}`
	_, _, err = agents.ParseOutput(e, []byte(out))
	if !errors.As(err, &ee) || ee.Code != "M6300" {
		t.Fatalf("err = %v, want M6300", err)
	}
	if ee.Message != `agent "claude" reported an error` || !strings.Contains(errs.Human(err), "Credit balance is too low") {
		t.Errorf("message = %q, human = %q", ee.Message, errs.Human(err))
	}

	// is_error false (or absent) is success.
	text, _, err := agents.ParseOutput(e, []byte(`{"is_error":false,"result":"fine"}`))
	if err != nil || text != "fine" {
		t.Fatalf("text = %q err = %v", text, err)
	}
}

// The final line of a real `claude -p --output-format stream-json` call (E-0)
// has the shape --output-format json prints.
func TestParseClaudeRecorded(t *testing.T) {
	e, _ := agents.Get("claude")
	out, err := os.ReadFile(filepath.Join("testdata", "recorded", "claude-2.1.332-stream-result-success.json"))
	if err != nil {
		t.Fatal(err)
	}
	text, u, err := agents.ParseOutput(e, out)
	if err != nil || text != "ok" || u.TokensIn != 17966 || u.TokensOut != 4 {
		t.Fatalf("text = %q usage = %+v err = %v", text, u, err)
	}
	if u, msg := agents.FailureInfo(e, out); u.TokensIn != 17966 || u.TokensOut != 4 || msg != "" {
		t.Fatalf("FailureInfo: usage = %+v text = %q", u, msg)
	}
}

func TestParseEcho(t *testing.T) {
	e, _ := agents.Get("echo")
	text, u, err := agents.ParseOutput(e, []byte(`{"result":"echo: hi","usage":{"input_tokens":2,"output_tokens":7}}`+"\n"))
	if err != nil || text != "echo: hi" || u.TokensIn != 2 || u.TokensOut != 7 {
		t.Fatalf("text = %q usage = %+v err = %v", text, u, err)
	}
}

package agents_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/TristanBietsch/mill/internal/agents"
	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
)

// fixture reads testdata/normalize/<name>.
func fixture(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "normalize", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func entry(t testing.TB, id string) agents.Entry {
	t.Helper()
	e, ok := agents.Get(id)
	if !ok {
		t.Fatalf("%s not registered", id)
	}
	return e
}

// normCase is what Normalize must make of one fixture.
type normCase struct {
	agent      string
	code       string
	class      errs.Class
	retryable  bool
	retryAfter time.Duration
}

// normTable covers every file in testdata/normalize; TestNormalize_Table fails
// on a file missing from it. "neg" fixtures match no rule.
var normTable = map[string]normCase{
	"synthetic-claude-rate-limit.txt":      {"claude", "M6201", errs.ClassRateLimited, true, 30 * time.Second},
	"synthetic-claude-rate-limit-long.txt": {"claude", "M6201", errs.ClassRateLimited, false, 0},
	"synthetic-claude-usage-limit.txt":     {"claude", "M6204", errs.ClassRateLimited, false, 0},
	"synthetic-claude-limit-resets.txt":    {"claude", "M6204", errs.ClassRateLimited, false, 0},
	"synthetic-claude-overloaded.txt":      {"claude", "M6203", errs.ClassTransient, true, 0},
	"synthetic-claude-500.txt":             {"claude", "M6203", errs.ClassTransient, true, 0},
	"synthetic-claude-econnreset.txt":      {"claude", "M6203", errs.ClassTransient, true, 0},
	"synthetic-claude-login.txt":           {"claude", "M6202", errs.ClassAuth, false, 0},
	"synthetic-claude-oauth-expired.txt":   {"claude", "M6202", errs.ClassAuth, false, 0},
	"synthetic-claude-neg-credit.txt":      {"claude", "M6300", errs.ClassAgent, false, 0},
	"synthetic-claude-neg-numbers.txt":     {"claude", "M6300", errs.ClassAgent, false, 0},
	"synthetic-claude-neg-limit.txt":       {"claude", "M6300", errs.ClassAgent, false, 0},
	"synthetic-claude-neg-signed-in.txt":   {"claude", "M6300", errs.ClassAgent, false, 0},
	"synthetic-echo-rate-limit.txt":        {"echo", "M6201", errs.ClassRateLimited, true, 3 * time.Second},
	"synthetic-echo-not-signed-in.txt":     {"echo", "M6202", errs.ClassAuth, false, 0},
	"synthetic-echo-neg-boom.txt":          {"echo", "M6300", errs.ClassAgent, false, 0},
}

func TestNormalize_Table(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "normalize", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(normTable) {
		t.Errorf("%d fixture files, %d table rows", len(files), len(normTable))
	}
	for _, f := range files {
		name := filepath.Base(f)
		want, ok := normTable[name]
		if !ok {
			t.Errorf("%s: no table row", name)
			continue
		}
		got := agents.Normalize(entry(t, want.agent), "exit 1", fixture(t, name))
		if got.Code != want.code || got.Class != want.class || got.Retryable != want.retryable || got.RetryAfter != want.retryAfter {
			t.Errorf("%s: got %s %s retryable=%v after=%v, want %s %s %v %v", name,
				got.Code, got.Class, got.Retryable, got.RetryAfter, want.code, want.class, want.retryable, want.retryAfter)
		}
		if strings.Contains(name, "-neg-") != (want.code == "M6300") {
			t.Errorf("%s: only negative fixtures may give M6300", name)
		}
	}
}

func TestNormalize_FirstRuleWins(t *testing.T) {
	// Matches both the usage-limit and the rate-limit rule; usage limit is first.
	got := agents.Normalize(entry(t, "claude"), "exit 1", "429 usage limit reached")
	if got.Code != "M6204" {
		t.Fatalf("code = %s, want M6204", got.Code)
	}
	e := agents.Entry{ID: "x", ReadOnly: true, Errors: []agents.Rule{
		{Match: regexp.MustCompile(`(?i)boom`), Class: errs.ClassAuth},
		{Match: regexp.MustCompile(`(?i)boom`), Class: errs.ClassTransient, Retryable: true},
	}}
	if got := agents.Normalize(e, "exit 1", "BOOM"); got.Code != "M6202" || got.Retryable {
		t.Fatalf("got %s retryable=%v, want the first rule's M6202", got.Code, got.Retryable)
	}
}

func TestNormalize_NoMatchIsM6300(t *testing.T) {
	e := entry(t, "claude")
	got := agents.Normalize(e, "exit 3", "stderr (last lines):\nboom")
	if got.Code != "M6300" || got.Class != errs.ClassAgent || got.Retryable {
		t.Fatalf("got %+v", got)
	}
	if got.Message != `agent "claude" failed: exit 3` {
		t.Errorf("message = %q", got.Message)
	}
	// Unmatched text can hold anything a step printed: it stays in the log.
	if got.Cause != nil {
		t.Errorf("cause = %v, want none", got.Cause)
	}
	got = agents.Normalize(e, "", "boom")
	if got.Code != "M6300" || got.Message != `agent "claude" reported an error` {
		t.Errorf("empty what: %s %q", got.Code, got.Message)
	}
}

func TestNormalize_NotReadOnlyNeverRetryable(t *testing.T) {
	for _, id := range []string{"claude", "echo"} {
		e := entry(t, id)
		e.ReadOnly = false
		for name, want := range normTable {
			if want.agent != id {
				continue
			}
			got := agents.Normalize(e, "exit 1", fixture(t, name))
			if got.Retryable {
				t.Errorf("%s: retryable with ReadOnly false", name)
			}
			if got.Code != want.code || got.Class != want.class {
				t.Errorf("%s: got %s %s, want the same class as a read-only entry", name, got.Code, got.Class)
			}
		}
	}
}

func TestNormalize_UsageLimitNotRetryable(t *testing.T) {
	got := agents.Normalize(entry(t, "claude"), "exit 1", fixture(t, "synthetic-claude-usage-limit.txt"))
	if got.Code != "M6204" || got.Class != errs.ClassRateLimited || got.Retryable {
		t.Fatalf("got %s %s retryable=%v", got.Code, got.Class, got.Retryable)
	}
	if retry.DefaultPolicy().Match(retry.Failure{Class: got.Class, Code: got.Code, Retryable: got.Retryable}, false) {
		t.Fatal("the default policy retries a usage limit")
	}
}

func TestNormalize_RetryAfterCapped(t *testing.T) {
	limit := retry.DefaultPolicy().Backoff.Cap
	e := entry(t, "echo")
	for _, tc := range []struct {
		secs      string
		retryable bool
		after     time.Duration
		resets    string // the real reset time the help names; "" = no reset help
	}{
		{"1", true, time.Second, ""},
		{"300", true, limit, ""},
		{"301", false, 0, "5m1s"},
		{"3600", false, 0, "1h0m0s"},
		{"999999", false, 0, "277h46m39s"},
	} {
		got := agents.Normalize(e, "exit 1", "429 rate limit, retry after "+tc.secs+"s")
		if got.Retryable != tc.retryable || got.RetryAfter != tc.after {
			t.Errorf("%ss: retryable=%v after=%v, want %v %v", tc.secs, got.Retryable, got.RetryAfter, tc.retryable, tc.after)
		}
		hasReset := slices.ContainsFunc(got.Help, func(h string) bool { return strings.Contains(h, "resets in") })
		if tc.resets == "" && hasReset {
			t.Errorf("%ss: help %q names a reset", tc.secs, got.Help)
		}
		if want := "the limit resets in " + tc.resets + ";"; tc.resets != "" && !slices.ContainsFunc(got.Help, func(h string) bool { return strings.HasPrefix(h, want) }) {
			t.Errorf("%ss: help %q, want %q", tc.secs, got.Help, want)
		}
	}
	// Seven digits do not match the pattern, so they cannot overflow.
	got := agents.Normalize(e, "exit 1", "429 rate limit, retry after 99999999999999999999s")
	if got.RetryAfter != 0 || !got.Retryable {
		t.Errorf("huge: retryable=%v after=%v", got.Retryable, got.RetryAfter)
	}
}

// An explicit retry policy on class:rate_limited still waits at most its own
// backoff, never a long provider reset.
func TestNormalize_ExplicitPolicyWaitsAtMostBackoff(t *testing.T) {
	b, err := retry.ParseBackoff("exp(2s, x2, max 1m)")
	if err != nil {
		t.Fatal(err)
	}
	p := retry.Policy{Max: 3, Backoff: b, On: []retry.Matcher{{Kind: retry.MatchClass, Value: string(errs.ClassRateLimited)}}}
	got := agents.Normalize(entry(t, "claude"), "exit 1", fixture(t, "synthetic-claude-rate-limit-long.txt"))
	f := retry.Failure{Class: got.Class, Code: got.Code, Retryable: got.Retryable, RetryAfter: got.RetryAfter}
	for attempt := 1; attempt <= 3; attempt++ {
		d, ok := p.Next(f, false, attempt, "seed")
		if !ok || d > b.Cap {
			t.Fatalf("attempt %d: delay %v ok=%v, want at most %v", attempt, d, ok, b.Cap)
		}
	}
}

// ourWords are mill's own headline phrasings. A fixture may say the same
// words ("not signed in"); sharing them is not quoting the vendor.
var ourWords = []string{
	" is rate limited", " is not signed in", " provider is unavailable",
	" hit its usage limit", " reported an error", " failed: ",
}

// Vendor text is never the headline (spec §29.1 rules 5 and 7).
func TestNormalize_HeadlineIsOurs(t *testing.T) {
	for name, want := range normTable {
		text := fixture(t, name)
		for _, what := range []string{"", "exit 1", "killed by signal (signal: killed)"} {
			got := agents.Normalize(entry(t, want.agent), what, text)
			m := got.Message
			if len(m) >= 100 || m == "" || !unicode.IsLower([]rune(m)[0]) {
				t.Errorf("%s: headline %q: want under 100 chars, lowercase start", name, m)
			}
			for i := 0; i+12 <= len(text); i++ {
				w := text[i : i+12]
				ours := slices.ContainsFunc(ourWords, func(s string) bool { return strings.Contains(s, w) })
				if strings.Contains(m, w) && !ours {
					t.Errorf("%s: headline %q quotes the fixture (%q)", name, m, text[i:i+12])
					break
				}
			}
		}
	}
}

func TestRules_Valid(t *testing.T) {
	classes := errs.Classes()
	for _, id := range agents.IDs() {
		e := entry(t, id)
		for i, r := range e.Errors {
			if r.Match == nil || !strings.HasPrefix(r.Match.String(), "(?i)") {
				t.Errorf("%s rule %d: pattern %v must start with (?i)", id, i, r.Match)
				continue
			}
			if r.RetryAfter != nil && !strings.HasPrefix(r.RetryAfter.String(), "(?i)") {
				t.Errorf("%s rule %d: retry_after %v must start with (?i)", id, i, r.RetryAfter)
			}
			if !slices.Contains(classes, r.Class) {
				t.Errorf("%s rule %d: unknown class %q", id, i, r.Class)
			}
			if r.Code != "" {
				if _, ok := errs.Lookup(r.Code); !ok {
					t.Errorf("%s rule %d: unregistered code %s", id, i, r.Code)
				}
			}
			// Each rule has a positive fixture, and the error it builds has its class.
			only := agents.Entry{ID: id, ReadOnly: true, Errors: []agents.Rule{r}}
			found := false
			for name := range normTable {
				text := fixture(t, name)
				if !r.Match.MatchString(text) {
					continue
				}
				found = true
				if strings.Contains(name, "-neg-") {
					t.Errorf("%s rule %d matches negative fixture %s", id, i, name)
				}
				if got := agents.Normalize(only, "exit 1", text); got.Class != r.Class {
					t.Errorf("%s rule %d on %s: class %s, want %s", id, i, name, got.Class, r.Class)
				}
			}
			if !found {
				t.Errorf("%s rule %d: no positive fixture", id, i)
			}
		}
	}
}

func FuzzNormalize(f *testing.F) {
	for name := range normTable {
		f.Add(fixture(f, name))
	}
	f.Add("retry after 300s 429 rate limit")
	limit := retry.DefaultPolicy().Backoff.Cap
	entries := []agents.Entry{entry(f, "claude"), entry(f, "echo")}
	f.Fuzz(func(t *testing.T, text string) {
		for _, e := range entries {
			e.ReadOnly = true
			got := agents.Normalize(e, "exit 1", text)
			if got == nil {
				t.Fatal("nil")
			}
			if got.RetryAfter < 0 || got.RetryAfter > limit {
				t.Fatalf("RetryAfter %v outside [0, %v]", got.RetryAfter, limit)
			}
		}
	})
}

func TestFailureInfo(t *testing.T) {
	e := entry(t, "claude")
	u, text := agents.FailureInfo(e, []byte(`{"type":"result","is_error":true,"result":"API Error: 429 rate limit","usage":{"input_tokens":5,"output_tokens":2}}`))
	if u.TokensIn != 5 || u.TokensOut != 2 || text != "API Error: 429 rate limit" {
		t.Fatalf("usage = %+v text = %q", u, text)
	}
	// A result that is not an error is transcript, never error text.
	u, text = agents.FailureInfo(e, []byte(`{"result":"429 rate limit","usage":{"input_tokens":1}}`))
	if u.TokensIn != 1 || text != "" {
		t.Fatalf("usage = %+v text = %q", u, text)
	}
	for _, garbage := range []string{"", "not json", "[1,2]", `{"is_error":true,"result":5}`} {
		u, text = agents.FailureInfo(e, []byte(garbage))
		if u.TokensIn != 0 || u.TokensOut != 0 || text != "" {
			t.Errorf("%q: usage = %+v text = %q", garbage, u, text)
		}
	}
	if u, text = agents.FailureInfo(agents.Entry{Output: "stdout-text"}, []byte("x")); u.TokensIn != 0 || text != "" {
		t.Errorf("stdout-text: %+v %q", u, text)
	}
}

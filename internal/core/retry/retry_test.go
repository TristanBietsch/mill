package retry

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
)

func TestParseBackoffValid(t *testing.T) {
	tests := []struct {
		in   string
		want Backoff
	}{
		{"exp(2s, x2, max 5m)", Backoff{Kind: KindExp, Initial: 2 * time.Second, Factor: 2, Cap: 5 * time.Minute}},
		{"exp(2s, x2)", Backoff{Kind: KindExp, Initial: 2 * time.Second, Factor: 2}},
		{"  exp (  1s ,x1.5,max   10s )  ", Backoff{Kind: KindExp, Initial: time.Second, Factor: 1.5, Cap: 10 * time.Second}},
		{"exp(1s, x1, max 1s)", Backoff{Kind: KindExp, Initial: time.Second, Factor: 1, Cap: time.Second}},
		{"linear(2s, +2s, max 1m)", Backoff{Kind: KindLinear, Initial: 2 * time.Second, Step: 2 * time.Second, Cap: time.Minute}},
		{"linear(2s, +2s)", Backoff{Kind: KindLinear, Initial: 2 * time.Second, Step: 2 * time.Second}},
		{"linear(1s,+0s)", Backoff{Kind: KindLinear, Initial: time.Second}},
		{"linear(1m30s, +500ms)", Backoff{Kind: KindLinear, Initial: 90 * time.Second, Step: 500 * time.Millisecond}},
		{"fixed(10s)", Backoff{Kind: KindFixed, Initial: 10 * time.Second}},
		{"\tfixed( 250ms )\n", Backoff{Kind: KindFixed, Initial: 250 * time.Millisecond}},
	}
	for _, tt := range tests {
		got, err := ParseBackoff(tt.in)
		if err != nil {
			t.Errorf("ParseBackoff(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseBackoff(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseBackoffInvalid(t *testing.T) {
	tests := []struct {
		in   string
		want string // substring of the error
	}{
		{"", "empty"},
		{"   ", "empty"},
		{"exp", "("},
		{"exp(2s, x2", ")"},
		{"exp(2s, x2) trailing", "trailing"},
		{"cubic(2s)", "unknown"},
		{"EXP(2s, x2)", "unknown"},
		{"exp()", "argument"},
		{"exp(2s)", "argument"},
		{"exp(2s, x2, max 5m, extra)", "argument"},
		{"exp(2s, x2, 5m)", "max"},
		{"exp(2s, x2, cap 5m)", "max"},
		{"exp(2s, x2, max)", "max"},
		{"exp(2s, x2, max5m)", "max"},
		{"exp(2s, 2, max 5m)", "factor"},
		{"exp(2s, x, max 5m)", "factor"},
		{"exp(2s, xabc)", "factor"},
		{"exp(2s, x0.5)", "factor"},
		{"exp(2s, x-2)", "factor"},
		{"exp(2s, xNaN)", "factor"},
		{"exp(2s, xInf)", "factor"},
		{"exp(2s, x1e999)", "factor"},
		{"exp(2, x2)", "duration"},
		{"exp(2x, x2)", "duration"},
		{"exp(2 s, x2)", "duration"},
		{"exp(0s, x2)", "initial"},
		{"exp(-2s, x2)", "initial"},
		{"exp(2s, x2, max 1s)", "max"},
		{"exp(2s, x2, max 0s)", "max"},
		{"exp(2s, x2, max -5m)", "max"},
		{"exp(2s, x2, max 5q)", "duration"},
		{"linear(2s)", "argument"},
		{"linear(2s, 2s)", "step"},
		{"linear(2s, +)", "step"},
		{"linear(2s, +-2s)", "step"},
		{"linear(2s, -2s)", "step"},
		{"linear(2s, x2)", "step"},
		{"linear(2s, +2s, max 1s)", "max"},
		{"linear(0s, +2s)", "initial"},
		{"linear(2s, +2s, max 1m, extra)", "argument"},
		{"fixed()", "argument"},
		{"fixed(10s, 20s)", "argument"},
		{"fixed(10s, max 1m)", "argument"},
		{"fixed(0s)", "initial"},
		{"fixed(-1s)", "initial"},
		{"fixed(ten)", "duration"},
	}
	for _, tt := range tests {
		_, err := ParseBackoff(tt.in)
		if err == nil {
			t.Errorf("ParseBackoff(%q): want error", tt.in)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, tt.want) {
			t.Errorf("ParseBackoff(%q) error %q lacks %q", tt.in, msg, tt.want)
		}
		if tt.in != "" && strings.TrimSpace(tt.in) != "" && !strings.Contains(msg, strconv.Quote(tt.in)) {
			t.Errorf("ParseBackoff(%q) error %q does not quote the input", tt.in, msg)
		}
		if msg != strings.ToLower(msg[:1])+msg[1:] || strings.HasSuffix(msg, ".") {
			t.Errorf("ParseBackoff(%q) error %q: want lowercase start and no trailing period", tt.in, msg)
		}
	}
}

func TestBackoffStringRoundTrip(t *testing.T) {
	tests := []struct {
		b    Backoff
		want string
	}{
		{Backoff{Kind: KindExp, Initial: 2 * time.Second, Factor: 2, Cap: 5 * time.Minute}, "exp(2s, x2, max 5m0s)"},
		{Backoff{Kind: KindExp, Initial: time.Second, Factor: 1.5}, "exp(1s, x1.5)"},
		{Backoff{Kind: KindLinear, Initial: 2 * time.Second, Step: 2 * time.Second, Cap: time.Minute}, "linear(2s, +2s, max 1m0s)"},
		{Backoff{Kind: KindLinear, Initial: time.Second}, "linear(1s, +0s)"},
		{Backoff{Kind: KindFixed, Initial: 10 * time.Second}, "fixed(10s)"},
	}
	for _, tt := range tests {
		s := tt.b.String()
		if s != tt.want {
			t.Errorf("String() = %q, want %q", s, tt.want)
		}
		got, err := ParseBackoff(s)
		if err != nil {
			t.Errorf("ParseBackoff(%q): %v", s, err)
			continue
		}
		if got != tt.b {
			t.Errorf("round trip of %q = %+v, want %+v", s, got, tt.b)
		}
	}
}

func TestParseMatcherValid(t *testing.T) {
	tests := []struct {
		in   string
		want Matcher
	}{
		{"exit:1", Matcher{MatchExit, "1"}},
		{"exit:0", Matcher{MatchExit, "0"}},
		{"exit:255", Matcher{MatchExit, "255"}},
		{"  exit : 7  ", Matcher{MatchExit, "7"}},
		{"class:transient", Matcher{MatchClass, "transient"}},
		{"class:rate_limited", Matcher{MatchClass, "rate_limited"}},
		{"\tclass :\tinternal\n", Matcher{MatchClass, "internal"}},
		{"code:M6201", Matcher{MatchCode, "M6201"}},
		{"code: linear/E_TEAM ", Matcher{MatchCode, "linear/E_TEAM"}},
	}
	for _, tt := range tests {
		got, err := ParseMatcher(tt.in)
		if err != nil {
			t.Errorf("ParseMatcher(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseMatcher(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseMatcherEveryClass(t *testing.T) {
	for _, c := range errs.Classes() {
		m, err := ParseMatcher("class:" + string(c))
		if err != nil || m.Value != string(c) {
			t.Errorf("class %q: got %+v, %v", c, m, err)
		}
	}
}

func TestParseMatcherInvalid(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", "empty"},
		{"exit", ":"},
		{"exit1", ":"},
		{"signal:9", "unknown"},
		{"Exit:1", "unknown"},
		{":1", "unknown"},
		{"exit:", "exit"},
		{"exit:abc", "exit"},
		{"exit:-1", "exit"},
		{"exit:+1", "exit"},
		{"exit:256", "exit"},
		{"exit:1.5", "exit"},
		{"exit:0x10", "exit"},
		{"exit:99999999999999999999", "exit"},
		{"exit:1 2", "exit"},
		{"class:", "class"},
		{"class:bogus", "class"},
		{"class:Transient", "class"},
		{"class:transient rate_limited", "class"},
		{"code:", "code"},
		{"code:   ", "code"},
		{"code:M62 01", "code"},
		{"code:M6201\tx", "code"},
	}
	for _, tt := range tests {
		_, err := ParseMatcher(tt.in)
		if err == nil {
			t.Errorf("ParseMatcher(%q): want error", tt.in)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, tt.want) {
			t.Errorf("ParseMatcher(%q) error %q lacks %q", tt.in, msg, tt.want)
		}
		if tt.in != "" && !strings.Contains(msg, strconv.Quote(tt.in)) {
			t.Errorf("ParseMatcher(%q) error %q does not quote the input", tt.in, msg)
		}
		if msg != strings.ToLower(msg[:1])+msg[1:] || strings.HasSuffix(msg, ".") {
			t.Errorf("ParseMatcher(%q) error %q: want lowercase start and no trailing period", tt.in, msg)
		}
	}
}

func TestMatcherStringRoundTrip(t *testing.T) {
	for _, s := range []string{"exit:1", "exit:255", "class:transient", "code:M6201", "code:linear/E_TEAM"} {
		m, err := ParseMatcher(s)
		if err != nil {
			t.Fatalf("ParseMatcher(%q): %v", s, err)
		}
		if got := m.String(); got != s {
			t.Errorf("String() = %q, want %q", got, s)
		}
	}
}

func TestBackoffDelay(t *testing.T) {
	s := time.Second
	tests := []struct {
		name    string
		b       Backoff
		attempt int
		want    time.Duration
	}{
		{"exp first", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2}, 1, 2 * s},
		{"exp second", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2}, 2, 4 * s},
		{"exp fourth", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2}, 4, 16 * s},
		{"exp fractional", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 1.5}, 3, 4500 * time.Millisecond},
		{"exp factor one", Backoff{Kind: KindExp, Initial: 3 * s, Factor: 1}, 9, 3 * s},
		{"exp capped", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2, Cap: 5 * s}, 3, 5 * s},
		{"exp under cap", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2, Cap: 5 * s}, 2, 4 * s},
		{"exp huge capped", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2, Cap: 5 * time.Minute}, 1 << 30, 5 * time.Minute},
		{"exp huge uncapped", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2}, 1 << 30, math.MaxInt64},
		{"exp huge factor", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 1e300}, 5, math.MaxInt64},
		{"linear first", Backoff{Kind: KindLinear, Initial: 2 * s, Step: 2 * s}, 1, 2 * s},
		{"linear third", Backoff{Kind: KindLinear, Initial: 2 * s, Step: 2 * s}, 3, 6 * s},
		{"linear capped", Backoff{Kind: KindLinear, Initial: 2 * s, Step: 2 * s, Cap: 5 * s}, 3, 5 * s},
		{"linear zero step", Backoff{Kind: KindLinear, Initial: 2 * s}, 100, 2 * s},
		{"linear huge capped", Backoff{Kind: KindLinear, Initial: 2 * s, Step: s, Cap: time.Minute}, math.MaxInt, time.Minute},
		{"linear huge uncapped", Backoff{Kind: KindLinear, Initial: 2 * s, Step: s}, math.MaxInt, math.MaxInt64},
		{"linear huge step", Backoff{Kind: KindLinear, Initial: s, Step: math.MaxInt64}, 3, math.MaxInt64},
		{"fixed first", Backoff{Kind: KindFixed, Initial: 10 * s}, 1, 10 * s},
		{"fixed later", Backoff{Kind: KindFixed, Initial: 10 * s}, 50, 10 * s},
		{"fixed huge", Backoff{Kind: KindFixed, Initial: 10 * s}, math.MaxInt, 10 * s},
		{"attempt zero is first", Backoff{Kind: KindExp, Initial: 2 * s, Factor: 2}, 0, 2 * s},
		{"attempt negative is first", Backoff{Kind: KindLinear, Initial: 2 * s, Step: s}, -5, 2 * s},
	}
	for _, tt := range tests {
		got := tt.b.Delay(tt.attempt)
		if got != tt.want {
			t.Errorf("%s: Delay(%d) = %v, want %v", tt.name, tt.attempt, got, tt.want)
		}
		if got < 0 {
			t.Errorf("%s: Delay(%d) negative: %v", tt.name, tt.attempt, got)
		}
	}
}

func TestBackoffDelayMonotonic(t *testing.T) {
	for _, s := range []string{"exp(1s, x2, max 5m)", "exp(1s, x1.1)", "linear(1s, +3s)", "linear(1s, +3s, max 1m)", "fixed(5s)"} {
		b, err := ParseBackoff(s)
		if err != nil {
			t.Fatal(err)
		}
		prev := time.Duration(0)
		for a := 1; a < 500; a++ {
			d := b.Delay(a)
			if d < prev || d < 0 {
				t.Fatalf("%s: Delay(%d) = %v after %v", s, a, d, prev)
			}
			prev = d
		}
	}
}

func TestDefaultPolicy(t *testing.T) {
	p := DefaultPolicy()
	want := Backoff{Kind: KindExp, Initial: 2 * time.Second, Factor: 2, Cap: 5 * time.Minute}
	if p.Max != 2 || p.Backoff != want || !p.Default {
		t.Errorf("DefaultPolicy() = %+v", p)
	}
	if len(p.On) != 2 || p.On[0] != (Matcher{MatchClass, "transient"}) || p.On[1] != (Matcher{MatchClass, "rate_limited"}) {
		t.Errorf("DefaultPolicy().On = %+v", p.On)
	}
}

func TestPolicyMatch(t *testing.T) {
	custom := func(on ...string) Policy {
		p := Policy{Max: 3, Backoff: Backoff{Kind: KindFixed, Initial: time.Second}}
		for _, s := range on {
			m, err := ParseMatcher(s)
			if err != nil {
				t.Fatal(err)
			}
			p.On = append(p.On, m)
		}
		return p
	}
	tests := []struct {
		name       string
		p          Policy
		f          Failure
		idempotent bool
		want       bool
	}{
		{"exit hit", custom("exit:1"), Failure{ExitCode: 1}, false, true},
		{"exit miss", custom("exit:1"), Failure{ExitCode: 2}, false, false},
		{"exit zero matcher hits zero code", custom("exit:0"), Failure{}, false, true},
		{"class hit", custom("class:transient"), Failure{Class: errs.ClassTransient}, false, true},
		{"class miss", custom("class:transient"), Failure{Class: errs.ClassAuth}, false, false},
		{"code hit", custom("code:M6201"), Failure{Code: "M6201"}, false, true},
		{"code miss", custom("code:M6201"), Failure{Code: "M6202"}, false, false},
		{"plugin code hit", custom("code:linear/E_TEAM"), Failure{Code: "linear/E_TEAM"}, false, true},
		{"code empty failure code", custom("code:M6201"), Failure{}, false, false},
		{"any matcher wins", custom("exit:9", "class:timeout", "code:X"), Failure{Class: errs.ClassTimeout}, false, true},
		{"no matcher hits", custom("exit:9", "class:timeout", "code:X"), Failure{Class: errs.ClassUser, ExitCode: 1, Code: "Y"}, false, false},
		{"no matchers", Policy{Max: 3}, Failure{Class: errs.ClassTransient}, true, false},
		{"max zero", Policy{Max: 0, On: custom("exit:1").On}, Failure{ExitCode: 1}, true, false},
		{"max negative", Policy{Max: -1, On: custom("exit:1").On}, Failure{ExitCode: 1}, true, false},
		{"zero policy", Policy{}, Failure{ExitCode: 1, Retryable: true}, true, false},
		{"non-default ignores idempotence", custom("exit:1"), Failure{ExitCode: 1}, false, true},
		{"default transient idempotent", DefaultPolicy(), Failure{Class: errs.ClassTransient}, true, true},
		{"default transient retryable", DefaultPolicy(), Failure{Class: errs.ClassTransient, Retryable: true}, false, true},
		{"default transient neither", DefaultPolicy(), Failure{Class: errs.ClassTransient}, false, false},
		{"default rate limited idempotent", DefaultPolicy(), Failure{Class: errs.ClassRateLimited}, true, true},
		{"default rate limited neither", DefaultPolicy(), Failure{Class: errs.ClassRateLimited}, false, false},
		{"default idempotent wrong class", DefaultPolicy(), Failure{Class: errs.ClassUser}, true, false},
		{"default retryable wrong class", DefaultPolicy(), Failure{Class: errs.ClassAuth, Retryable: true}, true, false},
	}
	for _, tt := range tests {
		if got := tt.p.Match(tt.f, tt.idempotent); got != tt.want {
			t.Errorf("%s: Match = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestJitterBounds(t *testing.T) {
	for _, d := range []time.Duration{1, 2, 3, time.Millisecond, 2 * time.Second, 5 * time.Minute, math.MaxInt64} {
		for i := range 1000 {
			seed := "run-1/node-a@" + strconv.Itoa(i)
			got := Jitter(d, seed)
			if got < d/2 || got > d {
				t.Fatalf("Jitter(%v, %q) = %v, want in [%v, %v]", d, seed, got, d/2, d)
			}
		}
	}
}

func TestJitterNonPositive(t *testing.T) {
	for _, d := range []time.Duration{0, -1, -time.Hour, math.MinInt64} {
		if got := Jitter(d, "s"); got != 0 {
			t.Errorf("Jitter(%v) = %v, want 0", d, got)
		}
	}
}

func TestJitterDeterministic(t *testing.T) {
	for i := range 100 {
		seed := "seed" + strconv.Itoa(i)
		a, b := Jitter(time.Minute, seed), Jitter(time.Minute, seed)
		if a != b {
			t.Fatalf("Jitter(%q) not deterministic: %v vs %v", seed, a, b)
		}
	}
}

func TestJitterSeedsDiffer(t *testing.T) {
	seen := map[time.Duration]bool{}
	for i := range 1000 {
		seen[Jitter(time.Minute, "seed"+strconv.Itoa(i))] = true
	}
	if len(seen) < 100 {
		t.Errorf("only %d distinct jitter values over 1000 seeds", len(seen))
	}
}

func TestPolicyNext(t *testing.T) {
	p := DefaultPolicy()
	transient := Failure{Class: errs.ClassTransient}

	tests := []struct {
		name    string
		p       Policy
		f       Failure
		idem    bool
		attempt int
		wantOK  bool
		lo, hi  time.Duration
	}{
		{"first retry", p, transient, true, 1, true, time.Second, 2 * time.Second},
		{"second retry", p, transient, true, 2, true, 2 * time.Second, 4 * time.Second},
		{"attempts used up", p, transient, true, 3, false, 0, 0},
		{"far past max", p, transient, true, 100, false, 0, 0},
		{"attempt zero", p, transient, true, 0, false, 0, 0},
		{"attempt negative", p, transient, true, -1, false, 0, 0},
		{"no match", p, Failure{Class: errs.ClassUser}, true, 1, false, 0, 0},
		{"default needs idempotent or retryable", p, transient, false, 1, false, 0, 0},
		{"retryable flag allows", p, Failure{Class: errs.ClassTransient, Retryable: true}, false, 1, true, time.Second, 2 * time.Second},
		{"zero policy", Policy{}, transient, true, 1, false, 0, 0},
		{"max zero", Policy{Max: 0, Backoff: p.Backoff, On: p.On}, transient, true, 1, false, 0, 0},
		{"retry after raises floor", p, Failure{Class: errs.ClassRateLimited, RetryAfter: time.Minute}, true, 1, true, time.Minute, time.Minute},
		{"retry after below backoff", p, Failure{Class: errs.ClassRateLimited, RetryAfter: time.Millisecond}, true, 1, true, time.Second, 2 * time.Second},
	}
	for _, tt := range tests {
		d, ok := tt.p.Next(tt.f, tt.idem, tt.attempt, "seed")
		if ok != tt.wantOK {
			t.Errorf("%s: ok = %v, want %v", tt.name, ok, tt.wantOK)
			continue
		}
		if !ok {
			if d != 0 {
				t.Errorf("%s: delay = %v with ok false, want 0", tt.name, d)
			}
			continue
		}
		if d < tt.lo || d > tt.hi {
			t.Errorf("%s: delay = %v, want in [%v, %v]", tt.name, d, tt.lo, tt.hi)
		}
	}
}

func TestPolicyNextMaxThree(t *testing.T) {
	p := Policy{Max: 3, Backoff: Backoff{Kind: KindFixed, Initial: time.Second}, On: []Matcher{{MatchExit, "1"}}}
	f := Failure{ExitCode: 1}
	for a := 1; a <= 3; a++ {
		if _, ok := p.Next(f, false, a, "s"); !ok {
			t.Errorf("failedAttempt %d: want retry", a)
		}
	}
	if _, ok := p.Next(f, false, 4, "s"); ok {
		t.Error("failedAttempt 4: want no retry")
	}
}

func TestPolicyNextDeterministic(t *testing.T) {
	p := DefaultPolicy()
	f := Failure{Class: errs.ClassTransient}
	a, _ := p.Next(f, true, 1, "x")
	b, _ := p.Next(f, true, 1, "x")
	if a != b {
		t.Errorf("Next not deterministic: %v vs %v", a, b)
	}
}

func FuzzParseBackoff(f *testing.F) {
	for _, s := range []string{
		"exp(2s, x2, max 5m)", "linear(2s, +2s, max 1m)", "fixed(10s)", "exp(2s, x2)",
		"", "exp(", "fixed(1s, 2s)", "exp(1ns, x1e308, max 9223372036854775807ns)", "linear(1s,+0s)",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		b, err := ParseBackoff(s)
		if err != nil {
			return
		}
		out := b.String()
		again, err := ParseBackoff(out)
		if err != nil {
			t.Fatalf("ParseBackoff(%q) ok but String() %q does not parse: %v", s, out, err)
		}
		if again != b {
			t.Fatalf("round trip of %q: %+v -> %q -> %+v", s, b, out, again)
		}
		for _, a := range []int{0, 1, 2, 10, 1 << 20, math.MaxInt} {
			if d := b.Delay(a); d <= 0 {
				t.Fatalf("%q: Delay(%d) = %v, want > 0", s, a, d)
			}
		}
	})
}

func FuzzParseMatcher(f *testing.F) {
	for _, s := range []string{
		"exit:1", "class:transient", "code:M6201", "code:linear/E_TEAM",
		"", ":", "exit:", "exit:256", " class : auth ", "code:a:b",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		m, err := ParseMatcher(s)
		if err != nil {
			return
		}
		out := m.String()
		again, err := ParseMatcher(out)
		if err != nil {
			t.Fatalf("ParseMatcher(%q) ok but String() %q does not parse: %v", s, out, err)
		}
		if again != m {
			t.Fatalf("round trip of %q: %+v -> %q -> %+v", s, m, out, again)
		}
	})
}

func TestPolicyMatched(t *testing.T) {
	explicit := Policy{Max: 2, On: []Matcher{{MatchExit, "7"}, {MatchClass, "rate_limited"}}}
	tests := []struct {
		name       string
		p          Policy
		f          Failure
		idempotent bool
		want       string
		ok         bool
	}{
		{"first matcher", explicit, Failure{ExitCode: 7}, false, "exit:7", true},
		{"second matcher", explicit, Failure{Class: errs.ClassRateLimited}, false, "class:rate_limited", true},
		{"first of two that match", explicit, Failure{ExitCode: 7, Class: errs.ClassRateLimited}, false, "exit:7", true},
		{"no match", explicit, Failure{ExitCode: 1}, true, "", false},
		{"max zero", Policy{On: explicit.On}, Failure{ExitCode: 7}, true, "", false},
		{"default needs idempotent or retryable", DefaultPolicy(), Failure{Class: errs.ClassTransient}, false, "", false},
		{"default idempotent", DefaultPolicy(), Failure{Class: errs.ClassTransient}, true, "class:transient", true},
		{"default retryable", DefaultPolicy(), Failure{Class: errs.ClassRateLimited, Retryable: true}, false, "class:rate_limited", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := tc.p.Matched(tc.f, tc.idempotent)
			if ok != tc.ok || (ok && m.String() != tc.want) {
				t.Errorf("Matched = %v, %v; want %q, %v", m, ok, tc.want, tc.ok)
			}
			if got := tc.p.Match(tc.f, tc.idempotent); got != tc.ok {
				t.Errorf("Match = %v, want %v", got, tc.ok)
			}
		})
	}
}

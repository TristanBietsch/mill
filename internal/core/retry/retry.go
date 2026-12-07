// Package retry decides whether a failed node-run is tried again and after
// how long (spec §15.3, engine.md §7). It is pure: no clock, no I/O, no
// goroutines. The engine records the delay it gets from here as an event
// before acting on it, so replay never recomputes it.
package retry

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/TristanBietsch/mill/internal/errs"
)

// Backoff kinds.
const (
	KindExp    = "exp"
	KindLinear = "linear"
	KindFixed  = "fixed"
)

// Backoff is the delay schedule between attempts.
type Backoff struct {
	Kind    string        // exp | linear | fixed
	Initial time.Duration // first delay (the only delay for fixed)
	Factor  float64       // exp: multiplier per attempt, at least 1
	Step    time.Duration // linear: added per attempt
	Cap     time.Duration // exp, linear: upper bound; 0 = none
}

// Matcher kinds.
const (
	MatchExit  = "exit"
	MatchClass = "class"
	MatchCode  = "code"
)

// Matcher selects the failures a policy retries: exit:N, class:C or code:X
// (a Mxxxx code or a plugin code such as "linear/E_TEAM").
type Matcher struct{ Kind, Value string }

// Policy is a node's retry configuration.
type Policy struct {
	Max     int // retries after the first attempt; 0 = never retry
	Backoff Backoff
	On      []Matcher
	// Default marks the built-in policy: it additionally requires that the
	// part is idempotent or the failure says it is retryable (spec §15.3).
	Default bool
}

// Failure is what the engine knows about a failed attempt.
type Failure struct {
	Class      errs.Class
	Code       string
	ExitCode   int
	Retryable  bool
	RetryAfter time.Duration
}

// ParseBackoff parses "exp(2s, x2, max 5m)", "linear(2s, +2s, max 1m)" or
// "fixed(10s)". The max clause is optional for exp and linear.
func ParseBackoff(s string) (Backoff, error) {
	in := strings.TrimSpace(s)
	if in == "" {
		return Backoff{}, fmt.Errorf("backoff %q is empty", s)
	}
	open := strings.IndexByte(in, '(')
	if open < 0 {
		return Backoff{}, fmt.Errorf("backoff %q: missing \"(\"", s)
	}
	if !strings.HasSuffix(in, ")") {
		if strings.Contains(in, ")") {
			return Backoff{}, fmt.Errorf("backoff %q: unexpected trailing text after \")\"", s)
		}
		return Backoff{}, fmt.Errorf("backoff %q: missing \")\"", s)
	}
	kind := strings.TrimSpace(in[:open])
	body := in[open+1 : len(in)-1]
	if strings.ContainsAny(body, "()") {
		return Backoff{}, fmt.Errorf("backoff %q: unexpected parenthesis", s)
	}
	args := strings.Split(body, ",")
	for i := range args {
		args[i] = strings.TrimSpace(args[i])
	}
	if body = strings.TrimSpace(body); body == "" {
		args = nil
	}

	b := Backoff{Kind: kind}
	var capArg []string // the optional trailing "max <cap>" argument
	switch kind {
	case KindExp, KindLinear:
		if len(args) < 2 || len(args) > 3 {
			return Backoff{}, fmt.Errorf("backoff %q: %s takes 2 or 3 arguments, got %d", s, kind, len(args))
		}
		if len(args) == 3 {
			capArg = []string{args[2]}
		}
	case KindFixed:
		if len(args) != 1 {
			return Backoff{}, fmt.Errorf("backoff %q: fixed takes 1 argument, got %d", s, len(args))
		}
	default:
		return Backoff{}, fmt.Errorf("backoff %q: unknown kind %q (want exp, linear or fixed)", s, kind)
	}

	var err error
	if b.Initial, err = parseDuration(s, "initial delay", args[0]); err != nil {
		return Backoff{}, err
	}
	if b.Initial <= 0 {
		return Backoff{}, fmt.Errorf("backoff %q: initial delay must be positive", s)
	}

	switch kind {
	case KindExp:
		f, ok := strings.CutPrefix(args[1], "x")
		if !ok {
			return Backoff{}, fmt.Errorf("backoff %q: factor %q must look like x2", s, args[1])
		}
		b.Factor, err = strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(b.Factor) || math.IsInf(b.Factor, 0) {
			return Backoff{}, fmt.Errorf("backoff %q: bad factor %q", s, args[1])
		}
		if b.Factor < 1 {
			return Backoff{}, fmt.Errorf("backoff %q: factor %q must be at least 1", s, args[1])
		}
	case KindLinear:
		d, ok := strings.CutPrefix(args[1], "+")
		if !ok {
			return Backoff{}, fmt.Errorf("backoff %q: step %q must look like +2s", s, args[1])
		}
		if b.Step, err = parseDuration(s, "step", d); err != nil {
			return Backoff{}, err
		}
		if b.Step < 0 {
			return Backoff{}, fmt.Errorf("backoff %q: step must not be negative", s)
		}
	}

	if len(capArg) == 1 {
		v, ok := strings.CutPrefix(capArg[0], "max")
		if !ok || v == capArg[0] || (v != "" && !unicode.IsSpace(rune(v[0]))) {
			return Backoff{}, fmt.Errorf("backoff %q: third argument %q must look like max 5m", s, capArg[0])
		}
		if b.Cap, err = parseDuration(s, "max", strings.TrimSpace(v)); err != nil {
			return Backoff{}, err
		}
		if b.Cap < b.Initial {
			return Backoff{}, fmt.Errorf("backoff %q: max %v is below the initial delay %v", s, b.Cap, b.Initial)
		}
	}
	return b, nil
}

func parseDuration(in, what, v string) (time.Duration, error) {
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("backoff %q: bad duration for %s: %q", in, what, v)
	}
	return d, nil
}

// String returns the canonical form, which ParseBackoff accepts.
func (b Backoff) String() string {
	var sb strings.Builder
	sb.WriteString(b.Kind + "(" + b.Initial.String())
	switch b.Kind {
	case KindExp:
		sb.WriteString(", x" + strconv.FormatFloat(b.Factor, 'g', -1, 64))
	case KindLinear:
		sb.WriteString(", +" + b.Step.String())
	}
	if b.Cap > 0 && b.Kind != KindFixed {
		sb.WriteString(", max " + b.Cap.String())
	}
	sb.WriteString(")")
	return sb.String()
}

// Delay is the wait before retry number attempt (1 = the first retry),
// without jitter. It saturates at Cap, or at the largest Duration when
// there is no cap, so a huge attempt number never overflows.
func (b Backoff) Delay(attempt int) time.Duration {
	n := max(attempt, 1) - 1 // growth steps after the first delay
	limit := time.Duration(math.MaxInt64)
	if b.Cap > 0 && b.Kind != KindFixed {
		limit = b.Cap
	}
	var d time.Duration
	switch b.Kind {
	case KindExp:
		f := float64(b.Initial) * math.Pow(b.Factor, float64(n))
		if math.IsNaN(f) || f >= float64(limit) {
			return limit
		}
		d = time.Duration(f)
	case KindLinear:
		if b.Step > 0 && int64(n) > (int64(limit)-int64(b.Initial))/int64(b.Step) {
			return limit
		}
		d = b.Initial + b.Step*time.Duration(n)
	case KindFixed:
		return b.Initial
	default:
		return 0
	}
	return min(max(d, 0), limit)
}

// ParseMatcher parses "exit:1", "class:transient" or "code:M6201".
func ParseMatcher(s string) (Matcher, error) {
	in := strings.TrimSpace(s)
	if in == "" {
		return Matcher{}, fmt.Errorf("matcher %q is empty", s)
	}
	kind, value, ok := strings.Cut(in, ":")
	if !ok {
		return Matcher{}, fmt.Errorf("matcher %q: missing \":\"", s)
	}
	kind, value = strings.TrimSpace(kind), strings.TrimSpace(value)
	switch kind {
	case MatchExit:
		n, err := parseExit(value)
		if err != nil {
			return Matcher{}, fmt.Errorf("matcher %q: exit code %q must be an integer from 0 to 255", s, value)
		}
		value = strconv.Itoa(n)
	case MatchClass:
		if !knownClass(value) {
			return Matcher{}, fmt.Errorf("matcher %q: unknown class %q", s, value)
		}
	case MatchCode:
		if value == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
			return Matcher{}, fmt.Errorf("matcher %q: code must be non-empty and contain no whitespace", s)
		}
	default:
		return Matcher{}, fmt.Errorf("matcher %q: unknown kind %q (want exit, class or code)", s, kind)
	}
	return Matcher{Kind: kind, Value: value}, nil
}

func parseExit(v string) (int, error) {
	if v == "" || strings.Trim(v, "0123456789") != "" {
		return 0, fmt.Errorf("not a number")
	}
	n, err := strconv.Atoi(v)
	if err != nil || n > 255 {
		return 0, fmt.Errorf("out of range")
	}
	return n, nil
}

func knownClass(v string) bool {
	for _, c := range errs.Classes() {
		if string(c) == v {
			return true
		}
	}
	return false
}

// String returns "kind:value".
func (m Matcher) String() string { return m.Kind + ":" + m.Value }

func (m Matcher) matches(f Failure) bool {
	switch m.Kind {
	case MatchExit:
		n, err := parseExit(m.Value)
		return err == nil && f.ExitCode == n
	case MatchClass:
		return string(f.Class) == m.Value
	case MatchCode:
		return f.Code == m.Value
	}
	return false
}

// DefaultPolicy is the policy of a node that sets no retry (spec §15.3).
func DefaultPolicy() Policy {
	return Policy{
		Max:     2,
		Backoff: Backoff{Kind: KindExp, Initial: 2 * time.Second, Factor: 2, Cap: 5 * time.Minute},
		On: []Matcher{
			{Kind: MatchClass, Value: string(errs.ClassTransient)},
			{Kind: MatchClass, Value: string(errs.ClassRateLimited)},
		},
		Default: true,
	}
}

// Match reports whether the policy retries this failure at all, ignoring how
// many attempts are left. A non-idempotent part may have had side effects, so
// the default policy retries it only when the failure says it is retryable.
func (p Policy) Match(f Failure, idempotent bool) bool {
	_, ok := p.Matched(f, idempotent)
	return ok
}

// Matched is Match that also says which matcher selected the failure: the
// first in On that does. The engine records it as the reason for a retry.
func (p Policy) Matched(f Failure, idempotent bool) (Matcher, bool) {
	if p.Max <= 0 || len(p.On) == 0 {
		return Matcher{}, false
	}
	if p.Default && !idempotent && !f.Retryable {
		return Matcher{}, false
	}
	for _, m := range p.On {
		if m.matches(f) {
			return m, true
		}
	}
	return Matcher{}, false
}

// Jitter spreads d uniformly over [d/2, d] so retries of parallel node-runs
// do not land together. It is a pure function of (d, seed), which keeps the
// reducer replayable; d <= 0 gives 0.
func Jitter(d time.Duration, seed string) time.Duration {
	if d <= 0 {
		return 0
	}
	sum := sha256.Sum256([]byte(seed))
	h := int64(binary.BigEndian.Uint64(sum[:8]) >> 1) // 63 bits: never negative
	lo := int64(d / 2)
	span := int64(d) - lo // d - d/2 >= 1 for d >= 1
	if span < math.MaxInt64 {
		span++ // make d itself reachable
	}
	return time.Duration(lo + h%span)
}

// Next answers whether to retry after attempt failedAttempt failed (1 = the
// first try) and how long to wait. The wait is the jittered backoff, but
// never less than the provider's RetryAfter.
func (p Policy) Next(f Failure, idempotent bool, failedAttempt int, seed string) (delay time.Duration, ok bool) {
	if failedAttempt < 1 || failedAttempt > p.Max || !p.Match(f, idempotent) {
		return 0, false
	}
	d := Jitter(p.Backoff.Delay(failedAttempt), seed)
	return max(d, f.RetryAfter), true
}

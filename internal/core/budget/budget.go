// Package budget is a run's budget ledger: what a run has used against its
// limits. It is pure: no clock, no I/O, no goroutines. The engine feeds usage
// in and passes the run's active wall time on every check (engine.md §6,
// spec §15.5).
package budget

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
)

// Limit names, as they appear in pipeline files, events and error messages.
const (
	LimitTokens = "max_tokens"
	LimitWall   = "max_wall"
	LimitNodes  = "max_nodes"
)

// Limits are a run's limits. A zero field, or a negative one, means no limit.
type Limits struct {
	MaxTokens int64
	MaxWall   time.Duration
	MaxNodes  int
}

// Ledger is what a run has used against its limits. It is a value: every
// method that changes it returns a new Ledger and leaves the receiver alone.
type Ledger struct {
	limits   Limits
	tokens   int64
	nodeRuns int
}

// Hit describes a limit that has been exceeded.
type Hit struct {
	Limit string // LimitTokens, LimitWall or LimitNodes
	Used  int64  // tokens, milliseconds of wall time, or node-runs
	Max   int64  // the limit in the same unit
}

// New returns an empty ledger for the given limits.
func New(l Limits) Ledger { return Ledger{limits: l} }

// Limits returns the limits the ledger was created with.
func (l Ledger) Limits() Limits { return l.limits }

// Tokens returns the tokens used so far: input plus output, cache excluded.
func (l Ledger) Tokens() int64 { return l.tokens }

// NodeRuns returns the node-runs counted so far, retries included.
func (l Ledger) NodeRuns() int { return l.nodeRuns }

// AddUsage counts a usage report's input and output tokens. Cache tokens are
// not counted, negative fields count as zero, and the total saturates at
// math.MaxInt64 rather than wrapping.
func (l Ledger) AddUsage(u core.Usage) Ledger {
	l.tokens = satAdd(l.tokens, satAdd(max(u.TokensIn, 0), max(u.TokensOut, 0)))
	return l
}

// AddNodeRun counts one node-run about to be created. ok is false, and the
// ledger unchanged, when that would be node-run number MaxNodes+1.
func (l Ledger) AddNodeRun() (Ledger, bool) {
	if l.limits.MaxNodes > 0 && l.nodeRuns >= l.limits.MaxNodes {
		return l, false
	}
	l.nodeRuns++
	return l, true
}

// Exceeded reports the first limit that is over, checking tokens then wall.
// Reaching a limit exactly is not exceeding it. MaxNodes is enforced by
// AddNodeRun, not here.
func (l Ledger) Exceeded(wall time.Duration) (Hit, bool) {
	if m := l.limits.MaxTokens; m > 0 && l.tokens > m {
		return Hit{Limit: LimitTokens, Used: l.tokens, Max: m}, true
	}
	if m := l.limits.MaxWall; m > 0 && wall > m {
		return Hit{Limit: LimitWall, Used: wall.Milliseconds(), Max: m.Milliseconds()}, true
	}
	return Hit{}, false
}

// NodesHit is the Hit to report after AddNodeRun refused.
func (l Ledger) NodesHit() Hit {
	return Hit{Limit: LimitNodes, Used: int64(l.nodeRuns) + 1, Max: int64(l.limits.MaxNodes)}
}

// WallLeft is how long until MaxWall is exceeded. ok is false when there is
// no wall limit. The result is never negative.
func (l Ledger) WallLeft(wall time.Duration) (time.Duration, bool) {
	if l.limits.MaxWall <= 0 {
		return 0, false
	}
	return max(l.limits.MaxWall-max(wall, 0), 0), true
}

func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// ParseCount parses a count such as "1500", "500k", "2m", "1_000_000" or
// "1.5m". The suffix k means ×1 000 and m ×1 000 000, either case. A fraction
// needs a suffix and must give a whole number. The result is positive and fits
// in an int64. It does not use floats, so large values stay exact.
func ParseCount(s string) (int64, error) {
	bad := func() (int64, error) {
		return 0, fmt.Errorf("invalid count %q: want a positive whole number such as 1500, 500k, 2m or 1_000_000", s)
	}
	t := strings.ToLower(strings.TrimSpace(s))
	var mult int64 = 1
	var scaleDigits int
	switch {
	case strings.HasSuffix(t, "k"):
		mult, scaleDigits, t = 1_000, 3, t[:len(t)-1]
	case strings.HasSuffix(t, "m"):
		mult, scaleDigits, t = 1_000_000, 6, t[:len(t)-1]
	}
	whole, frac, hasFrac := strings.Cut(t, ".")
	if hasFrac && mult == 1 {
		return bad()
	}
	whole, ok := digits(whole)
	if !ok {
		return bad()
	}
	var fracVal int64
	if hasFrac {
		var ok bool
		if frac, ok = digits(frac); !ok {
			return bad()
		}
		frac = strings.TrimRight(frac, "0")
		if len(frac) > scaleDigits {
			return bad()
		}
		frac += strings.Repeat("0", scaleDigits-len(frac))
		fracVal = atoi(frac)
	}
	w, ok := parseInt(whole)
	if !ok || w > (math.MaxInt64-fracVal)/mult {
		return bad()
	}
	n := w*mult + fracVal
	if n <= 0 {
		return bad()
	}
	return n, nil
}

// digits strips underscores from s, which must be digits with single
// underscores between them.
func digits(s string) (string, bool) {
	if s == "" || s[0] == '_' || s[len(s)-1] == '_' || strings.Contains(s, "__") {
		return "", false
	}
	s = strings.ReplaceAll(s, "_", "")
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	return s, true
}

// parseInt parses decimal digits, reporting false on int64 overflow.
func parseInt(s string) (int64, bool) {
	var n int64
	for i := range len(s) {
		d := int64(s[i] - '0')
		if n > (math.MaxInt64-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

// atoi parses a short digit string already known to fit.
func atoi(s string) int64 {
	n, _ := parseInt(s)
	return n
}

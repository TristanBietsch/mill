package agents

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/TristanBietsch/mill/internal/core/retry"
	"github.com/TristanBietsch/mill/internal/errs"
)

// causeLines is how many trailing lines of unmatched error text the cause keeps.
const causeLines = 20

// classCode is the code a rule with no Code gets.
var classCode = map[errs.Class]string{
	errs.ClassRateLimited: "M6201",
	errs.ClassAuth:        "M6202",
	errs.ClassTransient:   "M6203",
}

// headlines are mill's own words for each code; vendor text goes in the cause.
var headlines = map[string]string{
	"M6201": "agent %q is rate limited",
	"M6202": "agent %q is not signed in",
	"M6203": "agent %q provider is unavailable",
	"M6204": "agent %q hit its usage limit",
}

// Normalize turns a failed call into a coded error (translation point T3).
// what says how it ended ("exit 3", "killed by signal (…)", or "" when the
// agent reported an error with exit 0). errText is the agent's own error
// text: the is_error result, then at most 32 KiB of stderr; never the
// transcript, which can quote item data. It never returns nil.
func Normalize(e Entry, what, errText string) *errs.Error {
	for _, r := range e.Errors {
		loc := r.Match.FindStringIndex(errText)
		if loc == nil {
			continue
		}
		return ruleError(e, r, what, matchedLine(errText, loc[0]), errText)
	}
	out := errs.Wrap(errors.New(tail(errText)), "M6300", "%s", failed(e.ID, what))
	return out.WithHelp("run the agent by hand to check it is installed and signed in")
}

func ruleError(e Entry, r Rule, what, line, errText string) *errs.Error {
	code := r.Code
	if code == "" {
		if code = classCode[r.Class]; code == "" {
			code = "M6300"
		}
	}
	msg := failed(e.ID, what)
	if h, ok := headlines[code]; ok {
		msg = fmt.Sprintf(h, e.ID)
	}
	out := errs.Wrap(errors.New(truncate(line, previewBytes)), code, "%s", msg).WithClass(r.Class).WithHelp(r.Help)
	out.Retryable = r.Retryable && e.ReadOnly

	limit := retry.DefaultPolicy().Backoff.Cap
	if d, ok := retryAfter(r, errText); ok {
		if d > limit {
			// A long reset would hold the run for hours; fail now instead.
			out.Retryable = false
			out = out.WithHelp(fmt.Sprintf("the limit resets in %v; rerun then, or use another agent", d))
		} else {
			out.RetryAfter = d
		}
	}
	return out
}

// retryAfter reads group 1 of the rule's RetryAfter pattern as seconds. The
// count is clamped to the largest whole-second Duration before it is
// multiplied, so it cannot overflow; any real reset time is kept as is.
func retryAfter(r Rule, text string) (time.Duration, bool) {
	if r.RetryAfter == nil {
		return 0, false
	}
	m := r.RetryAfter.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(min(n, int64(math.MaxInt64/time.Second))) * time.Second, true
}

func failed(id, what string) string {
	if what == "" {
		return fmt.Sprintf("agent %q reported an error", id)
	}
	return fmt.Sprintf("agent %q failed: %s", id, what)
}

// matchedLine is the line of s that holds byte offset i, trimmed.
func matchedLine(s string, i int) string {
	start := strings.LastIndexByte(s[:i], '\n') + 1
	end := len(s)
	if j := strings.IndexByte(s[i:], '\n'); j >= 0 {
		end = i + j
	}
	return strings.TrimSpace(s[start:end])
}

// tail is the last causeLines lines of s, or a placeholder when s is blank.
func tail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(no error output)"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > causeLines {
		lines = lines[len(lines)-causeLines:]
	}
	return strings.Join(lines, "\n")
}

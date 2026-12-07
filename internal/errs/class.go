package errs

// Class groups errors by how mill reacts to them (spec §29.6). Retry
// policies and exit codes key off the class, never the message text.
type Class string

// The error classes of spec §29.6.
const (
	ClassUser        Class = "user"
	ClassNotFound    Class = "not_found"
	ClassAmbiguous   Class = "ambiguous"
	ClassConflict    Class = "conflict"
	ClassRefused     Class = "refused"
	ClassUnreachable Class = "unreachable"
	ClassTransient   Class = "transient"
	ClassRateLimited Class = "rate_limited"
	ClassAuth        Class = "auth"
	ClassTimeout     Class = "timeout"
	ClassBudget      Class = "budget"
	ClassCancelled   Class = "cancelled"
	ClassAgent       Class = "agent"
	ClassInternal    Class = "internal"
)

// Classes lists every class in spec order.
func Classes() []Class {
	return []Class{
		ClassUser, ClassNotFound, ClassAmbiguous, ClassConflict, ClassRefused,
		ClassUnreachable, ClassTransient, ClassRateLimited, ClassAuth,
		ClassTimeout, ClassBudget, ClassCancelled, ClassAgent, ClassInternal,
	}
}

// exitCodes maps each class to its process exit code (spec §17.2, §29.6).
var exitCodes = map[Class]int{
	ClassUser:        5,
	ClassNotFound:    2,
	ClassAmbiguous:   3,
	ClassConflict:    6,
	ClassRefused:     6,
	ClassUnreachable: 4,
	ClassTransient:   1,
	ClassRateLimited: 1,
	ClassAuth:        1,
	ClassTimeout:     7,
	ClassBudget:      9,
	ClassCancelled:   1,
	ClassAgent:       1,
	ClassInternal:    1,
}

// ExitCode maps err to a process exit code by its class: 0 for nil, 1 for an
// error with no *Error in its chain (it is treated as internal).
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if c, ok := exitCodes[ClassOf(err)]; ok {
		return c
	}
	return 1
}

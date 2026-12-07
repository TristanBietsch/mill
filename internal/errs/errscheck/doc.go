// Package errscheck holds the errors-check gate (spec §29.11, errors.md §2):
// a test that scans the module and fails when an error code is unregistered,
// unused, undocumented, has no golden, or is created in a layer its range
// does not allow. It has no non-test code.
package errscheck

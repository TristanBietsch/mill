//go:build !unix

package cli

// onResize does nothing where there is no SIGWINCH: the live view keeps the
// size it started with.
func onResize(func()) (stop func()) { return func() {} }

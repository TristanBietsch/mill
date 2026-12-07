package cmdio

import (
	"bytes"
	"errors"
	"sync"
)

// MaxCapture is how much output a part keeps in memory from one command.
const MaxCapture = 64 << 20

// ErrCaptureFull is the write error once a Capture is full.
var ErrCaptureFull = errors.New("output is over 64 MiB")

// Capture keeps what a command prints, up to MaxCapture bytes. It is safe
// for concurrent use, so stdout and stderr may share one. The write that
// would pass the cap keeps nothing, fails and calls OnFull once, which
// should stop the command.
type Capture struct {
	OnFull func()

	mu   sync.Mutex
	buf  bytes.Buffer
	full bool
}

func (c *Capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.full || c.buf.Len()+len(p) > MaxCapture {
		if !c.full && c.OnFull != nil {
			c.OnFull()
		}
		c.full = true
		return 0, ErrCaptureFull
	}
	return c.buf.Write(p)
}

// Bytes returns what was kept. Call it after the command has exited.
func (c *Capture) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Bytes()
}

// Full reports whether the command printed more than MaxCapture bytes.
func (c *Capture) Full() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.full
}

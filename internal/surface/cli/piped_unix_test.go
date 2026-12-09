//go:build unix

package cli

import (
	"bytes"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Only a FIFO or a regular file on stdin is a piped pipeline. A socket,
// which ssh and docker -i hand a program, is not: validate, render and fmt
// with no file give M1308 at once instead of waiting for input.
func TestPiped_OnlyFIFOOrFile(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	sock, peer := os.NewFile(uintptr(fds[0]), "sock"), os.NewFile(uintptr(fds[1]), "peer")
	defer sock.Close()
	defer peer.Close() // held open: a read would block forever

	for _, cmd := range []string{"validate", "render", "fmt"} {
		done := make(chan string, 1)
		go func() {
			var out, errOut bytes.Buffer
			Main([]string{cmd}, sock, &out, &errOut)
			done <- errOut.String()
		}()
		select {
		case stderr := <-done:
			if !strings.Contains(stderr, "M1308") {
				t.Errorf("%s on a socket: stderr %q, want M1308", cmd, stderr)
			}
		case <-time.After(5 * time.Second): //nolint:forbidigo // test timeout
			t.Fatalf("%s blocked reading a socket", cmd)
		}
	}

	// A FIFO is a pipe.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("%% mill: 1\nflowchart TD\n    a\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	defer r.Close()
	var out bytes.Buffer
	if code := Main([]string{"fmt"}, r, &out, &bytes.Buffer{}); code != 0 || !strings.Contains(out.String(), "a[a]") {
		t.Errorf("fmt on a pipe: exit %d, %q", code, out.String())
	}

	// /dev/null is a character device: not a pipe.
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if piped(null) {
		t.Error("/dev/null counted as a pipe")
	}
}

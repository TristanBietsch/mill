//go:build unix

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMainRunSIGTERM covers SIGTERM (testscript's kill only sends INT and
// KILL): the run ends cancelled, exit 1.
func TestMainRunSIGTERM(t *testing.T) {
	p, data := pipelineFile(t, "mill: 1\nname: z\nnodes:\n  nap:\n    uses: sh\n    with: {run: \"sleep 312\"}\n")
	type result struct {
		code   int
		stderr string
	}
	done := make(chan result, 1)
	go func() {
		var out, errOut bytes.Buffer
		code := Main([]string{"run", p}, strings.NewReader(""), &out, &errOut)
		done <- result{code, errOut.String()}
	}()
	// Wait for the node to start: by then the signal handler is installed.
	deadline := time.Now().Add(10 * time.Second) //nolint:forbidigo // test timeout
	for {
		evs, _ := filepath.Glob(filepath.Join(data, "runs", "*", "events.jsonl"))
		if len(evs) == 1 {
			if b, _ := os.ReadFile(evs[0]); bytes.Contains(b, []byte("NodeRunStarted")) {
				break
			}
		}
		if time.Now().After(deadline) { //nolint:forbidigo // test timeout
			t.Fatal("node never started")
		}
		time.Sleep(20 * time.Millisecond) //nolint:forbidigo // poll in test
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.code != 1 || !strings.Contains(r.stderr, "cancelled · ") || strings.Contains(r.stderr, "context canceled") {
			t.Errorf("code=%d stderr=%q", r.code, r.stderr)
		}
	case <-time.After(15 * time.Second): //nolint:forbidigo // test timeout
		t.Fatal("run did not stop after SIGTERM")
	}
}

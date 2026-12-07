//go:build unix

package local_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

// Invariant 8: cancelling a run leaves no grandchild of an agent node, and
// the node never shows failed.
func TestLocal_CancelNeverFailed(t *testing.T) {
	t.Setenv("PATH", buildEchoAgent(t)+string(os.PathListSeparator)+"/usr/bin:/bin") // never a dir that could hold the real claude
	pidfile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type outcome struct {
		res local.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := local.Run(ctx, local.Options{
			File:      "../../../../examples/cancel.mill.yaml",
			Inputs:    map[string]any{"secs": json.Number("318"), "pidfile": pidfile},
			StoreRoot: t.TempDir(),
		})
		done <- outcome{res, err}
	}()

	var pid int
	deadline := time.Now().Add(10 * time.Second) //nolint:forbidigo // test timeout
	for pid == 0 {
		if b, err := os.ReadFile(pidfile); err == nil {
			var perr error
			if pid, perr = strconv.Atoi(string(b)); perr != nil {
				t.Fatalf("pid file %q: %v", b, perr)
			}
			break
		}
		if time.Now().After(deadline) { //nolint:forbidigo // test timeout
			t.Fatal("pid file never appeared")
		}
		time.Sleep(10 * time.Millisecond) //nolint:forbidigo // poll in test
	}
	cancel()

	var o outcome
	select {
	case o = <-done:
	case <-time.After(15 * time.Second): //nolint:forbidigo // test timeout
		t.Fatal("run did not return after cancel")
	}
	if !errors.Is(o.err, context.Canceled) || o.res.State != "cancelled" {
		t.Fatalf("res = %+v, err = %v; want cancelled", o.res, o.err)
	}

	// kill(pid, 0) also succeeds on a zombie, so poll until ESRCH.
	deadline = time.Now().Add(6 * time.Second) //nolint:forbidigo // test timeout
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) { //nolint:forbidigo // test timeout
			t.Fatalf("child %d still alive 6s after the run returned", pid)
		}
		time.Sleep(20 * time.Millisecond) //nolint:forbidigo // poll in test
	}

	raw, err := os.ReadFile(filepath.Join(o.res.Dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var lastFinish string
	var started int
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		var ev struct {
			Type string `json:"type"`
			Data struct {
				State string `json:"state"`
			} `json:"data"`
		}
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("bad event line %q: %v", sc.Bytes(), err)
		}
		switch ev.Type {
		case "NodeRunStarted":
			started++
		case "NodeRunFinished":
			if ev.Data.State == "failed" {
				t.Errorf("a node-run finished failed: %s", sc.Bytes())
			}
			lastFinish = ev.Data.State
		}
	}
	if started != 1 {
		t.Errorf("NodeRunStarted count = %d, want 1 (nothing starts after the cancel)", started)
	}
	if lastFinish != "cancelled" {
		t.Errorf("last NodeRunFinished state = %q, want cancelled", lastFinish)
	}
}

//go:build unix

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestEcho_SpawnChild(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "echo-agent")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	pidfile := filepath.Join(t.TempDir(), "pid")
	cmd := exec.Command(bin)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stdin = strings.NewReader("@echo:spawn-child 319 " + pidfile)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	deadline := time.Now().Add(10 * time.Second) //nolint:forbidigo // test timeout
	var pid int
	for {
		if b, err := os.ReadFile(pidfile); err == nil {
			if pid, err = strconv.Atoi(string(b)); err != nil {
				t.Fatalf("pid file %q: %v", b, err)
			}
			break
		}
		if time.Now().After(deadline) { //nolint:forbidigo // test timeout
			t.Fatal("pid file never appeared")
		}
		time.Sleep(10 * time.Millisecond) //nolint:forbidigo // poll in test
	}
	out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil || strings.TrimSpace(string(out)) != "sleep 319" {
		t.Fatalf("ps of pid %d = %q, %v; want a live %q", pid, out, err, "sleep 319")
	}
	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != cmd.Process.Pid {
		t.Errorf("child pgid = %d, %v; want the agent's group %d", pgid, err, cmd.Process.Pid)
	}
}

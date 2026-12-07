// Command echoagent is a fake headless agent for tests; it is built as
// mill-echo-agent. It reads stdin and prints one line of JSON, the shape of
// the "echo" registry entry (stdout-json):
//
//	{"result":"echo: <first 200 bytes>","usage":{"input_tokens":<bytes read>,"output_tokens":<bytes of result>}}
//
// ECHO_AGENT_EXIT=<n> writes "boom" to stderr and exits n; ECHO_AGENT_JSON=1
// makes the result text {"ok":true} instead of the echo.
//
// Directives in the prompt (testing.md §3):
//
//	@echo:rate-limit <n> <secs>  the first n calls of a node print
//	                             "429 rate limit, retry after <secs>s" to
//	                             stderr and exit 1; later calls answer
//	@echo:fail <exit> <text>     print <text> to stderr and exit <exit>
//	@echo:spawn-child <secs> <pidfile>
//	                             start "sleep <secs>" in the agent's own
//	                             process group, write its pid to <pidfile>
//	                             (via <pidfile>.tmp and a rename), wait for it
//
// rate-limit counts calls per node (MILL_RUN_ID, MILL_NODE_ID) with files
// $TMPDIR/mill-echo-<run>-<node>.<k> created with O_EXCL, so concurrent
// calls of one node cannot both take the same slot.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/TristanBietsch/mill/internal/proc"
)

type usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type reply struct {
	Result string `json:"result"`
	Usage  usage  `json:"usage"`
}

var (
	rateLimitRe = regexp.MustCompile(`@echo:rate-limit (\d{1,6}) (\d{1,6})`)
	failRe      = regexp.MustCompile(`@echo:fail (\d{1,3}) ([^\n]*)`)
	spawnRe     = regexp.MustCompile(`@echo:spawn-child (\d{1,6}) (\S+)`)
)

func main() {
	if v := os.Getenv("ECHO_AGENT_EXIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = 1
		}
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(n)
	}
	in, _ := io.ReadAll(os.Stdin)
	directives(string(in))
	read := len(in)
	if len(in) > 200 {
		in = in[:200]
	}
	result := fmt.Sprintf("echo: %s", in)
	if os.Getenv("ECHO_AGENT_JSON") == "1" {
		result = `{"ok":true}`
	}
	out, err := json.Marshal(reply{Result: result, Usage: usage{InputTokens: read, OutputTokens: len(result)}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}

// directives exits early when the prompt asks for a failure.
func directives(prompt string) {
	if m := failRe.FindStringSubmatch(prompt); m != nil {
		code, _ := strconv.Atoi(m[1])
		fmt.Fprintln(os.Stderr, m[2])
		os.Exit(code)
	}
	if m := spawnRe.FindStringSubmatch(prompt); m != nil {
		spawnChild(m[1], m[2])
	}
	if m := rateLimitRe.FindStringSubmatch(prompt); m != nil {
		n, _ := strconv.Atoi(m[1])
		if takeSlot(n) {
			fmt.Fprintf(os.Stderr, "429 rate limit, retry after %ss\n", m[2])
			os.Exit(1)
		}
	}
}

// takeSlot reports whether this call is one of the node's first n: it creates
// the first of the n slot files that does not exist yet.
func takeSlot(n int) bool {
	base := filepath.Join(os.TempDir(), fmt.Sprintf("mill-echo-%s-%s", os.Getenv("MILL_RUN_ID"), os.Getenv("MILL_NODE_ID")))
	for k := 1; k <= n; k++ {
		f, err := os.OpenFile(fmt.Sprintf("%s.%d", base, k), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // test helper; the path is the test's own TMPDIR and ids
		if err == nil {
			_ = f.Close()
			return true
		}
		if !errors.Is(err, fs.ErrExist) {
			fmt.Fprintln(os.Stderr, "echo agent:", err)
			os.Exit(1)
		}
	}
	return false
}

// spawnChild starts "sleep secs" in this process's group (no Setpgid, so a
// group kill reaches it), writes its pid atomically and waits for it.
func spawnChild(secs, pidfile string) {
	child := proc.Command("sleep", secs) // not proc.Start: the child must stay in this process group
	if err := child.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "echo agent:", err)
		os.Exit(1)
	}
	tmp := pidfile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil { //nolint:gosec // test helper
		fmt.Fprintln(os.Stderr, "echo agent:", err)
		os.Exit(1)
	}
	if err := os.Rename(tmp, pidfile); err != nil {
		fmt.Fprintln(os.Stderr, "echo agent:", err)
		os.Exit(1)
	}
	_ = child.Wait()
}

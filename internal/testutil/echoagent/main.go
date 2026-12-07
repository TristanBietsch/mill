// Command echoagent is a fake headless agent for tests; it is built as
// mill-echo-agent. It reads stdin and writes "echo: <first 200 bytes>".
// ECHO_AGENT_EXIT=<n> writes "boom" to stderr and exits n; ECHO_AGENT_JSON=1
// prints {"ok":true} instead.
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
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
	if os.Getenv("ECHO_AGENT_JSON") == "1" {
		fmt.Println(`{"ok":true}`)
		return
	}
	in, _ := io.ReadAll(os.Stdin)
	if len(in) > 200 {
		in = in[:200]
	}
	fmt.Printf("echo: %s\n", in)
}

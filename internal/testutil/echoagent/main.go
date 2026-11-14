// Command echoagent is a fake headless agent for tests; it is built as
// mill-echo-agent. It reads stdin and prints one line of JSON, the shape of
// the "echo" registry entry (stdout-json):
//
//	{"result":"echo: <first 200 bytes>","usage":{"input_tokens":<bytes read>,"output_tokens":<bytes of result>}}
//
// ECHO_AGENT_EXIT=<n> writes "boom" to stderr and exits n; ECHO_AGENT_JSON=1
// makes the result text {"ok":true} instead of the echo.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
)

type usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type reply struct {
	Result string `json:"result"`
	Usage  usage  `json:"usage"`
}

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

// Package agents is the registry of headless agent CLIs mill can drive and the
// code that builds their argv and reads their output (L5).
package agents

// Entry describes one headless agent CLI.
type Entry struct {
	ID           string
	Command      []string            // executable and fixed leading args
	Models       map[string][]string // model name -> extra argv
	HeadlessArgs []string            // args that make the CLI run once and exit
	Output       string              // "stdout-json" | "stdout-text"
	ResultPath   string              // dotted JSON path of the final text (stdout-json)
	UsageIn      string              // dotted JSON path of input tokens
	UsageOut     string              // dotted JSON path of output tokens

	// PromptStdin sends the prompt on stdin; otherwise it is the last argv
	// element, after a "--" separator.
	PromptStdin bool
}

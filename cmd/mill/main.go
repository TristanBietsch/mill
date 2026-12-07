// Command mill runs mill pipelines from the terminal.
package main

import (
	"os"

	"github.com/TristanBietsch/mill/internal/surface/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

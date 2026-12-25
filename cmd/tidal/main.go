// Command tidal wires the terminal to the application and its adapters.
package main

import (
	"fmt"
	"os"

	"tidal-cli/internal/cli"
)

func main() {
	if err := cli.NewRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

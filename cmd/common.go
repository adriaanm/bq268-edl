package cmd

import (
	"fmt"
	"os"
)

func requireLoader(loader string) {
	if loader == "" {
		fmt.Fprintln(os.Stderr, "error: --loader is required")
		os.Exit(1)
	}
	if _, err := os.Stat(loader); err != nil {
		fmt.Fprintf(os.Stderr, "error: loader file not found: %s\n", loader)
		os.Exit(1)
	}
}

package cmd

import (
	"flag"
	"fmt"
	"os"
)

// Reset reboots the device.
func Reset(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("reset", flag.ExitOnError)
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "reset: loader=%s verbose=%v\n", *loader, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

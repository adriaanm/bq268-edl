package cmd

import (
	"flag"
	"fmt"
	"os"
)

// PrintGPT prints the partition table from the device.
func PrintGPT(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("printgpt", flag.ExitOnError)
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "printgpt: loader=%s verbose=%v\n", *loader, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

package cmd

import (
	"flag"
	"fmt"
	"os"
)

// Restore writes partitions from a dump directory back to the device.
func Restore(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	in := fs.String("in", "", "Input directory (created by backup)")
	force := fs.Bool("force", false, "Override partition layout mismatch")
	yes := fs.Bool("yes", false, "Skip confirmation prompt")
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "restore: loader=%s in=%s force=%v yes=%v verbose=%v\n",
		*loader, *in, *force, *yes, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

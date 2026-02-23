package cmd

import (
	"flag"
	"fmt"
	"os"
)

// Verify SHA256 checks a dump directory against the live device.
func Verify(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	in := fs.String("in", "", "Input directory (created by backup)")
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "verify: loader=%s in=%s verbose=%v\n", *loader, *in, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

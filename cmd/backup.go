package cmd

import (
	"flag"
	"fmt"
	"os"
)

// Backup reads all partitions + GPT from the device to a directory.
func Backup(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	out := fs.String("out", "./dump", "Output directory")
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "backup: loader=%s out=%s verbose=%v\n", *loader, *out, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

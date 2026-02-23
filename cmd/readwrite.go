package cmd

import (
	"flag"
	"fmt"
	"os"
)

// Read reads a single partition to a file.
func Read(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("read", flag.ExitOnError)
	partition := fs.String("p", "", "Partition name")
	out := fs.String("o", "", "Output file")
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "read: loader=%s partition=%s out=%s verbose=%v\n",
		*loader, *partition, *out, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

// Write writes a file to a single partition.
func Write(args []string, loader *string, verbose *bool) {
	fs := flag.NewFlagSet("write", flag.ExitOnError)
	partition := fs.String("p", "", "Partition name")
	in := fs.String("i", "", "Input file")
	fs.Parse(args)

	requireLoader(*loader)

	fmt.Fprintf(os.Stderr, "write: loader=%s partition=%s in=%s verbose=%v\n",
		*loader, *partition, *in, *verbose)
	fmt.Fprintln(os.Stderr, "not yet implemented")
	os.Exit(1)
}

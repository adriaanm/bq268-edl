package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/adriaan/bq268-edl/cmd"
)

const version = "0.1.0"

func main() {
	log.SetFlags(0)
	log.SetPrefix("bq268-edl: ")

	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	// Global flags
	loader := flag.String("loader", "", "Path to Firehose programmer binary (.mbn)")
	verbose := flag.Bool("verbose", false, "Enable protocol-level debug logging")

	subcommand := os.Args[1]
	// Remaining args passed to subcommand flag sets
	args := os.Args[2:]

	switch subcommand {
	case "backup":
		cmd.Backup(args, loader, verbose)
	case "restore":
		cmd.Restore(args, loader, verbose)
	case "verify":
		cmd.Verify(args, loader, verbose)
	case "printgpt":
		cmd.PrintGPT(args, loader, verbose)
	case "read":
		cmd.Read(args, loader, verbose)
	case "write":
		cmd.Write(args, loader, verbose)
	case "reset":
		cmd.Reset(args, loader, verbose)
	case "version":
		fmt.Println(version)
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", subcommand)
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `bq268-edl — correct EDL backup/restore tool for msm8909

Usage:
  bq268-edl <command> [flags]

Commands:
  backup    Read all partitions + GPT to directory
  restore   Write partitions back from directory
  verify    SHA256 verify dump against device
  printgpt  Print partition table
  read      Read single partition
  write     Write single partition
  reset     Reboot device
  version   Print tool version

Global flags:
  --loader PATH    Path to Firehose programmer binary (.mbn)
  --verbose        Enable protocol-level debug logging`)
}

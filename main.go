package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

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

	// Parse global flags from all args, stopping at the subcommand.
	// We define them on the default FlagSet but parse only up to the subcommand.
	loader := flag.String("loader", "loader/fhprg_peek.bin", "Path to Firehose programmer binary (.mbn)")
	verbose := flag.Bool("verbose", false, "Enable protocol-level debug logging")
	showLogs := flag.Bool("show-logs", false, "Print firehose <log> messages from device responses")

	// Find the subcommand: first non-flag argument.
	// We allow global flags before the subcommand, e.g.:
	//   bq268-edl --loader prog.mbn backup --out ./dump
	//   bq268-edl backup --loader prog.mbn --out ./dump  (global flags after subcommand too)
	// Strategy: parse up to first non-flag arg as subcommand.
	// Parse global flags; flag.Parse stops at the first non-flag argument.
	// Subcommand and its own flags are left in flag.Args().
	flag.Parse()

	// Resolve a relative loader path relative to the binary, not the working directory.
	if !filepath.IsAbs(*loader) {
		if exe, err := os.Executable(); err == nil {
			*loader = filepath.Join(filepath.Dir(exe), *loader)
		}
	}

	rest := flag.Args()

	subcommand := ""
	var subArgs []string
	if len(rest) > 0 {
		subcommand = rest[0]
		subArgs = rest[1:]
	}

	if subcommand == "" {
		// All args were flags — try to parse them.
		flag.Parse()
		usage()
		os.Exit(1)
	}

	switch subcommand {
	case "backup":
		cmd.Backup(subArgs, loader, verbose, showLogs)
	case "restore":
		cmd.Restore(subArgs, loader, verbose, showLogs)
	case "verify":
		cmd.Verify(subArgs, loader, verbose, showLogs)
	case "printgpt":
		cmd.PrintGPT(subArgs, loader, verbose, showLogs)
	case "read":
		cmd.Read(subArgs, loader, verbose, showLogs)
	case "write":
		cmd.Write(subArgs, loader, verbose, showLogs)
	case "storageinfo":
		cmd.StorageInfo(subArgs, loader, verbose, showLogs)
	case "reset":
		cmd.Reset(subArgs, loader, verbose, showLogs)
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
  bq268-edl [global flags] <command> [command flags]

Commands:
  backup    --out ./dump          Read all partitions + GPT to directory
  restore   --in  ./dump          Write partitions back from directory
  verify    --in  ./dump          SHA256 verify dump against device
  printgpt                        Print partition table
  storageinfo                     Print eMMC storage information
  read      -p boot -o boot.img   Read single partition
  write     -p boot -i boot.img   Write single partition
  reset                           Reboot device
  version                         Print tool version

Global flags:
  --loader PATH    Path to Firehose programmer binary (.mbn)  [default: loader/fhprg_peek.bin]
  --verbose        Enable protocol-level debug logging
  --show-logs      Print firehose <log> messages from device responses`)
}

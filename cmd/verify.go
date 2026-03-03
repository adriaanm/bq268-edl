package cmd

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/adriaan/bq268-edl/manifest"
)

// Verify SHA256 checks a dump directory against the live device.
func Verify(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	in := fs.String("in", "", "Input directory (created by backup)")
	fs.Parse(args)

	requireLoader(*loader)
	requireDir(*in)

	mfst, err := manifest.Load(*in)
	if err != nil {
		log.Fatalf("load manifest: %v", err)
	}

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	fmt.Printf("Verifying %d partitions against device...\n\n", len(mfst.Partitions))

	failures := 0
	for i, p := range mfst.Partitions {
		fmt.Printf("[%d/%d] %-20s ...", i+1, len(mfst.Partitions), p.Name)

		deviceHex, err := sess.GetSHA256(p.StartSector, p.NumSectors)
		if err != nil {
			fmt.Printf(" ERROR: %v\n", err)
			failures++
			continue
		}
		if deviceHex == "" {
			fmt.Printf(" SKIP (device SHA256 not supported)\n")
			continue
		}
		if deviceHex != p.SHA256 {
			fmt.Printf(" MISMATCH\n")
			fmt.Printf("    manifest: %s\n", p.SHA256)
			fmt.Printf("    device:   %s\n", deviceHex)
			failures++
			continue
		}
		fmt.Printf(" OK\n")
	}

	fmt.Println()
	if failures > 0 {
		fmt.Fprintf(os.Stderr, "%d partition(s) FAILED verification\n", failures)
		os.Exit(1)
	}
	fmt.Println("All partitions verified OK.")

	// Also verify local files match manifest SHA256.
	fmt.Println("\nVerifying local files against manifest...")
	fileFailures := verifyLocalFiles(*in, mfst)
	if fileFailures > 0 {
		fmt.Fprintf(os.Stderr, "%d file(s) FAILED local SHA256 check\n", fileFailures)
		os.Exit(1)
	}
	fmt.Println("All local files match manifest.")
}

// verifyLocalFiles checks each partition file's SHA256 against the manifest.
func verifyLocalFiles(dir string, mfst *manifest.Manifest) int {
	failures := 0
	for _, p := range mfst.Partitions {
		path := filepath.Join(dir, p.File)
		sha, err := sha256File(path)
		if err != nil {
			fmt.Printf("  %-20s ERROR: %v\n", p.Name, err)
			failures++
			continue
		}
		if sha != p.SHA256 {
			fmt.Printf("  %-20s MISMATCH\n    file:     %s\n    manifest: %s\n", p.Name, sha, p.SHA256)
			failures++
		} else {
			fmt.Printf("  %-20s OK\n", p.Name)
		}
	}
	return failures
}

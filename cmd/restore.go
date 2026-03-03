package cmd

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/adriaan/bq268-edl/gpt"
	"github.com/adriaan/bq268-edl/manifest"
)

// Restore writes partitions from a dump directory back to the device.
func Restore(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	in := fs.String("in", "", "Input directory (created by backup)")
	force := fs.Bool("force", false, "Override partition layout mismatch")
	yes := fs.Bool("yes", false, "Skip confirmation prompt")
	verify := fs.Bool("verify", false, "Read back each partition after writing to verify")
	noPad := fs.Bool("no-pad", false, "Fail instead of zero-padding images shorter than the partition")
	fs.Parse(args)

	requireLoader(*loader)
	requireDir(*in)

	mfst, err := manifest.Load(*in)
	if err != nil {
		log.Fatalf("load manifest: %v", err)
	}

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	// --- Pre-restore safety check: read current GPT ---
	fmt.Println("Reading current device GPT for safety check...")
	var gpBuf bytes.Buffer
	if _, err := sess.ReadSectors(0, 34, &gpBuf, nil); err != nil {
		log.Fatalf("read device GPT: %v", err)
	}
	currentTbl, err := gpt.Parse(gpBuf.Bytes())
	if err != nil {
		log.Fatalf("parse device GPT: %v", err)
	}

	// Compare partition layout.
	if !*force {
		if mismatches := checkLayout(mfst, currentTbl); len(mismatches) > 0 {
			fmt.Fprintln(os.Stderr, "PARTITION LAYOUT MISMATCH:")
			for _, m := range mismatches {
				fmt.Fprintln(os.Stderr, " ", m)
			}
			fmt.Fprintln(os.Stderr, "\nUse --force to override.")
			os.Exit(1)
		}
	}

	// Print what will be written and require confirmation.
	fmt.Printf("\nWill restore %d partitions from %s:\n", len(mfst.Partitions), *in)
	for _, p := range mfst.Partitions {
		fmt.Printf("  %-20s %10d sectors (%s)\n", p.Name, p.NumSectors, humanSize(p.SizeBytes))
	}

	if !*yes {
		fmt.Print("\nProceed? [y/N] ")
		sc := bufio.NewScanner(os.Stdin)
		sc.Scan()
		if strings.ToLower(strings.TrimSpace(sc.Text())) != "y" {
			fmt.Println("Aborted.")
			os.Exit(0)
		}
	}

	// --- Restore each partition ---
	for i, p := range mfst.Partitions {
		path := filepath.Join(*in, p.File)
		fmt.Printf("[%d/%d] %-20s ...\n", i+1, len(mfst.Partitions), p.Name)

		fi, err := os.Stat(path)
		if err != nil {
			log.Fatalf("stat %s: %v", path, err)
		}
		partSize := int64(p.SizeBytes)
		if fi.Size() > partSize {
			log.Fatalf("partition %s: image (%d B) is larger than partition (%d B)",
				p.Name, fi.Size(), partSize)
		}
		pad := fi.Size() < partSize
		if pad && *noPad {
			log.Fatalf("partition %s: image (%d B) is shorter than partition (%d B); remove --no-pad to zero-pad",
				p.Name, fi.Size(), partSize)
		}

		// Verify local file SHA256 against the manifest, unless we are padding
		// (a smaller custom image has a different SHA than the backup by definition).
		if !pad {
			localSHA, err := sha256File(path)
			if err != nil {
				log.Fatalf("sha256 %s: %v", path, err)
			}
			if localSHA != p.SHA256 {
				log.Fatalf("partition %s: local file SHA256 mismatch\n  file:     %s\n  manifest: %s",
					p.Name, localSHA, p.SHA256)
			}
		}

		if pad {
			fmt.Printf("  padding %d zero bytes\n", partSize-fi.Size())
		}

		f, err := os.Open(path)
		if err != nil {
			log.Fatalf("open %s: %v", path, err)
		}

		progress := makeProgress(p.SizeBytes)
		writeSHA, err := sess.WriteSectors(p.StartSector, p.NumSectors, f, progress, pad)
		f.Close()
		if err != nil {
			log.Fatalf("write partition %s: %v", p.Name, err)
		}

		if *verify {
			fmt.Printf("  Verifying write...\n")
			var verifyBuf bytes.Buffer
			readSHA, err := sess.ReadSectors(p.StartSector, p.NumSectors, &verifyBuf, nil)
			if err != nil {
				log.Fatalf("read-back %s: %v", p.Name, err)
			}
			writeHex := hex.EncodeToString(writeSHA)
			readHex := hex.EncodeToString(readSHA)
			if writeHex != readHex {
				log.Fatalf("partition %s: post-write read SHA256 mismatch\n  written:  %s\n  readback: %s",
					p.Name, writeHex, readHex)
			}
			fmt.Printf("  SHA256 OK: %s...\n", readHex[:16])
		} else {
			fmt.Printf("  written (SHA256: %s...)\n", hex.EncodeToString(writeSHA)[:16])
		}
	}

	if *verify {
		fmt.Printf("\nRestore complete: %d partitions written and verified.\n", len(mfst.Partitions))
	} else {
		fmt.Printf("\nRestore complete: %d partitions written.\n", len(mfst.Partitions))
	}
}

// checkLayout compares the manifest partition layout against the current device GPT.
// Returns a list of mismatch descriptions (empty if all matches).
func checkLayout(mfst *manifest.Manifest, current *gpt.Table) []string {
	var mismatches []string

	currentByName := make(map[string]gpt.Partition)
	for _, p := range current.Partitions {
		currentByName[p.Name] = p
	}

	for _, mp := range mfst.Partitions {
		cp, ok := currentByName[mp.Name]
		if !ok {
			mismatches = append(mismatches,
				fmt.Sprintf("%s: not found on device", mp.Name))
			continue
		}
		if cp.StartLBA != mp.StartSector {
			mismatches = append(mismatches,
				fmt.Sprintf("%s: start_sector manifest=%d device=%d", mp.Name, mp.StartSector, cp.StartLBA))
		}
		if cp.NumSectors != mp.NumSectors {
			mismatches = append(mismatches,
				fmt.Sprintf("%s: num_sectors manifest=%d device=%d", mp.Name, mp.NumSectors, cp.NumSectors))
		}
	}
	return mismatches
}

package cmd

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/adriaan/bq268-edl/gpt"
	"github.com/adriaan/bq268-edl/manifest"
)

// Backup reads all partitions + GPT from the device to a directory.
func Backup(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	out := fs.String("out", "./dump", "Output directory")
	fs.Parse(args)

	requireLoader(*loader)

	if err := os.MkdirAll(*out, 0755); err != nil {
		log.Fatalf("create output dir %s: %v", *out, err)
	}

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	// --- Step 1: Read primary GPT ---
	fmt.Println("Reading primary GPT...")
	var primaryBuf bytes.Buffer
	primarySHA, err := sess.ReadSectors(0, 34, &primaryBuf, nil)
	if err != nil {
		log.Fatalf("read primary GPT: %v", err)
	}

	tbl, err := gpt.Parse(primaryBuf.Bytes())
	if err != nil {
		log.Fatalf("parse GPT: %v", err)
	}

	// If first_usable > 34, re-read with the correct size.
	if tbl.FirstUsable > 34 {
		primaryBuf.Reset()
		primarySHA, err = sess.ReadSectors(0, tbl.FirstUsable, &primaryBuf, nil)
		if err != nil {
			log.Fatalf("re-read primary GPT: %v", err)
		}
		tbl, err = gpt.Parse(primaryBuf.Bytes())
		if err != nil {
			log.Fatalf("parse GPT (extended): %v", err)
		}
	}

	// Verify primary GPT SHA256 against device.
	devicePrimarySHA, err := sess.GetSHA256(0, tbl.FirstUsable)
	if err != nil {
		log.Fatalf("getsha256digest primary GPT: %v", err)
	}
	if devicePrimarySHA == "" {
		fmt.Println("  WARNING: device does not support SHA256 verification for primary GPT")
	} else {
		localHex := hex.EncodeToString(primarySHA)
		if localHex != devicePrimarySHA {
			log.Fatalf("PRIMARY GPT SHA256 MISMATCH\n  local:  %s\n  device: %s", localHex, devicePrimarySHA)
		}
		fmt.Printf("  primary GPT: SHA256 OK (%s...)\n", localHex[:16])
	}

	// Save primary GPT.
	gptPrimaryPath := filepath.Join(*out, "gpt_primary.bin")
	if err := os.WriteFile(gptPrimaryPath, primaryBuf.Bytes(), 0644); err != nil {
		log.Fatalf("write primary GPT: %v", err)
	}

	// --- Step 2: Read backup GPT ---
	fmt.Println("Reading backup GPT...")
	backupStart := gpt.BackupGPTStart(tbl.LastUsable)
	backupSectors := gpt.BackupGPTSectors(tbl.LastUsable, tbl.BackupLBA)

	var backupBuf bytes.Buffer
	backupSHA, err := sess.ReadSectors(backupStart, backupSectors, &backupBuf, nil)
	if err != nil {
		log.Fatalf("read backup GPT: %v", err)
	}

	deviceBackupSHA, err := sess.GetSHA256(backupStart, backupSectors)
	if err != nil {
		log.Fatalf("getsha256digest backup GPT: %v", err)
	}
	if deviceBackupSHA == "" {
		fmt.Println("  WARNING: device does not support SHA256 verification for backup GPT")
	} else {
		localHex := hex.EncodeToString(backupSHA)
		if localHex != deviceBackupSHA {
			log.Fatalf("BACKUP GPT SHA256 MISMATCH\n  local:  %s\n  device: %s", localHex, deviceBackupSHA)
		}
		fmt.Printf("  backup GPT: SHA256 OK (%s...)\n", localHex[:16])
	}

	gptBackupPath := filepath.Join(*out, "gpt_backup.bin")
	if err := os.WriteFile(gptBackupPath, backupBuf.Bytes(), 0644); err != nil {
		log.Fatalf("write backup GPT: %v", err)
	}

	printTable(tbl)
	fmt.Println()

	// --- Step 3: Back up each partition ---
	mfst := manifest.New(tbl.TotalSectors, tbl.BackupLBA)
	mfst.GPTPrimarySHA256 = hex.EncodeToString(primarySHA)
	mfst.GPTBackupSHA256 = hex.EncodeToString(backupSHA)

	for i, p := range tbl.Partitions {
		filename := p.Name + ".bin"
		outPath := filepath.Join(*out, filename)

		fmt.Printf("[%d/%d] %-20s %10d sectors (%s) → %s\n",
			i+1, len(tbl.Partitions), p.Name, p.NumSectors, humanSize(p.SizeBytes), filename)

		f, err := os.Create(outPath)
		if err != nil {
			log.Fatalf("create %s: %v", outPath, err)
		}

		progress := makeProgress(p.SizeBytes)
		localSHA, err := sess.ReadSectors(p.StartLBA, p.NumSectors, f, progress)
		f.Close()
		if err != nil {
			log.Fatalf("read partition %s: %v", p.Name, err)
		}

		// Verify file size.
		fi, err := os.Stat(outPath)
		if err != nil {
			log.Fatalf("stat %s: %v", outPath, err)
		}
		if uint64(fi.Size()) != p.SizeBytes {
			log.Fatalf("partition %s: file size %d != expected %d", p.Name, fi.Size(), p.SizeBytes)
		}

		// SHA256 cross-check with device.
		localHex := hex.EncodeToString(localSHA)
		deviceHex, err := sess.GetSHA256(p.StartLBA, p.NumSectors)
		if err != nil {
			log.Fatalf("getsha256digest %s: %v", p.Name, err)
		}
		if deviceHex == "" {
			fmt.Printf("  WARNING: no device SHA256 for %s (using local: %s...)\n", p.Name, localHex[:16])
		} else if localHex != deviceHex {
			log.Fatalf("PARTITION %s SHA256 MISMATCH\n  local:  %s\n  device: %s", p.Name, localHex, deviceHex)
		} else {
			fmt.Printf("  SHA256 OK: %s...\n", localHex[:16])
		}

		mfst.Partitions = append(mfst.Partitions, manifest.Partition{
			Name:        p.Name,
			StartSector: p.StartLBA,
			NumSectors:  p.NumSectors,
			SizeBytes:   p.SizeBytes,
			SHA256:      localHex,
			File:        filename,
			TypeGUID:    p.TypeGUID,
			UniqueGUID:  p.UniqueGUID,
			Flags:       fmt.Sprintf("0x%016X", p.Attributes),
		})
	}

	// --- Step 4: Save manifest ---
	if err := manifest.Save(*out, mfst); err != nil {
		log.Fatalf("save manifest: %v", err)
	}

	fmt.Printf("\nBackup complete: %s\n", *out)
	fmt.Printf("  %d partitions, manifest.json written\n", len(tbl.Partitions))
}

// makeProgress returns a progress callback that prints a simple percentage.
func makeProgress(total uint64) func(done, tot uint64) {
	var lastPct int
	start := time.Now()
	return func(done, tot uint64) {
		if tot == 0 {
			return
		}
		pct := int(done * 100 / tot)
		if pct != lastPct && pct%10 == 0 {
			elapsed := time.Since(start).Seconds()
			rate := float64(done) / elapsed / (1024 * 1024)
			fmt.Printf("  %3d%%  %.1f MiB/s\r", pct, rate)
			lastPct = pct
		}
		if done == tot {
			fmt.Printf("  100%%\n")
		}
	}
}

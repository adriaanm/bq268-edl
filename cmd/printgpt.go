package cmd

import (
	"bytes"
	"flag"
	"fmt"
	"log"

	"github.com/adriaan/bq268-edl/gpt"
)

// PrintGPT prints the partition table from the device.
func PrintGPT(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("printgpt", flag.ExitOnError)
	fs.Parse(args)

	requireLoader(*loader)

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	// Read primary GPT: sectors 0 through 33 (34 sectors).
	// We need at least 34 sectors to parse header + entry table.
	// Use 34 sectors = first_usable_lba value for a standard GPT.
	// We read 34 sectors conservatively; if first_usable differs we'll adjust after.
	const readSectors = 34

	var buf bytes.Buffer
	sha, err := sess.ReadSectors(0, readSectors, &buf, nil)
	if err != nil {
		log.Fatalf("read GPT sectors: %v", err)
	}

	tbl, err := gpt.Parse(buf.Bytes())
	if err != nil {
		log.Fatalf("parse GPT: %v", err)
	}

	// If first_usable > readSectors, we need more data — re-read.
	if tbl.FirstUsable > readSectors {
		buf.Reset()
		sha, err = sess.ReadSectors(0, tbl.FirstUsable, &buf, nil)
		if err != nil {
			log.Fatalf("re-read GPT sectors: %v", err)
		}
		tbl, err = gpt.Parse(buf.Bytes())
		if err != nil {
			log.Fatalf("parse GPT (extended): %v", err)
		}
	}

	_ = sha // SHA recorded for future use

	printTable(tbl)
}

func printTable(tbl *gpt.Table) {
	fmt.Printf("Disk: %d sectors × 512 = %.1f GiB\n",
		tbl.TotalSectors,
		float64(tbl.TotalSectors)*512/1073741824)
	fmt.Printf("Backup GPT: LBA %d\n", tbl.BackupLBA)
	fmt.Printf("Usable: LBA %d – %d\n\n", tbl.FirstUsable, tbl.LastUsable)

	fmt.Printf("%-20s %10s %10s %10s  %s\n",
		"Name", "Start", "Sectors", "Size", "Type GUID")
	fmt.Printf("%-20s %10s %10s %10s  %s\n",
		"----", "-----", "-------", "----", "---------")

	for _, p := range tbl.Partitions {
		size := humanSize(p.SizeBytes)
		fmt.Printf("%-20s %10d %10d %10s  %s\n",
			p.Name, p.StartLBA, p.NumSectors, size, p.TypeGUID)
	}
}

func humanSize(b uint64) string {
	const (
		KiB = 1024
		MiB = 1024 * KiB
		GiB = 1024 * MiB
	)
	switch {
	case b >= GiB:
		return fmt.Sprintf("%.1fG", float64(b)/GiB)
	case b >= MiB:
		return fmt.Sprintf("%.1fM", float64(b)/MiB)
	case b >= KiB:
		return fmt.Sprintf("%.1fK", float64(b)/KiB)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

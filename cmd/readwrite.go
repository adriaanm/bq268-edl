package cmd

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/adriaan/bq268-edl/firehose"
	"github.com/adriaan/bq268-edl/gpt"
)

// Read reads a single partition to a file.
func Read(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("read", flag.ExitOnError)
	partition := fs.String("p", "", "Partition name")
	out := fs.String("o", "", "Output file")
	fs.Parse(args)

	requireLoader(*loader)
	if *partition == "" {
		fmt.Fprintln(os.Stderr, "error: -p (partition name) is required")
		os.Exit(1)
	}
	if *out == "" {
		fmt.Fprintln(os.Stderr, "error: -o (output file) is required")
		os.Exit(1)
	}

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	p, err := findPartition(sess, *partition)
	if err != nil {
		log.Fatalf("%v", err)
	}

	fmt.Printf("Reading %s: %d sectors (%s) → %s\n",
		p.Name, p.NumSectors, humanSize(p.SizeBytes), *out)

	f, err := os.Create(*out)
	if err != nil {
		log.Fatalf("create %s: %v", *out, err)
	}

	sha, err := sess.ReadSectors(p.StartLBA, p.NumSectors, f, makeProgress(p.SizeBytes))
	f.Close()
	if err != nil {
		log.Fatalf("read %s: %v", p.Name, err)
	}

	// Verify file size.
	fi, err := os.Stat(*out)
	if err != nil || uint64(fi.Size()) != p.SizeBytes {
		log.Fatalf("output file size mismatch: got %d, want %d", fi.Size(), p.SizeBytes)
	}

	// SHA256 cross-check.
	localHex := hex.EncodeToString(sha)
	deviceHex, err := sess.GetSHA256(p.StartLBA, p.NumSectors)
	if err != nil {
		log.Fatalf("getsha256digest: %v", err)
	}
	if deviceHex != "" && localHex != deviceHex {
		log.Fatalf("SHA256 MISMATCH\n  local:  %s\n  device: %s", localHex, deviceHex)
	}
	fmt.Printf("SHA256: %s\n", localHex)
}

// Write writes a file to a single partition.
func Write(args []string, loader *string, verbose *bool, showLogs *bool) {
	fs := flag.NewFlagSet("write", flag.ExitOnError)
	partition := fs.String("p", "", "Partition name")
	in := fs.String("i", "", "Input file")
	verify := fs.Bool("verify", false, "Read back after writing to verify")
	noPad := fs.Bool("no-pad", false, "Write only as many sectors as needed for the image (default pads remainder to erase the partition)")
	fs.Parse(args)

	requireLoader(*loader)
	if *partition == "" {
		fmt.Fprintln(os.Stderr, "error: -p (partition name) is required")
		os.Exit(1)
	}
	if *in == "" {
		fmt.Fprintln(os.Stderr, "error: -i (input file) is required")
		os.Exit(1)
	}

	dev, sess := mustConnect(*loader, *verbose, *showLogs)
	defer dev.Close()

	p, err := findPartition(sess, *partition)
	if err != nil {
		log.Fatalf("%v", err)
	}

	fi, err := os.Stat(*in)
	if err != nil {
		log.Fatalf("stat %s: %v", *in, err)
	}
	if fi.Size() > int64(p.SizeBytes) {
		log.Fatalf("input file (%d B) is larger than partition %s (%d B)", fi.Size(), p.Name, p.SizeBytes)
	}

	// Determine how many sectors to write.
	// Default: full partition (zero-erases the remainder).
	// --no-pad: only the sectors needed to hold the image.
	writeNumSectors := p.NumSectors
	writeBytes := p.SizeBytes
	pad := true
	if *noPad {
		writeNumSectors = (uint64(fi.Size()) + 511) / 512
		writeBytes = writeNumSectors * 512
	}

	if uint64(fi.Size()) < writeBytes {
		fmt.Printf("  padding %d zero bytes\n", writeBytes-uint64(fi.Size()))
	}

	fmt.Printf("Writing %s: %d sectors (%s) from %s\n",
		p.Name, writeNumSectors, humanSize(writeBytes), *in)

	f, err := os.Open(*in)
	if err != nil {
		log.Fatalf("open %s: %v", *in, err)
	}

	writeSHA, err := sess.WriteSectors(p.StartLBA, writeNumSectors, f, makeProgress(writeBytes), pad)
	f.Close()
	if err != nil {
		log.Fatalf("write %s: %v", p.Name, err)
	}

	if *verify {
		fmt.Println("Verifying write...")
		var verifyBuf bytes.Buffer
		readSHA, err := sess.ReadSectors(p.StartLBA, writeNumSectors, &verifyBuf, nil)
		if err != nil {
			log.Fatalf("read-back %s: %v", p.Name, err)
		}
		if hex.EncodeToString(writeSHA) != hex.EncodeToString(readSHA) {
			log.Fatalf("POST-WRITE MISMATCH for %s\n  written:  %s\n  readback: %s",
				p.Name,
				hex.EncodeToString(writeSHA),
				hex.EncodeToString(readSHA))
		}
		fmt.Printf("SHA256: %s\n", hex.EncodeToString(readSHA))
	} else {
		fmt.Printf("SHA256: %s\n", hex.EncodeToString(writeSHA))
	}
}

// findPartition reads the GPT and finds the named partition.
func findPartition(sess *firehose.Session, name string) (*gpt.Partition, error) {
	var buf bytes.Buffer
	if _, err := sess.ReadSectors(0, 34, &buf, nil); err != nil {
		return nil, fmt.Errorf("read GPT: %w", err)
	}
	tbl, err := gpt.Parse(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("parse GPT: %w", err)
	}
	// Re-read if the partition entry array extends beyond the initial 34 sectors.
	if tbl.FirstUsable > 34 {
		buf.Reset()
		if _, err := sess.ReadSectors(0, tbl.FirstUsable, &buf, nil); err != nil {
			return nil, fmt.Errorf("re-read GPT: %w", err)
		}
		tbl, err = gpt.Parse(buf.Bytes())
		if err != nil {
			return nil, fmt.Errorf("parse GPT (extended): %w", err)
		}
	}
	for i := range tbl.Partitions {
		if tbl.Partitions[i].Name == name {
			return &tbl.Partitions[i], nil
		}
	}
	return nil, fmt.Errorf("partition %q not found in GPT", name)
}


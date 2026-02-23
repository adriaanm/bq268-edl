package gpt

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// buildTestGPT creates a minimal synthetic GPT blob (2049 sectors = 1049088 bytes)
// with one partition entry. Uses first_usable=2048 (sector-aligned) so the Python
// totalsectors bug (first_usable + last_usable) produces a wrong value.
//
// Layout: total=7634944, backup_lba=7634943, first_usable=2048, last_usable=7632895
//   correct:  backup_lba + 1          = 7634944
//   buggy:    first_usable + last_usable = 7634943  (off by 1)
func buildTestGPT(t *testing.T) []byte {
	t.Helper()
	data := make([]byte, 2049*SectorSize)

	// Build header at sector 1.
	hdr := Header{
		Revision:                 0x00010000,
		HeaderSize:               HeaderSize,
		MyLBA:                    1,
		AlternateLBA:             7634943, // backup_lba = total_sectors - 1
		FirstUsableLBA:           2048,    // sector-aligned (not 34)
		LastUsableLBA:            7632895, // total - backup_area - first_usable = 7634944-2049
		PartitionEntryLBA:        2,
		NumPartitionEntries:      128,
		SizeOfPartitionEntry:     EntrySize,
	}
	copy(hdr.Signature[:], Signature)
	// Encode GUID as zeroes (OK for tests).

	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, &hdr); err != nil {
		t.Fatal(err)
	}
	hdrBytes := buf.Bytes()
	copy(data[SectorSize:SectorSize+len(hdrBytes)], hdrBytes)

	// Build one partition entry at sector 2.
	entry := Entry{
		StartLBA:   131072,
		EndLBA:     196607, // 65536 sectors
		Attributes: 0,
	}
	// Set non-zero TypeGUID so it's not skipped.
	entry.TypeGUID[0] = 0xDE
	entry.TypeGUID[1] = 0xAD
	// Encode name "boot" as UTF-16LE.
	name := "boot"
	for i, c := range name {
		entry.Name[i*2] = byte(c)
		entry.Name[i*2+1] = 0
	}

	var entBuf bytes.Buffer
	if err := binary.Write(&entBuf, binary.LittleEndian, &entry); err != nil {
		t.Fatal(err)
	}
	entOffset := 2 * SectorSize
	copy(data[entOffset:entOffset+EntrySize], entBuf.Bytes())

	return data
}

func TestParse(t *testing.T) {
	data := buildTestGPT(t)
	tbl, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Correct total sectors = AlternateLBA + 1.
	want := uint64(7634944)
	if tbl.TotalSectors != want {
		t.Errorf("TotalSectors: got %d, want %d", tbl.TotalSectors, want)
	}

	// Verify the Python bug would give a DIFFERENT (wrong) value.
	// With first_usable=2048, last_usable=7632895:
	//   buggy = 2048 + 7632895 = 7634943 (off by 1)
	//   correct = 7634943 + 1 = 7634944
	buggy := tbl.Header.FirstUsableLBA + tbl.Header.LastUsableLBA
	if tbl.TotalSectors == buggy {
		t.Errorf("TotalSectors (%d) matches Python bug value — test values need updating", buggy)
	}
	if buggy != want-1 {
		t.Errorf("expected buggy formula to be off by 1: got %d, want %d", buggy, want-1)
	}

	if len(tbl.Partitions) != 1 {
		t.Fatalf("partitions: got %d, want 1", len(tbl.Partitions))
	}
	p := tbl.Partitions[0]
	if p.Name != "boot" {
		t.Errorf("Name: got %q, want %q", p.Name, "boot")
	}
	if p.StartLBA != 131072 {
		t.Errorf("StartLBA: got %d, want 131072", p.StartLBA)
	}
	if p.NumSectors != 65536 {
		t.Errorf("NumSectors: got %d, want 65536", p.NumSectors)
	}
	if p.SizeBytes != 65536*512 {
		t.Errorf("SizeBytes: got %d, want %d", p.SizeBytes, 65536*512)
	}
}

func TestParseInvalidSignature(t *testing.T) {
	data := buildTestGPT(t)
	// Corrupt the signature.
	copy(data[SectorSize:], "BADBADBAD")
	_, err := Parse(data)
	if err == nil {
		t.Fatal("expected error for invalid signature")
	}
}

func TestParseTooShort(t *testing.T) {
	_, err := Parse([]byte{0x00})
	if err == nil {
		t.Fatal("expected error for short data")
	}
}

func TestTotalSectorsFormula(t *testing.T) {
	// With sector-aligned first_usable=2048 (not 34), the Python bug manifests.
	// Total = 7634944, backup_lba = 7634943, first_usable = 2048, last_usable = 7632895.
	backupLBA := uint64(7634943)
	firstUsable := uint64(2048)
	lastUsable := uint64(7632895)

	correct := backupLBA + 1   // 7634944
	buggy := firstUsable + lastUsable // 7634943 (off by 1!)

	if correct == buggy {
		t.Fatal("test values are coincidentally equal — this test needs different values")
	}
	if correct != 7634944 {
		t.Errorf("correct formula: got %d, want 7634944", correct)
	}
	if buggy != 7634943 {
		t.Errorf("buggy formula: got %d, want 7634943", buggy)
	}
}

func TestGPTSectorHelpers(t *testing.T) {
	// Standard 34-sector primary GPT.
	firstUsable := uint64(34)
	if got := PrimaryGPTSectors(firstUsable); got != 34 {
		t.Errorf("PrimaryGPTSectors: got %d, want 34", got)
	}

	// Sector-aligned layout: first_usable=2048, last_usable=7632895, backup_lba=7634943.
	lastUsable := uint64(7632895)
	backupLBA := uint64(7634943)

	if got := BackupGPTStart(lastUsable); got != 7632896 {
		t.Errorf("BackupGPTStart: got %d, want 7632896", got)
	}
	wantBackupSectors := backupLBA - lastUsable // = 2048 sectors
	if got := BackupGPTSectors(lastUsable, backupLBA); got != wantBackupSectors {
		t.Errorf("BackupGPTSectors: got %d, want %d", got, wantBackupSectors)
	}
}

func TestDecodeUTF16LE(t *testing.T) {
	// "boot" in UTF-16LE
	b := []byte{'b', 0, 'o', 0, 'o', 0, 't', 0, 0, 0}
	got := decodeUTF16LE(b)
	if got != "boot" {
		t.Errorf("decodeUTF16LE: got %q, want %q", got, "boot")
	}
}

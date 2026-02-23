package gpt

import (
	"os"
	"testing"
)

// TestParseRealDeviceDump tests Parse against a real GPT dump from the BQ268 device.
// The dump is 11 sectors (5632 bytes) — sectors 0..10 — containing the MBR,
// GPT header (sector 1), and the 9-sector partition entry array (sectors 2..10).
// There are 36 partition entries; all 36 fit within the 9 sectors.
//
// Known layout from device:
//
//	total_sectors = 7634944 (backup_lba=7634943, correct formula)
//	first_usable  = 34
//	last_usable   = 7634910
//	36 partitions
func TestParseRealDeviceDump(t *testing.T) {
	data, err := os.ReadFile("../testdata/gpt_main0.bin")
	if err != nil {
		t.Skipf("real device dump not available: %v", err)
	}

	tbl, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Verify total sectors computed correctly.
	if tbl.TotalSectors != 7634944 {
		t.Errorf("TotalSectors: got %d, want 7634944", tbl.TotalSectors)
	}
	if tbl.BackupLBA != 7634943 {
		t.Errorf("BackupLBA: got %d, want 7634943", tbl.BackupLBA)
	}
	if tbl.FirstUsable != 34 {
		t.Errorf("FirstUsable: got %d, want 34", tbl.FirstUsable)
	}
	if tbl.LastUsable != 7634910 {
		t.Errorf("LastUsable: got %d, want 7634910", tbl.LastUsable)
	}

	// 36 non-empty partitions.
	if len(tbl.Partitions) != 36 {
		t.Errorf("Partitions: got %d, want 36", len(tbl.Partitions))
	}

	// Spot-check known partitions.
	checks := []struct {
		name        string
		startSector uint64
		numSectors  uint64
	}{
		{"modem", 131072, 135168},
		{"boot", 269408, 65536},
		{"system", 334944, 1843200},
		{"recovery", 2468960, 65536},
		{"userdata", 3214354, 4420557},
	}

	byName := make(map[string]Partition)
	for _, p := range tbl.Partitions {
		byName[p.Name] = p
	}

	for _, c := range checks {
		p, ok := byName[c.name]
		if !ok {
			t.Errorf("partition %q not found", c.name)
			continue
		}
		if p.StartLBA != c.startSector {
			t.Errorf("%s: StartLBA got %d, want %d", c.name, p.StartLBA, c.startSector)
		}
		if p.NumSectors != c.numSectors {
			t.Errorf("%s: NumSectors got %d, want %d", c.name, p.NumSectors, c.numSectors)
		}
	}
}

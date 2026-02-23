package manifest

import (
	"os"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()

	m := New(7634944, 7634943)
	m.Timestamp = time.Date(2026, 2, 23, 14, 30, 0, 0, time.UTC)
	m.Partitions = []Partition{
		{
			Name:        "boot",
			StartSector: 131072,
			NumSectors:  65536,
			SizeBytes:   33554432,
			SHA256:      "abcdef01",
			File:        "boot.bin",
			TypeGUID:    "20117F86-E985-4357-B9EE-374BC1D8487D",
			UniqueGUID:  "DEADBEEF-0000-0000-0000-000000000001",
			Flags:       "0x0000000000000000",
		},
	}
	m.GPTPrimarySHA256 = "aabbcc"
	m.GPTBackupSHA256 = "ddeeff"

	if err := Save(dir, m); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Verify file exists.
	if _, err := os.Stat(dir + "/manifest.json"); err != nil {
		t.Fatalf("manifest.json not found: %v", err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got.TotalSectors != 7634944 {
		t.Errorf("TotalSectors: got %d, want 7634944", got.TotalSectors)
	}
	if got.BackupLBA != 7634943 {
		t.Errorf("BackupLBA: got %d, want 7634943", got.BackupLBA)
	}
	if got.ToolVersion != currentVersion {
		t.Errorf("ToolVersion: got %q, want %q", got.ToolVersion, currentVersion)
	}
	if len(got.Partitions) != 1 {
		t.Fatalf("Partitions: got %d, want 1", len(got.Partitions))
	}
	if got.Partitions[0].Name != "boot" {
		t.Errorf("partition Name: got %q, want %q", got.Partitions[0].Name, "boot")
	}
	if got.Partitions[0].SHA256 != "abcdef01" {
		t.Errorf("partition SHA256: got %q, want %q", got.Partitions[0].SHA256, "abcdef01")
	}
	if got.GPTPrimarySHA256 != "aabbcc" {
		t.Errorf("GPTPrimarySHA256: got %q, want %q", got.GPTPrimarySHA256, "aabbcc")
	}
}

func TestPartitionByName(t *testing.T) {
	m := New(100, 99)
	m.Partitions = []Partition{{Name: "boot"}, {Name: "recovery"}}

	p, ok := m.PartitionByName("recovery")
	if !ok {
		t.Fatal("expected recovery found")
	}
	if p.Name != "recovery" {
		t.Errorf("Name: got %q", p.Name)
	}

	_, ok = m.PartitionByName("userdata")
	if ok {
		t.Error("expected userdata not found")
	}
}

func TestLoadNotFound(t *testing.T) {
	_, err := Load("/tmp/nonexistent-bq268-test-dir-xyz")
	if err == nil {
		t.Fatal("expected error for missing dir")
	}
}

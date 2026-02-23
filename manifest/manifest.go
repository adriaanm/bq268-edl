// Package manifest handles serialization of the backup manifest.json.
package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const currentVersion = "0.1.0"

// Partition describes a single backed-up partition.
type Partition struct {
	Name       string `json:"name"`
	StartSector uint64 `json:"start_sector"`
	NumSectors  uint64 `json:"num_sectors"`
	SizeBytes   uint64 `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	File        string `json:"file"`
	TypeGUID    string `json:"type_guid"`
	UniqueGUID  string `json:"unique_guid"`
	Flags       string `json:"flags"`
}

// Manifest is the top-level manifest.json structure.
type Manifest struct {
	ToolVersion      string      `json:"tool_version"`
	Device           string      `json:"device"`
	SectorSize       int         `json:"sector_size"`
	TotalSectors     uint64      `json:"total_sectors"`
	BackupLBA        uint64      `json:"backup_lba"`
	Timestamp        time.Time   `json:"timestamp"`
	Partitions       []Partition `json:"partitions"`
	GPTPrimarySHA256 string      `json:"gpt_primary_sha256"`
	GPTBackupSHA256  string      `json:"gpt_backup_sha256"`
}

// New creates a new Manifest with default values.
func New(totalSectors, backupLBA uint64) *Manifest {
	return &Manifest{
		ToolVersion:  currentVersion,
		Device:       "msm8909",
		SectorSize:   512,
		TotalSectors: totalSectors,
		BackupLBA:    backupLBA,
		Timestamp:    time.Now().UTC(),
	}
}

// Save writes the manifest to manifest.json in dir.
func Save(dir string, m *Manifest) error {
	path := filepath.Join(dir, "manifest.json")
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	if err := os.WriteFile(path, b, 0644); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	return nil
}

// Load reads and parses manifest.json from dir.
func Load(dir string) (*Manifest, error) {
	path := filepath.Join(dir, "manifest.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	return &m, nil
}

// PartitionByName looks up a partition by name.
func (m *Manifest) PartitionByName(name string) (*Partition, bool) {
	for i := range m.Partitions {
		if m.Partitions[i].Name == name {
			return &m.Partitions[i], true
		}
	}
	return nil, false
}

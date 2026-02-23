// Package gpt parses GUID Partition Tables.
//
// Correctness note: total disk sectors = BackupLBA + 1.
// The Python EDL tool bug (bkerler/edl gpt.py:406) computes
// totalsectors = first_usable_lba + last_usable_lba, which is wrong.
package gpt

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf16"
)

const (
	SectorSize   = 512
	HeaderSize   = 92 // GPT header on-disk size
	EntrySize    = 128 // GPT partition entry size
	Signature    = "EFI PART"
	HeaderLBA    = 1 // LBA of primary GPT header
	MaxEntries   = 128
)

// Header represents a GPT header (LBA 1 for primary, backup_lba for secondary).
type Header struct {
	Signature        [8]byte
	Revision         uint32
	HeaderSize       uint32
	HeaderCRC32      uint32
	Reserved         uint32
	MyLBA            uint64
	AlternateLBA     uint64
	FirstUsableLBA   uint64
	LastUsableLBA    uint64
	DiskGUID         [16]byte
	PartitionEntryLBA uint64
	NumPartitionEntries uint32
	SizeOfPartitionEntry uint32
	PartitionEntryArrayCRC32 uint32
}

// Entry represents a GPT partition entry (128 bytes).
type Entry struct {
	TypeGUID   [16]byte
	UniqueGUID [16]byte
	StartLBA   uint64
	EndLBA     uint64
	Attributes uint64
	Name       [72]byte // UTF-16LE, up to 36 chars
}

// Partition is the parsed, human-readable form of a GPT entry.
type Partition struct {
	Name       string
	TypeGUID   string
	UniqueGUID string
	StartLBA   uint64
	EndLBA     uint64
	NumSectors uint64
	SizeBytes  uint64
	Attributes uint64
}

// Table is a fully parsed GPT: header + all non-empty partitions.
type Table struct {
	Header       *Header
	Partitions   []Partition
	TotalSectors uint64 // = Header.AlternateLBA + 1 (the correct computation)
	FirstUsable  uint64
	LastUsable   uint64
	BackupLBA    uint64
}

// Parse parses a GPT from raw sector data.
// data must start at the protective MBR (sector 0), so:
//   - Header is at offset 512 (sector 1)
//   - Partition entries start at offset 512*PartitionEntryLBA
//
// For a 34-sector primary GPT dump, data must be at least 34*512 = 17408 bytes.
func Parse(data []byte) (*Table, error) {
	if len(data) < 2*SectorSize {
		return nil, fmt.Errorf("data too short: %d bytes (need at least %d)", len(data), 2*SectorSize)
	}

	// Parse header from sector 1.
	hdr, err := parseHeader(data[SectorSize : SectorSize+HeaderSize])
	if err != nil {
		return nil, err
	}

	// Partition entries.
	entryStart := int(hdr.PartitionEntryLBA) * SectorSize
	if entryStart+int(hdr.NumPartitionEntries)*EntrySize > len(data) {
		return nil, fmt.Errorf("data too short for %d partition entries at LBA %d",
			hdr.NumPartitionEntries, hdr.PartitionEntryLBA)
	}

	var partitions []Partition
	for i := uint32(0); i < hdr.NumPartitionEntries; i++ {
		offset := entryStart + int(i)*EntrySize
		entry, err := parseEntry(data[offset : offset+EntrySize])
		if err != nil {
			return nil, fmt.Errorf("partition entry %d: %w", i, err)
		}
		// Skip empty entries (TypeGUID all zeros).
		if isZeroGUID(entry.TypeGUID) {
			continue
		}
		partitions = append(partitions, entryToPartition(entry))
	}

	return &Table{
		Header:       hdr,
		Partitions:   partitions,
		TotalSectors: hdr.AlternateLBA + 1, // CORRECT: not first_usable + last_usable
		FirstUsable:  hdr.FirstUsableLBA,
		LastUsable:   hdr.LastUsableLBA,
		BackupLBA:    hdr.AlternateLBA,
	}, nil
}

// ParseBackup parses a backup GPT. data should start at the backup partition
// entry array (typically last_usable_lba+1), not at the backup header.
// For simplicity, we accept the same 34-sector chunk format: entries first,
// then header in the last sector.
func ParseBackup(data []byte, numSectors int) (*Table, error) {
	// Backup GPT layout (reading from last_usable_lba+1 to backup_lba):
	// [entry array sectors][backup header sector]
	// The backup header is in the LAST sector of data.
	if len(data) < SectorSize {
		return nil, fmt.Errorf("backup GPT data too short")
	}

	// Header is in the last sector.
	hdrOffset := len(data) - SectorSize
	hdr, err := parseHeader(data[hdrOffset : hdrOffset+HeaderSize])
	if err != nil {
		return nil, fmt.Errorf("backup GPT header: %w", err)
	}

	// Entry array is at the beginning of data.
	var partitions []Partition
	for i := uint32(0); i < hdr.NumPartitionEntries; i++ {
		offset := int(i) * EntrySize
		if offset+EntrySize > hdrOffset {
			break
		}
		entry, err := parseEntry(data[offset : offset+EntrySize])
		if err != nil {
			return nil, fmt.Errorf("backup partition entry %d: %w", i, err)
		}
		if isZeroGUID(entry.TypeGUID) {
			continue
		}
		partitions = append(partitions, entryToPartition(entry))
	}

	return &Table{
		Header:       hdr,
		Partitions:   partitions,
		TotalSectors: hdr.MyLBA + 1,
		FirstUsable:  hdr.FirstUsableLBA,
		LastUsable:   hdr.LastUsableLBA,
		BackupLBA:    hdr.MyLBA,
	}, nil
}

func parseHeader(b []byte) (*Header, error) {
	if len(b) < HeaderSize {
		return nil, fmt.Errorf("GPT header too short: %d bytes", len(b))
	}
	var h Header
	if err := binary.Read(bytes.NewReader(b), binary.LittleEndian, &h); err != nil {
		return nil, fmt.Errorf("parse GPT header: %w", err)
	}
	sig := string(h.Signature[:])
	if sig != Signature {
		return nil, fmt.Errorf("invalid GPT signature: %q (want %q)", sig, Signature)
	}
	return &h, nil
}

func parseEntry(b []byte) (*Entry, error) {
	var e Entry
	if err := binary.Read(bytes.NewReader(b), binary.LittleEndian, &e); err != nil {
		return nil, fmt.Errorf("parse GPT entry: %w", err)
	}
	return &e, nil
}

func isZeroGUID(g [16]byte) bool {
	for _, b := range g {
		if b != 0 {
			return false
		}
	}
	return true
}

func entryToPartition(e *Entry) Partition {
	numSectors := e.EndLBA - e.StartLBA + 1
	return Partition{
		Name:       decodeUTF16LE(e.Name[:]),
		TypeGUID:   formatGUID(e.TypeGUID),
		UniqueGUID: formatGUID(e.UniqueGUID),
		StartLBA:   e.StartLBA,
		EndLBA:     e.EndLBA,
		NumSectors: numSectors,
		SizeBytes:  numSectors * SectorSize,
		Attributes: e.Attributes,
	}
}

// decodeUTF16LE decodes a null-terminated UTF-16LE partition name.
func decodeUTF16LE(b []byte) string {
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	// Trim at null terminator.
	for i, c := range u16 {
		if c == 0 {
			u16 = u16[:i]
			break
		}
	}
	runes := utf16.Decode(u16)
	return string(runes)
}

// formatGUID formats a 16-byte GUID in Microsoft mixed-endian format:
// {AABBCCDD-EEFF-GGHH-IIJJ-KKLLMMNNOOPP}
// where the first 3 groups are little-endian and the last 2 are big-endian.
func formatGUID(b [16]byte) string {
	// Groups: uint32-LE, uint16-LE, uint16-LE, [2]byte, [6]byte
	p1 := binary.LittleEndian.Uint32(b[0:4])
	p2 := binary.LittleEndian.Uint16(b[4:6])
	p3 := binary.LittleEndian.Uint16(b[6:8])
	p4 := hex.EncodeToString(b[8:10])
	p5 := hex.EncodeToString(b[10:16])
	return strings.ToUpper(fmt.Sprintf("%08X-%04X-%04X-%s-%s", p1, p2, p3, p4, p5))
}

// PrimaryGPTSectors returns the number of sectors to read for the primary GPT
// (sector 0 through first_usable_lba - 1, typically 34 sectors = 0..33).
func PrimaryGPTSectors(firstUsableLBA uint64) uint64 {
	return firstUsableLBA
}

// BackupGPTStart returns the start sector of the backup GPT array.
func BackupGPTStart(lastUsableLBA uint64) uint64 {
	return lastUsableLBA + 1
}

// BackupGPTSectors returns the number of sectors from last_usable_lba+1 to backup_lba inclusive.
func BackupGPTSectors(lastUsableLBA, backupLBA uint64) uint64 {
	return backupLBA - lastUsableLBA
}

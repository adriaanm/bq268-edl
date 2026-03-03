# bq268-edl

A Go tool for EDL (Emergency Download) backup and restore of BQ268 (msm8909/Snapdragon 210) devices with correctness as the top priority. I'm using this tool to experiment with my personal Abbree GP-268/BQ-268 device. It probably also works with other EDL devices. No firehose loaders are provided in this repo. You can find the one for the BQ-268 [here](https://github.com/bkerler/Loaders/blob/main/qualcomm/model_generic/msm8909/009600e100000000_cc3153a80293939b_fhprg_peek.bin)

## Origin & License

This tool is derived using AI assistance from [bkerler/EDL](https://github.com/bkerler/EDL), a GPL-3.0 licensed Python implementation. As a "morally derived" work based on studying and understanding that codebase, this project is also licensed under **GPL-3.0**.

## Why This Exists

The Python EDL tool has several correctness bugs that matter for reliable device backup and restore:

- **`totalsectors` bug** — Adds `first_usable_lba + last_usable_lba` instead of computing actual disk size (`backup_lba + 1`), causing incomplete flash reads
- **No data verification** — Read path has zero checksumming; no SHA256 comparison after reads
- **Silent error swallowing** — Bare `except: pass` throughout; partial reads accepted without warning
- **Backup GPT never read** — `get_backup_gpt()` exists but is dead code
- **Infinite loops on USB stall** — Zero-byte reads don't increment any timeout counter

This Go implementation addresses all of these issues with explicit correctness measures.

## Features

- **SHA256 verification** on every read (local hash vs device `getsha256digest`)
- **Correct GPT parsing** — TotalSectors = BackupLBA + 1
- **Full GPT backup** — Both primary and backup GPT are read and stored
- **Timeouts on every USB operation** — No infinite loops
- **No silent errors** — Every error is propagated explicitly
- **Pre-restore safety checks** — GPT layout comparison before writing
- **Post-write verification** — Read back and verify after every write

## Target Device

| Property | Value |
|----------|-------|
| Model | BQ268 |
| SoC | Qualcomm Snapdragon 210/212 (msm8909) |
| Storage | eMMC (512-byte sectors) |
| USB VID:PID | 0x05C6:0x9008 (EDL mode) |

## Installation

### Prerequisites

- Go 1.21+
- libusb-1.0 (`brew install libusb` on macOS)

### Build

```bash
go build -o bq268-edl .
```

## Usage

```
bq268-edl [global flags] <command> [command flags]

Commands:
  backup    --out ./dump          Read all partitions + GPT to directory
  restore   --in  ./dump          Write partitions back from directory
  verify    --in  ./dump          SHA256 verify dump against device
  printgpt                        Print partition table
  storageinfo                     Print eMMC storage information
  read      -p boot -o boot.img   Read single partition
  write     -p boot -i boot.img   Write single partition
  reset                           Reboot device
  version                         Print tool version

Global flags:
  --loader PATH    Path to Firehose programmer binary (.mbn)  [default: loader/fhprg_peek.bin]
  --verbose        Enable protocol-level debug logging
  --show-logs      Print firehose <log> messages from device responses
```

### Examples

```bash
# Print partition table
./bq268-edl printgpt

# Full backup to directory
./bq268-edl backup --out ./dump

# Verify backup against device
./bq268-edl verify --in ./dump

# Restore from backup (with confirmation)
./bq268-edl restore --in ./dump

# Read single partition
./bq268-edl read -p boot -o boot.img

# Write single partition
./bq268-edl write -p boot -i boot.img

# Write with read-back verification
./bq268-edl write -p boot -i boot.img --verify

# Query eMMC storage info
./bq268-edl storageinfo

# Show device log messages during operations
./bq268-edl --show-logs read -p boot -o boot.img
```

## Backup Format

```
dump/
├── manifest.json          # Partition table + SHA256 hashes + metadata
├── gpt_primary.bin        # Raw primary GPT (sectors 0..33)
├── gpt_backup.bin         # Raw backup GPT (last 33 sectors)
├── boot.bin
├── recovery.bin
├── system.bin
├── userdata.bin
└── ...                    # One .bin file per GPT partition entry
```

The `manifest.json` contains all partition metadata including SHA256 hashes, sector locations, and GUIDs.

## Architecture

```
cmd/connect.go    → Shared helper: USB open → Sahara upload → Firehose configure
device/usb.go     → gousb wrapper with timeout support
sahara/           → Binary Sahara protocol (loader upload)
firehose/         → XML Firehose protocol (backup/restore commands)
gpt/              → GPT parsing with correct TotalSectors calculation
manifest/         → manifest.json serialization
```

## Protocols

1. **USB** — Open device (VID 0x05C6, PID 0x9008), claim vendor interface
2. **Sahara** — Upload Firehose programmer binary to device RAM
3. **Firehose** — XML-based protocol for read/write/configure operations

## Entering EDL Mode

- **ADB method**: `adb reboot edl` (device may auto-load programmer → Firehose mode)
- **Physical EDL**: Hold Vol+ and Vol- while connecting USB (device stays in Sahara mode). No known way of doing this on BQ268.
- **BOOT pins**: the BQ268 board has two boot pins that you can short to force the device to power on into EDL mode

## Dependencies

- `github.com/google/gousb` — USB access (wraps libusb-1.0)
- Go standard library only for everything else

## Warning

**Use entirely at your own risk.**

This tool writes directly to raw flash partitions. A bad write, interrupted transfer, or incorrect partition selection can render your device unbootable or permanently erase your data. No warranty is provided, express or implied. The authors accept no responsibility for any damage to your device, data loss, or any other consequence of using this software. Always make a full backup before writing anything, and verify the backup before relying on it.

## License

GNU General Public License v3.0 — see [LICENSE](LICENSE) for details.

This project is derived from [bkerler/EDL](https://github.com/bkerler/EDL).

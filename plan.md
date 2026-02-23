# bq268-edl: A Correct EDL Backup/Restore Tool for msm8909

---

## Journal / Learnings

### 2026-02-23 — Initial implementation complete

**gousb API notes:**
- `cfg.Interface(num, alt)` returns `(*Interface, error)` — no `done` func (that's only `dev.DefaultInterface()`)
- Use `InEndpoint.ReadContext(ctx, buf)` / `OutEndpoint.WriteContext(ctx, buf)` directly; context timeout is the right mechanism
- `NewStream` exists but creating/closing per-chunk is wrong; streams are for persistent prefetch

**GPT totalsectors coincidence:**
- For this BQ268 device (first_usable=34, last_usable=7634910, backup_lba=7634943):
  `first_usable + last_usable = 7634944 = backup_lba + 1` — the Python bug coincidentally gives the correct answer!
- The bug manifests when first_usable is alignment-padded (e.g. 2048): then `first+last = total-1` (off by 1)
- Synthetic tests use first_usable=2048 to demonstrate divergence; real device test confirms correct parsing

**Real device GPT (from testdata/gpt_main0.bin):**
- 36 partitions, sectors 0..7634943 (7634944 total = 3.64 GiB eMMC)
- backup_lba=7634943, first_usable=34, last_usable=7634910

**Firehose XML parsing:**
- Device sometimes sends multiple XML fragments in one bulk transfer; wrap in synthetic `<root>` to parse
- `getsha256digest` returns digest in `<log value="Digest abcdef..."/>` — parse with string prefix match
- A NAK on `getsha256digest` means device doesn't support it — warn but don't fail

**Architecture decisions:**
- `cmd/connect.go` shared helper avoids repeating device-open+sahara+firehose in every command
- `receiveData` uses tee-write pattern (write to file + hash simultaneously) for streaming SHA256
- Byte accounting: `bytes_expected = num_sectors * 512` tracked separately from `bytes_transferred` and `bytes_on_disk`; all three must match

---

## Context

The existing Python EDL tool ([bkerler/edl](https://github.com/bkerler/edl)) has several correctness bugs that matter for reliable device backup and restore:

1. **`totalsectors` bug** — Adds `first_usable_lba + last_usable_lba` instead of computing actual disk size, causing incomplete flash reads
2. **No data verification** — Read path has zero checksumming; no SHA256 comparison after reads
3. **Silent error swallowing** — Bare `except: pass` throughout; partial reads accepted without warning
4. **Backup GPT never read** — `get_backup_gpt()` exists but is dead code
5. **Infinite loops on USB stall** — Zero-byte reads don't increment any timeout counter in `cmd_read()`

This spec describes a focused Go tool that does backup, verify, and restore for a BQ268 (msm8909, eMMC, 512-byte sectors) with correctness as the top priority.

**Reference implementation**: The Python EDL tool checkout at `~/g/bq268/EDL/` can be consulted for protocol details. Key files:
- `edlclient/Library/sahara.py` + `sahara_defs.py` — Sahara packet formats, handshake
- `edlclient/Library/firehose.py` — Firehose XML commands, read/write/configure
- `edlclient/Library/firehose_client.py` — High-level command dispatch (backup, restore, etc.)
- `edlclient/Library/gpt.py` — GPT parsing (contains the totalsectors bug at line 406)
- `edlclient/Library/Connection/usblib.py` — USB endpoint detection

## Target Device

| Property | Value |
|----------|-------|
| Model | BQ268 |
| SoC | Qualcomm Snapdragon 210/212 (msm8909) |
| MSM_ID | 0x9600E1 |
| Storage | eMMC |
| Sector size | 512 bytes |
| Architecture | 32-bit ARM (armeabi-v7a) |
| Android | 8.1.0 Oreo (SDK 27) |
| USB VID:PID | 0x05C6:0x9008 (EDL mode) |

## Scope

- **In scope**: Backup all partitions, verify with SHA256, restore partitions, read/write individual partitions, print GPT, reset device
- **Loader**: User-provided via `--loader` flag (no chip-ID query, no auto-detection)
- **Non-goals**: UFS/NAND/spinor support, loader auto-selection, streaming/diag mode, device-specific unlock modules, peek/poke, erase

## CLI Interface

```
bq268-edl backup   --loader prog.mbn --out ./dump/       # Read all partitions + GPT to directory
bq268-edl restore  --loader prog.mbn --in  ./dump/       # Write partitions back from directory
bq268-edl verify   --loader prog.mbn --in  ./dump/       # SHA256 verify dump against device
bq268-edl printgpt --loader prog.mbn                     # Print partition table
bq268-edl read     --loader prog.mbn -p boot -o boot.img # Read single partition
bq268-edl write    --loader prog.mbn -p boot -i boot.img # Write single partition
bq268-edl reset    --loader prog.mbn                     # Reboot device

Global flags:
  --loader PATH    Path to Firehose programmer binary (.mbn)
  --verbose        Enable protocol-level debug logging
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

### manifest.json

```json
{
  "tool_version": "0.1.0",
  "device": "msm8909",
  "sector_size": 512,
  "total_sectors": 7634944,
  "backup_lba": 7634943,
  "timestamp": "2026-02-23T14:30:00Z",
  "partitions": [
    {
      "name": "boot",
      "start_sector": 131072,
      "num_sectors": 65536,
      "size_bytes": 33554432,
      "sha256": "abcdef0123456789...",
      "file": "boot.bin",
      "type_guid": "20117F86-E985-4357-B9EE-374BC1D8487D",
      "unique_guid": "...",
      "flags": "0x0000000000000000"
    }
  ],
  "gpt_primary_sha256": "...",
  "gpt_backup_sha256": "..."
}
```

---

## Protocol Specification

### Phase 1: USB Connection

1. Open USB device with VID=0x05C6, PID=0x9008
2. Claim vendor-class interface (bInterfaceClass=0xFF)
3. Find bulk IN and bulk OUT endpoints
4. All subsequent IO uses these two endpoints

### Phase 2: Sahara Protocol (loader upload)

Sahara is a binary protocol. All integers are little-endian uint32 unless noted.

#### Packet Structures

**HELLO_REQ** (device → host, 48 bytes):
```
Offset  Size  Field
0       4     cmd = 0x01
4       4     len = 0x30
8       4     version
12      4     version_supported (minimum)
16      4     cmd_packet_length
20      4     mode
24      24    reserved (zeros)
```

**HELLO_RSP** (host → device, 48 bytes):
```
Offset  Size  Field
0       4     cmd = 0x02
4       4     len = 0x30
8       4     version (≤ device version)
12      4     version_min = 1
16      4     cmd_packet_length (echo device value)
20      4     mode = 0x00 (IMAGE_TX_PENDING)
24      24    reserved (zeros)
```

**READ_DATA** (device → host, 20 bytes):
```
Offset  Size  Field
0       4     cmd = 0x03
4       4     len = 0x14
8       4     image_id
12      4     data_offset (byte offset into loader file)
16      4     data_len (bytes requested)
```

**READ_DATA_64** (device → host, 32 bytes):
```
Offset  Size  Field
0       4     cmd = 0x12
4       4     len = 0x20
8       8     image_id (uint64)
16      8     data_offset (uint64)
24      8     data_len (uint64)
```

**END_TRANSFER** (device → host, 16 bytes):
```
Offset  Size  Field
0       4     cmd = 0x04
4       4     len = 0x10
8       4     image_id
12      4     status (0 = success)
```

**DONE_REQ** (host → device, 8 bytes):
```
Offset  Size  Field
0       4     cmd = 0x05
4       4     len = 0x08
```

**DONE_RSP** (device → host, 8 bytes):
```
Offset  Size  Field
0       4     cmd = 0x06
4       4     len = 0x08
```

#### Sahara State Machine

```
USB_CONNECTED
    │
    ▼
WAIT_HELLO ──recv 48 bytes──▶ parse HELLO_REQ
    │                          extract: version, mode
    ▼
SEND_HELLO_RSP ──send 48 bytes──▶ (version matched, mode=IMAGE_TX_PENDING)
    │
    ▼
UPLOAD_LOOP:
    │  recv packet header (first 8 bytes: cmd + len)
    │  ├─ cmd=0x03 (READ_DATA): read 12 more bytes → send loader[offset:offset+len]
    │  ├─ cmd=0x12 (READ_DATA_64): read 24 more bytes → send loader[offset:offset+len]
    │  ├─ cmd=0x04 (END_TRANSFER): read 8 more bytes → check status==0
    │  └─ anything else: error
    │
    ▼ (after END_TRANSFER with status=0)
SEND_DONE ──send DONE_REQ (8 bytes)──▶ recv DONE_RSP (8 bytes)
    │
    ▼
SAHARA_COMPLETE → device boots Firehose programmer
```

### Phase 3: Firehose Protocol (XML over USB bulk)

After Sahara completes, the Firehose programmer is running on-device. All commands are XML. The host sends XML commands; the device responds with XML containing `<response value="ACK"/>` or `<response value="NAK"/>` plus optional `<log value="..."/>` entries.

#### XML Command Format

All commands wrapped in:
```xml
<?xml version="1.0" ?><data><COMMAND .../>\n</data>
```

#### Configure (must be first command)

```xml
<?xml version="1.0" encoding="UTF-8" ?>
<data>
  <configure MemoryName="eMMC" Verbose="0" AlwaysValidate="0"
    MaxDigestTableSizeInBytes="2048"
    MaxPayloadSizeToTargetInBytes="1048576"
    ZLPAwareHost="1" SkipStorageInit="0" SkipWrite="0" />
</data>
```

Response includes negotiated values:
```xml
<data>
  <response value="ACK" MaxPayloadSizeToTargetInBytes="1048576"
    MaxPayloadSizeFromTargetInBytes="8192" MaxXMLSizeInBytes="4096"
    MemoryName="eMMC" TargetName="..." />
</data>
```

Store `MaxPayloadSizeToTargetInBytes` (write chunk size) and `MaxPayloadSizeFromTargetInBytes` (read chunk size from device). Validate both are > 0.

#### Read

```xml
<data>
  <read SECTOR_SIZE_IN_BYTES="512" num_partition_sectors="N"
    physical_partition_number="0" start_sector="S" />
</data>
```

After sending: device sends ACK, then streams `N * 512` raw bytes over bulk IN, then sends final XML ACK. Read in chunks up to 5 MiB from USB until all bytes received.

#### Program (write)

```xml
<data>
  <program SECTOR_SIZE_IN_BYTES="512" num_partition_sectors="N"
    physical_partition_number="0" start_sector="S" />
</data>
```

After sending: device sends ACK, then host streams data over bulk OUT in chunks of `MaxPayloadSizeToTargetInBytes`, then device sends final XML ACK.

#### GetSHA256Digest

```xml
<data>
  <getsha256digest SECTOR_SIZE_IN_BYTES="512"
    num_partition_sectors="N" physical_partition_number="0"
    start_sector="S" />
</data>
```

Response contains digest in `<log value="Digest ..."/>`. Parse the hex string.

#### Power Reset

```xml
<data>
  <power value="reset" />
</data>
```

#### Response Parsing

Read from bulk IN until `<response value` is found in received data. Parse all `<log value="..."/>` entries for error messages. Timeout after 5 seconds of no data (configurable).

An ACK response may also carry key-value attributes that should be captured (especially from `configure`).

---

## Correctness Measures

### 1. SHA256 Verification on Every Read

For each partition during backup:
1. Stream bytes from USB → write to file, feeding through `crypto/sha256` as they arrive (tee writer)
2. After read completes, call `getsha256digest` on device for same sector range
3. Compare local digest vs device digest
4. If device doesn't support `getsha256digest` (NAK response), log warning but still record local hash

### 2. Byte-Exact Accounting

Track three counters per read/write:
- `bytes_expected` = `num_sectors * 512` (from GPT)
- `bytes_transferred` = sum of USB bulk transfer lengths
- `bytes_on_disk` = file size after close

All three must match. Any discrepancy is a hard error, not a warning.

### 3. Correct Total Disk Size

The GPT header contains `backup_lba` — the LBA of the backup GPT header, which is the last sector on disk. Total disk sectors = `backup_lba + 1`. Never compute from `first_usable_lba + last_usable_lba`.

### 4. Full GPT Backup

Always read and store:
- **Primary GPT**: Sectors 0 through `first_usable_lba - 1` (typically 0..33)
- **Backup GPT**: Sectors from `last_usable_lba + 1` through `backup_lba` (typically last 33 sectors)

On restore, write both.

### 5. Timeouts on Every USB Operation

Every USB bulk read and write has an explicit timeout (default 5s for control, 30s for bulk data). A stalled transfer retries up to 3 times, then returns an error. No infinite loops.

### 6. No Silent Error Swallowing

Every error is propagated via Go's explicit `error` returns. Every XML NAK is reported with the full `<log>` content. No deferred recovery — fail loud and early.

### 7. Pre-Restore Safety Checks

Before writing anything during restore:
1. Read current GPT from device
2. Compare partition layout (names, start sectors, sizes) against manifest
3. If any partition's start_sector or num_sectors differs → abort with clear diff
4. Require `--force` flag to override layout mismatch
5. Print summary of what will be written and require confirmation (unless `--yes`)

### 8. Post-Write Verification

After writing each partition during restore:
1. Read it back from device
2. SHA256 compare against source file
3. If mismatch, report which partition and abort immediately

---

## Project Structure

```
/
├── go.mod
├── main.go                 # CLI: flag parsing, command dispatch
├── cmd/
│   ├── backup.go           # backup command implementation
│   ├── restore.go          # restore command with safety checks
│   ├── verify.go           # standalone verify against device
│   ├── readwrite.go        # single partition read/write
│   ├── printgpt.go         # print partition table
│   └── reset.go            # reboot device
├── sahara/
│   ├── sahara.go           # State machine: connect → upload loader → done
│   └── packets.go          # Binary packet structs (encoding/binary)
├── firehose/
│   ├── firehose.go         # Session: configure, read, write, sha256, reset
│   ├── xml.go              # XML command builder + response parser
│   └── transfer.go         # Bulk data transfer with progress + streaming SHA256
├── gpt/
│   ├── gpt.go              # GPT header + entry parsing, correct totalsectors
│   └── gpt_test.go         # Tests against known-good GPT bytes
├── device/
│   └── usb.go              # gousb wrapper: open, endpoints, read/write with timeout
├── manifest/
│   └── manifest.go         # manifest.json serialization/deserialization
└── testdata/
|    └── gpt_primary.bin     # First 34 sectors from device (for unit tests)

```

## Dependencies

- `github.com/google/gousb` — USB access (wraps libusb-1.0)
- Go standard library only for everything else: `encoding/xml`, `encoding/binary`, `crypto/sha256`, `encoding/json`, `flag`, `io`, `os`, `fmt`, `log`

System requirement: `libusb-1.0` installed (`brew install libusb` on macOS).

## Implementation Order

1. ✅ **`device/usb.go`** — USB open/close/read/write with timeouts
2. ✅ **`sahara/packets.go`** — Packet struct definitions + encode/decode
3. ✅ **`sahara/sahara.go`** — Handshake + loader upload state machine
4. ✅ **`firehose/xml.go`** — XML command builder + response parser
5. ✅ **`firehose/firehose.go`** — Configure, read, write, sha256, reset
6. ✅ **`firehose/transfer.go`** — Bulk transfer with streaming SHA256 + progress
7. ✅ **`gpt/gpt.go`** — GPT parsing with correct totalsectors
8. ✅ **`manifest/manifest.go`** — manifest.json read/write
9. ✅ **`cmd/printgpt.go`** — First end-to-end testable command
10. ✅ **`cmd/backup.go`** — Full backup with per-partition SHA256 verification
11. ✅ **`cmd/verify.go`** — Verify dump against live device
12. ✅ **`cmd/restore.go`** — Restore with pre-checks + post-write verification
13. ✅ **`cmd/readwrite.go`** + **`cmd/reset.go`** — Single partition ops + reset
14. ✅ **`main.go`** — Wire commands together

**All implementation phases complete. Pending: integration testing against live device.**

## Testing Strategy

1. **Unit: GPT parser** — Parse raw GPT bytes from device, verify partition names/offsets/sizes match known layout
2. **Unit: Sahara packets** — Encode/decode round-trip for all packet types
3. **Unit: Firehose XML** — Verify generated XML strings match expected format
4. **Unit: Manifest** — JSON round-trip serialization
5. **Integration: `printgpt`** — Run against live device, compare output to Python EDL tool
6. **Integration: `backup` → `verify`** — Backup should produce a directory that passes verify
7. **Cross-check: `backup` vs existing dumps** — SHA256 of backed-up partitions should match `~/g/bq268/backups/edl/` files

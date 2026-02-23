# bq268-edl Project Memory

## What this is
Go tool for EDL (Emergency Download) backup/restore of a BQ268 (msm8909/Snapdragon 210) device.
Fixes correctness bugs in the Python bkerler/edl tool.

## Key files
- `plan.md` — spec, implementation tracker, journal (source of truth)
- `device/usb.go` — gousb wrapper (VID=0x05C6, PID=0x9008)
- `sahara/` — binary Sahara protocol (loader upload)
- `firehose/` — XML Firehose protocol (backup/restore commands)
- `gpt/` — GPT parsing with correct TotalSectors = BackupLBA + 1
- `manifest/` — manifest.json serialization
- `cmd/` — CLI commands (backup, restore, verify, printgpt, read, write, reset)
- `testdata/gpt_main0.bin` — real device GPT dump (11 sectors, 36 partitions)

## Real device layout (BQ268)
- TotalSectors=7634944, BackupLBA=7634943, FirstUsable=34, LastUsable=7634910
- 36 partitions; key ones: modem@131072, boot@269408, system@334944, userdata@3214354

## Architecture
- `cmd/connect.go` is the shared helper (USB open → Sahara upload → Firehose configure)
- `firehose.Session.ReadSectors` uses tee-write for streaming SHA256 during transfer
- Every read/write verifies SHA256 (local vs device getsha256digest + byte accounting)
- Restore has pre-check (GPT layout comparison) + post-write read-back verification

## gousb API notes
- `cfg.Interface(num, alt)` returns `(*Interface, error)` — no done func
- Use `ReadContext`/`WriteContext` with context timeout; don't use streams per-chunk
- `dev.DefaultInterface()` returns `(intf, done, err)` — different from `cfg.Interface`

## Status
All 14 implementation phases complete. Pending: integration test against live device.

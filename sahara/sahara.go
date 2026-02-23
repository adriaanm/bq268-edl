package sahara

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/adriaan/bq268-edl/device"
)

// ErrAlreadyFirehose is returned by Upload when the device already has a
// Firehose programmer running (no Sahara handshake needed).
var ErrAlreadyFirehose = errors.New("device already in Firehose mode")

// Upload performs the full Sahara handshake and uploads the loader binary.
// Returns ErrAlreadyFirehose if the device is already running a Firehose
// programmer (e.g. after `adb reboot edl` when a programmer is in flash).
// On success, the device boots the Firehose programmer.
func Upload(dev *device.Device, loaderPath string) error {
	loader, err := os.ReadFile(loaderPath)
	if err != nil {
		return fmt.Errorf("read loader %s: %w", loaderPath, err)
	}

	if dev.Verbose {
		fmt.Printf("[sahara] loader: %s (%d bytes)\n", loaderPath, len(loader))
	}

	// Step 1: Detect mode and receive HELLO_REQ.
	//
	// The device can be in one of three states when we connect:
	//   a) Fresh Sahara boot — sends HELLO_REQ immediately.
	//   b) Already-running Firehose programmer — silent until we send XML.
	//   c) Mid-Sahara (HELLO_REQ consumed by another process) — silent but
	//      responds to Sahara packets, not XML; will re-send HELLO_REQ after
	//      its retry timeout.
	//
	// Strategy: short read → XML probe if quiet → long wait if Sahara binary
	// in probe response (device will eventually re-send HELLO_REQ).
	pkt := make([]byte, 512)
	n, readErr := dev.ReadSome(pkt, 2*time.Second)
	if readErr != nil {
		// Nothing spontaneous — probe for Firehose.
		xmlNOP := []byte(`<?xml version="1.0" ?><data><nop /></data>`)
		if werr := dev.Write(xmlNOP, device.DefaultTimeout); werr != nil {
			return fmt.Errorf("sahara: XML probe write: %w", werr)
		}
		n, readErr = dev.ReadSome(pkt, 2*time.Second)
		if readErr == nil && bytes.Contains(pkt[:n], []byte("<?xml")) {
			if dev.Verbose {
				fmt.Printf("[sahara] device already in Firehose mode — skipping loader upload\n")
			}
			return ErrAlreadyFirehose
		}
		// Got Sahara binary (or nothing) in response to XML probe — the
		// device is in Sahara mode but mid-session.  Wait up to 30 s for it
		// to re-send HELLO_REQ.
		if dev.Verbose {
			fmt.Printf("[sahara] device in mid-Sahara state; waiting for HELLO_REQ retry...\n")
		}
		n, readErr = dev.ReadSome(pkt, 30*time.Second)
		if readErr != nil {
			return fmt.Errorf("sahara: read HELLO_REQ: %w", readErr)
		}
	}

	// Received something — check what it is.
	if n > 0 && bytes.Contains(pkt[:n], []byte("<?xml")) {
		if dev.Verbose {
			fmt.Printf("[sahara] device already in Firehose mode — skipping loader upload\n")
		}
		return ErrAlreadyFirehose
	}
	if n < 8 || pkt[0] != CmdHelloReq {
		return fmt.Errorf("sahara: unexpected first packet (% x)", pkt[:n])
	}
	if n < 48 {
		return fmt.Errorf("sahara: HELLO_REQ too short (%d bytes)", n)
	}

	hello, err := ParseHelloReq(pkt[:48])
	if err != nil {
		return fmt.Errorf("sahara: %w", err)
	}
	if dev.Verbose {
		fmt.Printf("[sahara] HELLO_REQ: version=%d mode=0x%x cmdpacketlen=%d\n",
			hello.Version, hello.Mode, hello.CmdPacketLength)
	}

	// Step 2: Send HELLO_RSP with COMMAND mode to enter command mode first.
	// This matches the Python edl tool: it always enters command mode before
	// uploading the loader, which is required by this device.
	rsp := MakeHelloRsp(hello, ModeCommand)
	if err := dev.Write(rsp, device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: send HELLO_RSP(command): %w", err)
	}

	// Step 3: Read CMD_READY — device acknowledges command mode.
	n, err = dev.ReadSome(pkt, device.DefaultTimeout)
	if err != nil {
		return fmt.Errorf("sahara: read CMD_READY: %w", err)
	}
	if dev.Verbose {
		dump := n
		if dump > 16 {
			dump = 16
		}
		fmt.Printf("[sahara] cmd_ready rx %d bytes: % x\n", n, pkt[:dump])
	}
	if n < 8 {
		return fmt.Errorf("sahara: CMD_READY too short (%d bytes)", n)
	}
	cmdReadyHdr, err := ParseHdr(pkt[:8])
	if err != nil {
		return fmt.Errorf("sahara: CMD_READY header: %w", err)
	}
	if cmdReadyHdr.Cmd != CmdCmdReady {
		return fmt.Errorf("sahara: expected CMD_READY (0x%02x), got 0x%02x", CmdCmdReady, cmdReadyHdr.Cmd)
	}

	// Step 4: Send SWITCH_MODE_REQ with COMMAND mode to trigger a fresh HELLO_REQ.
	if dev.Verbose {
		fmt.Printf("[sahara] sending SWITCH_MODE → mode=0x%x\n", ModeCommand)
	}
	if err := dev.Write(MakeSwitchMode(ModeCommand), device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: send SWITCH_MODE: %w", err)
	}

	// Step 5: Read the fresh HELLO_REQ the device sends after mode switch.
	n, err = dev.ReadSome(pkt, device.DefaultTimeout)
	if err != nil {
		return fmt.Errorf("sahara: read HELLO_REQ (post-switch): %w", err)
	}
	if n < 48 {
		return fmt.Errorf("sahara: HELLO_REQ (post-switch) too short (%d bytes)", n)
	}
	hello, err = ParseHelloReq(pkt[:48])
	if err != nil {
		return fmt.Errorf("sahara: %w", err)
	}
	if dev.Verbose {
		fmt.Printf("[sahara] HELLO_REQ (post-switch): version=%d mode=0x%x cmdpacketlen=%d\n",
			hello.Version, hello.Mode, hello.CmdPacketLength)
	}

	// Step 6: Send HELLO_RSP with IMAGE_TX_PENDING to start the upload.
	rsp = MakeHelloRsp(hello, ModeImageTxPending)
	if err := dev.Write(rsp, device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: send HELLO_RSP(upload): %w", err)
	}

	// Step 7: Upload loop — service READ_DATA / READ_DATA_64 / END_TRANSFER.
	// Read full packets into the same 512-byte buffer (max USB bulk packet
	// size) to avoid LIBUSB_ERROR_OVERFLOW when the device sends a complete
	// packet but we only ask for the 8-byte header portion.
	for {
		n, err = dev.ReadSome(pkt, device.DefaultTimeout)
		if err != nil {
			return fmt.Errorf("sahara: read packet: %w", err)
		}
		if n < 8 {
			return fmt.Errorf("sahara: packet too short (%d bytes)", n)
		}
		if dev.Verbose {
			dump := n
			if dump > 32 {
				dump = 32
			}
			fmt.Printf("[sahara] rx %d bytes: % x\n", n, pkt[:dump])
		}
		h, err := ParseHdr(pkt[:8])
		if err != nil {
			return err
		}

		switch h.Cmd {
		case CmdReadData:
			if n < 20 {
				return fmt.Errorf("sahara: READ_DATA truncated (%d bytes)", n)
			}
			rd, err := ParseReadData(pkt[:20])
			if err != nil {
				return err
			}
			if err := sendLoaderChunk(dev, loader, uint64(rd.DataOffset), uint64(rd.DataLen)); err != nil {
				return err
			}

		case CmdReadData64:
			if n < 32 {
				return fmt.Errorf("sahara: READ_DATA_64 truncated (%d bytes)", n)
			}
			rd, err := ParseReadData64(pkt[:32])
			if err != nil {
				return err
			}
			if err := sendLoaderChunk(dev, loader, rd.DataOffset, rd.DataLen); err != nil {
				return err
			}

		case CmdEndXfer:
			if n < 16 {
				return fmt.Errorf("sahara: END_TRANSFER truncated (%d bytes)", n)
			}
			et, err := ParseEndTransfer(pkt[:16])
			if err != nil {
				return err
			}
			if dev.Verbose {
				fmt.Printf("[sahara] END_TRANSFER: imageID=0x%x status=0x%x\n", et.ImageID, et.Status)
			}
			if et.Status != 0 {
				return fmt.Errorf("sahara: END_TRANSFER imageID=0x%x status=0x%x (error)", et.ImageID, et.Status)
			}
			if dev.Verbose {
				fmt.Printf("[sahara] END_TRANSFER OK\n")
			}
			goto sendDone

		default:
			return fmt.Errorf("sahara: unexpected cmd=0x%02x in upload loop", h.Cmd)
		}
	}

sendDone:
	// Step 4: Send DONE_REQ, receive DONE_RSP.
	if err := dev.Write(MakeDoneReq(), device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: send DONE_REQ: %w", err)
	}

	n, err = dev.ReadSome(pkt, device.DefaultTimeout)
	if err != nil {
		return fmt.Errorf("sahara: read DONE_RSP: %w", err)
	}
	if n < 8 {
		return fmt.Errorf("sahara: DONE_RSP too short (%d bytes)", n)
	}
	if _, err := ParseDoneRsp(pkt[:8]); err != nil {
		return fmt.Errorf("sahara: %w", err)
	}

	if dev.Verbose {
		fmt.Printf("[sahara] complete — Firehose programmer running\n")
	}

	// Give the Firehose programmer time to boot and initialise its USB stack.
	// After a fresh Sahara upload the device needs ~1 s before it starts
	// accepting XML commands on the bulk endpoints.
	time.Sleep(1500 * time.Millisecond)
	return nil
}

// sendLoaderChunk sends a slice of the loader binary to the device.
// If the requested range extends beyond the loader, the remainder is padded
// with 0xFF (matching the Python edl tool's behaviour).
func sendLoaderChunk(dev *device.Device, loader []byte, offset, length uint64) error {
	end := offset + length
	var chunk []byte
	if offset >= uint64(len(loader)) {
		// Entirely beyond end — send all padding.
		chunk = bytes.Repeat([]byte{0xFF}, int(length))
	} else if end > uint64(len(loader)) {
		// Partially beyond end — real data then padding.
		real := loader[offset:]
		pad := bytes.Repeat([]byte{0xFF}, int(end)-len(loader))
		chunk = append(real, pad...)
	} else {
		chunk = loader[offset:end]
	}
	if dev.Verbose {
		fmt.Printf("[sahara] send loader[%d:%d] (%d bytes)\n", offset, end, len(chunk))
	}
	return dev.Write(chunk, device.DefaultTimeout)
}

package sahara

import (
	"fmt"
	"os"
	"time"

	"github.com/adriaan/bq268-edl/device"
)

// Upload performs the full Sahara handshake and uploads the loader binary.
// On success, the device boots the Firehose programmer.
func Upload(dev *device.Device, loaderPath string) error {
	loader, err := os.ReadFile(loaderPath)
	if err != nil {
		return fmt.Errorf("read loader %s: %w", loaderPath, err)
	}

	if dev.Verbose {
		fmt.Printf("[sahara] loader: %s (%d bytes)\n", loaderPath, len(loader))
	}

	// Step 1: Receive HELLO_REQ (48 bytes).
	buf := make([]byte, 48)
	if err := dev.ReadFull(buf, device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: read HELLO_REQ: %w", err)
	}
	hello, err := ParseHelloReq(buf)
	if err != nil {
		return fmt.Errorf("sahara: %w", err)
	}
	if dev.Verbose {
		fmt.Printf("[sahara] HELLO_REQ: version=%d mode=0x%x\n", hello.Version, hello.Mode)
	}

	// Step 2: Send HELLO_RSP.
	rsp := MakeHelloRsp(hello)
	if err := dev.Write(rsp, device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: send HELLO_RSP: %w", err)
	}

	// Step 3: Upload loop — service READ_DATA / READ_DATA_64 / END_TRANSFER.
	hdrBuf := make([]byte, 8)
	for {
		if err := dev.ReadFull(hdrBuf, device.DefaultTimeout); err != nil {
			return fmt.Errorf("sahara: read packet header: %w", err)
		}
		h, err := ParseHdr(hdrBuf)
		if err != nil {
			return err
		}

		switch h.Cmd {
		case CmdReadData:
			rest := make([]byte, 12)
			if err := dev.ReadFull(rest, device.DefaultTimeout); err != nil {
				return fmt.Errorf("sahara: read READ_DATA body: %w", err)
			}
			rd, err := ParseReadData(hdrBuf, rest)
			if err != nil {
				return err
			}
			if err := sendLoaderChunk(dev, loader, uint64(rd.DataOffset), uint64(rd.DataLen)); err != nil {
				return err
			}

		case CmdReadData64:
			rest := make([]byte, 24)
			if err := dev.ReadFull(rest, device.DefaultTimeout); err != nil {
				return fmt.Errorf("sahara: read READ_DATA_64 body: %w", err)
			}
			rd, err := ParseReadData64(hdrBuf, rest)
			if err != nil {
				return err
			}
			if err := sendLoaderChunk(dev, loader, rd.DataOffset, rd.DataLen); err != nil {
				return err
			}

		case CmdEndXfer:
			rest := make([]byte, 8)
			if err := dev.ReadFull(rest, device.DefaultTimeout); err != nil {
				return fmt.Errorf("sahara: read END_TRANSFER body: %w", err)
			}
			et, err := ParseEndTransfer(hdrBuf, rest)
			if err != nil {
				return err
			}
			if et.Status != 0 {
				return fmt.Errorf("sahara: END_TRANSFER status=0x%x (error)", et.Status)
			}
			if dev.Verbose {
				fmt.Printf("[sahara] END_TRANSFER OK\n")
			}
			// Proceed to DONE handshake.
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

	doneRspBuf := make([]byte, 8)
	if err := dev.ReadFull(doneRspBuf, device.DefaultTimeout); err != nil {
		return fmt.Errorf("sahara: read DONE_RSP: %w", err)
	}
	if _, err := ParseDoneRsp(doneRspBuf); err != nil {
		return fmt.Errorf("sahara: %w", err)
	}

	if dev.Verbose {
		fmt.Printf("[sahara] complete — Firehose programmer running\n")
	}

	// Give the programmer a moment to initialise.
	time.Sleep(200 * time.Millisecond)
	return nil
}

// sendLoaderChunk sends a slice of the loader binary to the device.
func sendLoaderChunk(dev *device.Device, loader []byte, offset, length uint64) error {
	if offset >= uint64(len(loader)) {
		return fmt.Errorf("sahara: READ_DATA offset %d beyond loader size %d", offset, len(loader))
	}
	end := offset + length
	if end > uint64(len(loader)) {
		end = uint64(len(loader))
	}
	chunk := loader[offset:end]
	if dev.Verbose {
		fmt.Printf("[sahara] send loader[%d:%d] (%d bytes)\n", offset, end, len(chunk))
	}
	return dev.Write(chunk, device.DefaultTimeout)
}

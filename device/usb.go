// Package device wraps gousb for EDL USB access.
// EDL mode: VID=0x05C6, PID=0x9008, vendor-class interface (bInterfaceClass=0xFF).
package device

import (
	"context"
	"fmt"
	"time"

	"github.com/google/gousb"
)

const (
	VID = gousb.ID(0x05C6)
	PID = gousb.ID(0x9008)

	// DefaultTimeout for control/short operations.
	DefaultTimeout = 5 * time.Second
	// BulkTimeout for bulk data transfers.
	BulkTimeout = 30 * time.Second

	maxStalls = 3
)

// Device represents an open EDL USB connection.
type Device struct {
	ctx     *gousb.Context
	dev     *gousb.Device
	cfg     *gousb.Config
	intf    *gousb.Interface
	bulkIn  *gousb.InEndpoint
	bulkOut *gousb.OutEndpoint
	Verbose  bool
	ShowLogs bool
}

// Open finds and opens the first EDL-mode device.
func Open(verbose bool) (*Device, error) {
	ctx := gousb.NewContext()

	dev, err := ctx.OpenDeviceWithVIDPID(VID, PID)
	if err != nil {
		ctx.Close()
		return nil, fmt.Errorf("open USB device %04x:%04x: %w", uint16(VID), uint16(PID), err)
	}
	if dev == nil {
		ctx.Close()
		return nil, fmt.Errorf("device %04x:%04x not found (is it in EDL mode?)", uint16(VID), uint16(PID))
	}

	// No SetAutoDetach: on macOS there is no kernel driver to detach and
	// gousb would otherwise try to call libusb_detach_kernel_driver (which
	// needs root) even when the device is already in the right config.

	cfg, err := dev.Config(1)
	if err != nil {
		dev.Close()
		ctx.Close()
		return nil, fmt.Errorf("get config 1: %w", err)
	}

	// Find vendor-class interface (bInterfaceClass=0xFF).
	var intf *gousb.Interface
	for _, iDesc := range cfg.Desc.Interfaces {
		for _, altDesc := range iDesc.AltSettings {
			if altDesc.Class == gousb.ClassVendorSpec {
				intf, err = cfg.Interface(iDesc.Number, altDesc.Alternate)
				if err != nil {
					cfg.Close()
					dev.Close()
					ctx.Close()
					return nil, fmt.Errorf("claim interface %d alt %d: %w",
						iDesc.Number, altDesc.Alternate, err)
				}
				goto foundInterface
			}
		}
	}
	cfg.Close()
	dev.Close()
	ctx.Close()
	return nil, fmt.Errorf("no vendor-class interface found on device %04x:%04x", VID, PID)

foundInterface:
	d := &Device{
		ctx:     ctx,
		dev:     dev,
		cfg:     cfg,
		intf:    intf,
		Verbose: verbose,
	}

	// Find bulk IN and OUT endpoints.
	for _, epDesc := range intf.Setting.Endpoints {
		switch {
		case epDesc.Direction == gousb.EndpointDirectionIn &&
			epDesc.TransferType == gousb.TransferTypeBulk:
			d.bulkIn, err = intf.InEndpoint(epDesc.Number)
			if err != nil {
				d.Close()
				return nil, fmt.Errorf("open bulk IN endpoint: %w", err)
			}
		case epDesc.Direction == gousb.EndpointDirectionOut &&
			epDesc.TransferType == gousb.TransferTypeBulk:
			d.bulkOut, err = intf.OutEndpoint(epDesc.Number)
			if err != nil {
				d.Close()
				return nil, fmt.Errorf("open bulk OUT endpoint: %w", err)
			}
		}
	}

	if d.bulkIn == nil {
		d.Close()
		return nil, fmt.Errorf("no bulk IN endpoint found")
	}
	if d.bulkOut == nil {
		d.Close()
		return nil, fmt.Errorf("no bulk OUT endpoint found")
	}

	if verbose {
		fmt.Printf("[usb] opened %04x:%04x bulk-in=0x%02x bulk-out=0x%02x\n",
			uint16(VID), uint16(PID),
			d.bulkIn.Desc.Number,
			d.bulkOut.Desc.Number)
	}

	return d, nil
}

// Close releases all USB resources.
func (d *Device) Close() {
	if d.intf != nil {
		d.intf.Close()
	}
	if d.cfg != nil {
		d.cfg.Close()
	}
	if d.dev != nil {
		d.dev.Close()
	}
	if d.ctx != nil {
		d.ctx.Close()
	}
}

// ReadFull reads exactly len(p) bytes from bulk IN within the given timeout.
// Returns error on stall (3 consecutive zero-byte reads) or timeout.
func (d *Device) ReadFull(p []byte, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	total := 0
	stalls := 0

	for total < len(p) {
		n, err := d.bulkIn.ReadContext(ctx, p[total:])
		if n > 0 {
			total += n
			stalls = 0
		}
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("bulk IN timeout after %v (read %d/%d bytes)", timeout, total, len(p))
			}
			return fmt.Errorf("bulk IN read at offset %d: %w", total, err)
		}
		if n == 0 {
			stalls++
			if stalls >= maxStalls {
				return fmt.Errorf("bulk IN: %d consecutive zero-byte reads (USB stall)", maxStalls)
			}
		}
	}
	return nil
}

// ReadSome reads between 1 and len(buf) bytes from bulk IN.
// Used for streaming large payloads where the caller reassembles chunks.
// Returns (n, nil) on success, (0, err) on stall or timeout.
func (d *Device) ReadSome(buf []byte, timeout time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	for stalls := 0; stalls < maxStalls; {
		n, err := d.bulkIn.ReadContext(ctx, buf)
		if n > 0 {
			return n, nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return 0, fmt.Errorf("bulk IN timeout after %v", timeout)
			}
			return 0, fmt.Errorf("bulk IN read: %w", err)
		}
		stalls++
	}
	return 0, fmt.Errorf("bulk IN: %d consecutive zero-byte reads (USB stall)", maxStalls)
}

// Write sends all of p over bulk OUT within the given timeout.
func (d *Device) Write(p []byte, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	total := 0
	for total < len(p) {
		n, err := d.bulkOut.WriteContext(ctx, p[total:])
		total += n
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("bulk OUT timeout after %v (sent %d/%d bytes)", timeout, total, len(p))
			}
			return fmt.Errorf("bulk OUT write at offset %d: %w", total-n, err)
		}
	}
	return nil
}

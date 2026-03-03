package cmd

import (
	"errors"
	"fmt"
	"log"

	"github.com/adriaan/bq268-edl/device"
	"github.com/adriaan/bq268-edl/firehose"
	"github.com/adriaan/bq268-edl/sahara"
)

// connect opens the USB device, uploads the loader via Sahara if needed, and
// establishes a Firehose session. The caller must call dev.Close() when done.
func connect(loader string, verbose, showLogs bool) (*device.Device, *firehose.Session, error) {
	dev, err := device.Open(verbose)
	if err == nil {
		dev.ShowLogs = showLogs
	}
	if err != nil {
		return nil, nil, fmt.Errorf("open device: %w", err)
	}

	if err := sahara.Upload(dev, loader); err != nil {
		if !errors.Is(err, sahara.ErrAlreadyFirehose) {
			dev.Close()
			return nil, nil, fmt.Errorf("sahara: %w", err)
		}
		// Device already has programmer running — proceed directly to Firehose.
	}

	sess, err := firehose.Open(dev)
	if err != nil {
		dev.Close()
		return nil, nil, fmt.Errorf("firehose: %w", err)
	}

	return dev, sess, nil
}

// mustConnect is like connect but calls log.Fatal on error.
func mustConnect(loader string, verbose, showLogs bool) (*device.Device, *firehose.Session) {
	dev, sess, err := connect(loader, verbose, showLogs)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	return dev, sess
}

package firehose

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/adriaan/bq268-edl/device"
)

const (
	// readBufSize is the per-USB-read buffer size when pulling data from the device.
	readBufSize = 5 * 1024 * 1024 // 5 MiB
)

// readResult summarises a completed bulk read.
type readResult struct {
	BytesTransferred uint64
	SHA256           []byte
}

// receiveData streams numSectors*512 bytes from the device to w,
// simultaneously computing SHA256. It also watches for the trailing
// XML ACK that the device sends after the data.
func receiveData(dev *device.Device, w io.Writer, numSectors uint64) (readResult, error) {
	total := numSectors * 512
	var (
		received uint64
		h        hash.Hash = sha256.New()
		xmlBuf   bytes.Buffer
	)

	buf := make([]byte, readBufSize)

	for received < total {
		want := total - received
		if uint64(len(buf)) < want {
			want = uint64(len(buf))
		}
		n, err := dev.ReadSome(buf[:want], device.BulkTimeout)
		if err != nil {
			return readResult{}, fmt.Errorf("read data at offset %d: %w", received, err)
		}
		chunk := buf[:n]

		// Bytes may be mixed: data bytes followed by XML ACK.
		// While we haven't received all expected data bytes, treat everything as data.
		dataChunk := chunk
		if received+uint64(n) > total {
			// More bytes than expected — split at boundary.
			split := total - received
			dataChunk = chunk[:split]
			xmlBuf.Write(chunk[split:])
		}

		if _, err := w.Write(dataChunk); err != nil {
			return readResult{}, fmt.Errorf("write to output at offset %d: %w", received, err)
		}
		h.Write(dataChunk)
		received += uint64(len(dataChunk))
	}

	if received != total {
		return readResult{}, fmt.Errorf("byte accounting error: received %d, expected %d", received, total)
	}

	return readResult{
		BytesTransferred: received,
		SHA256:           h.Sum(nil),
	}, nil
}

// readResponseXML reads the trailing XML ACK after a data transfer.
// It first drains any buffered bytes already collected during receiveData,
// then reads more from USB until a <response> element is found.
func readResponseXML(dev *device.Device, already []byte) (*Response, error) {
	var buf bytes.Buffer
	buf.Write(already)

	xmlReadBuf := make([]byte, 65536)
	for !containsResponse(buf.Bytes()) {
		n, err := dev.ReadSome(xmlReadBuf, device.DefaultTimeout)
		if err != nil {
			return nil, fmt.Errorf("read response XML: %w", err)
		}
		buf.Write(xmlReadBuf[:n])
		if buf.Len() > 1<<20 {
			return nil, fmt.Errorf("response XML buffer overflow (%d bytes)", buf.Len())
		}
	}
	return ParseResponse(buf.Bytes())
}

// sendData streams all data from r to the device in chunks of chunkSize.
// If pad is true, any bytes not provided by r before totalBytes is reached
// are filled with zeros. Returns the SHA256 of the data sent.
// progress, if non-nil, is called after each chunk with (bytesSent, totalBytes).
func sendData(dev *device.Device, r io.Reader, totalBytes uint64, chunkSize int, pad bool, progress func(done, total uint64)) ([]byte, error) {
	h := sha256.New()
	buf := make([]byte, chunkSize)
	var sent uint64
	srcDone := false

	for sent < totalBytes {
		want := totalBytes - sent
		if uint64(chunkSize) < want {
			want = uint64(chunkSize)
		}
		chunk := buf[:want]

		if !srcDone {
			n, err := io.ReadFull(r, chunk)
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				if !pad {
					break // byte accounting will report the short send
				}
				srcDone = true
				for i := n; i < len(chunk); i++ {
					chunk[i] = 0
				}
			} else if err != nil {
				return nil, fmt.Errorf("read source at offset %d: %w", sent, err)
			}
		} else {
			for i := range chunk {
				chunk[i] = 0
			}
		}

		h.Write(chunk)
		if err := dev.Write(chunk, device.BulkTimeout); err != nil {
			return nil, fmt.Errorf("send data at offset %d: %w", sent, err)
		}
		sent += uint64(len(chunk))
		if progress != nil {
			progress(sent, totalBytes)
		}
	}

	if sent != totalBytes {
		return nil, fmt.Errorf("byte accounting error: sent %d, expected %d", sent, totalBytes)
	}

	return h.Sum(nil), nil
}

// progressWriter wraps an io.Writer and calls a callback on each write.
type progressWriter struct {
	w        io.Writer
	total    uint64
	done     uint64
	callback func(done, total uint64)
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n, err := pw.w.Write(p)
	pw.done += uint64(n)
	if pw.callback != nil {
		pw.callback(pw.done, pw.total)
	}
	return n, err
}

// responseTimeout is the timeout for reading a trailing XML ACK after data.
const responseTimeout = 10 * time.Second

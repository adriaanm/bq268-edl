// Package firehose implements the Qualcomm Firehose XML-over-USB protocol.
// After Sahara completes, the Firehose programmer is running on-device.
// All commands are XML; the device responds with ACK/NAK + optional log entries.
package firehose

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"time"

	"github.com/adriaan/bq268-edl/device"
)

// ErrNoResponse is returned when the device sends no bytes at all within the
// response timeout. It is distinct from a mid-response timeout (partial XML
// received) which indicates a genuine communication failure.
var ErrNoResponse = errors.New("device sent no response")

// Session holds a configured Firehose session.
type Session struct {
	dev                           *device.Device
	maxPayloadSizeToTarget        int // write chunk size
	maxPayloadSizeFromTarget      int // read chunk size (informational)
}

// Open configures a Firehose session.
// It sends the configure command and negotiates transfer sizes.
func Open(dev *device.Device) (*Session, error) {
	s := &Session{
		dev:                      dev,
		maxPayloadSizeToTarget:   1048576,
		maxPayloadSizeFromTarget: 8192,
	}

	resp, err := s.cmd(ConfigureCmd(s.maxPayloadSizeToTarget))
	if err != nil {
		return nil, fmt.Errorf("firehose configure: %w", err)
	}
	if !resp.ACK {
		return nil, fmt.Errorf("firehose configure NAK: %v", resp.Logs)
	}

	// Use device-negotiated chunk sizes if provided.
	if v := resp.Attrs["MaxPayloadSizeToTargetInBytes"]; v != "" {
		n, err := strconv.Atoi(v)
		if err == nil && n > 0 {
			s.maxPayloadSizeToTarget = n
		}
	}
	if v := resp.Attrs["MaxPayloadSizeFromTargetInBytes"]; v != "" {
		n, err := strconv.Atoi(v)
		if err == nil && n > 0 {
			s.maxPayloadSizeFromTarget = n
		}
	}

	if dev.Verbose {
		fmt.Printf("[firehose] configured: write_chunk=%d read_chunk=%d target=%q\n",
			s.maxPayloadSizeToTarget,
			s.maxPayloadSizeFromTarget,
			resp.Attrs["TargetName"])
	}

	// Drain any trailing log packets the device sends after the configure ACK.
	// The device emits an extra <log> after the ACK; if we don't consume it
	// the programmer's IN FIFO stays occupied and it NAKs our next OUT write.
	s.drainIn(500 * time.Millisecond)

	return s, nil
}

// drainIn reads and discards any pending data from bulk IN until the pipe is
// idle for the given timeout.
func (s *Session) drainIn(timeout time.Duration) {
	buf := make([]byte, 65536)
	for {
		n, err := s.dev.ReadSome(buf, timeout)
		if err != nil || n == 0 {
			return
		}
		if s.dev.Verbose {
			fmt.Printf("[firehose] drain %d bytes\n", n)
		}
	}
}

// ReadSectors reads numSectors sectors starting at startSector into w.
// Returns the SHA256 of the received bytes.
func (s *Session) ReadSectors(startSector, numSectors uint64, w io.Writer, progress func(done, total uint64)) ([]byte, error) {
	totalBytes := numSectors * 512

	// Send read command and get initial ACK.
	resp, err := s.cmd(ReadCmd(startSector, numSectors))
	if err != nil {
		return nil, fmt.Errorf("read sectors [%d+%d]: send cmd: %w", startSector, numSectors, err)
	}
	if !resp.ACK {
		return nil, fmt.Errorf("read sectors [%d+%d]: NAK: %v", startSector, numSectors, resp.Logs)
	}

	var pw io.Writer = w
	if progress != nil {
		pw = &progressWriter{w: w, total: totalBytes, callback: progress}
	}

	result, err := receiveData(s.dev, pw, numSectors)
	if err != nil {
		return nil, fmt.Errorf("read sectors [%d+%d]: %w", startSector, numSectors, err)
	}

	if result.BytesTransferred != totalBytes {
		return nil, fmt.Errorf("read sectors [%d+%d]: transferred %d bytes, expected %d",
			startSector, numSectors, result.BytesTransferred, totalBytes)
	}

	// Read trailing XML ACK.
	finalResp, err := readResponseXML(s.dev, nil)
	if err != nil {
		return nil, fmt.Errorf("read sectors [%d+%d]: trailing ACK: %w", startSector, numSectors, err)
	}
	if !finalResp.ACK {
		return nil, fmt.Errorf("read sectors [%d+%d]: final NAK: %v", startSector, numSectors, finalResp.Logs)
	}

	if s.dev.Verbose {
		fmt.Printf("[firehose] read [%d+%d] = %d bytes SHA256=%s\n",
			startSector, numSectors, result.BytesTransferred,
			hex.EncodeToString(result.SHA256[:8])+"...")
	}

	return result.SHA256, nil
}

// WriteSectors writes data from r to numSectors sectors starting at startSector.
// If pad is true, any bytes not provided by r are zero-filled to complete the transfer.
// Returns the SHA256 of the written bytes.
func (s *Session) WriteSectors(startSector, numSectors uint64, r io.Reader, progress func(done, total uint64), pad bool) ([]byte, error) {
	totalBytes := numSectors * 512

	// Send program command and get initial ACK.
	resp, err := s.cmd(ProgramCmd(startSector, numSectors))
	if err != nil {
		return nil, fmt.Errorf("write sectors [%d+%d]: send cmd: %w", startSector, numSectors, err)
	}
	if !resp.ACK {
		return nil, fmt.Errorf("write sectors [%d+%d]: NAK: %v", startSector, numSectors, resp.Logs)
	}

	var src io.Reader = r
	if progress != nil {
		// Wrap with a counting reader for progress reporting.
		src = &countingReader{r: r, total: totalBytes, callback: progress}
	}

	sha, err := sendData(s.dev, src, totalBytes, s.maxPayloadSizeToTarget, pad)
	if err != nil {
		return nil, fmt.Errorf("write sectors [%d+%d]: %w", startSector, numSectors, err)
	}

	// Read final XML ACK. The device may send log entries (from our WP
	// clear code cave) before the final response, or may go silent entirely.
	finalResp, err := s.readWriteResponse()
	if err != nil {
		if errors.Is(err, ErrNoResponse) {
			// Some devices (BQ268) go silent after accepting the write payload
			// instead of sending a final XML <response value="ACK"/>. All
			// sector data was transferred; the device just didn't confirm in
			// writing. Treat as success — the caller's read-back will verify.
			log.Printf("note: %d sectors written at LBA %d; device sent no final XML acknowledgment (transfer complete, unconfirmed)", numSectors, startSector)
			return sha, nil
		}
		return nil, fmt.Errorf("write sectors [%d+%d]: final ACK: %w", startSector, numSectors, err)
	}
	if !finalResp.ACK {
		return nil, fmt.Errorf("write sectors [%d+%d]: final NAK: %v", startSector, numSectors, finalResp.Logs)
	}

	return sha, nil
}

// GetSHA256 asks the device to compute the SHA256 of a sector range.
// Returns ("", nil) if the device NAKs (not supported), with a warning logged.
// The response timeout scales with partition size (~1 s per MB, min 10 s).
func (s *Session) GetSHA256(startSector, numSectors uint64) (string, error) {
	sizeBytes := numSectors * 512
	timeout := time.Duration(sizeBytes/(1<<20)+1)*time.Second + 10*time.Second
	if timeout < device.DefaultTimeout {
		timeout = device.DefaultTimeout
	}
	resp, err := s.cmdTimeout(SHA256Cmd(startSector, numSectors), timeout)
	if err != nil {
		return "", fmt.Errorf("getsha256digest [%d+%d]: %w", startSector, numSectors, err)
	}
	if !resp.ACK {
		// Device doesn't support it — caller should log a warning.
		return "", nil
	}
	hex, ok := FindSHA256InLogs(resp.Logs)
	if !ok {
		return "", fmt.Errorf("getsha256digest [%d+%d]: ACK but no digest in logs: %v",
			startSector, numSectors, resp.Logs)
	}
	return hex, nil
}

// GetStorageInfo queries eMMC storage information from the device.
// Returns the log lines containing the storage info fields.
func (s *Session) GetStorageInfo() ([]string, error) {
	resp, err := s.cmd(StorageInfoCmd())
	if err != nil {
		return nil, fmt.Errorf("getstorageinfo: %w", err)
	}
	if !resp.ACK {
		return nil, fmt.Errorf("getstorageinfo NAK: %v", resp.Logs)
	}
	return resp.Logs, nil
}

// Reset sends a power-reset command.
func (s *Session) Reset() error {
	// Best-effort: the device may not respond after reset.
	_ = s.dev.Write(ResetCmd(), device.DefaultTimeout)
	return nil
}

// cmd sends an XML command and reads the response using DefaultTimeout.
func (s *Session) cmd(xmlBytes []byte) (*Response, error) {
	return s.cmdTimeout(xmlBytes, device.DefaultTimeout)
}

// cmdTimeout sends an XML command and reads the response with the given timeout.
func (s *Session) cmdTimeout(xmlBytes []byte, timeout time.Duration) (*Response, error) {
	if s.dev.Verbose {
		fmt.Printf("[firehose] >> %s\n", xmlBytes)
	}
	if err := s.dev.Write(xmlBytes, device.DefaultTimeout); err != nil {
		return nil, fmt.Errorf("send XML command: %w", err)
	}
	return s.readResponseTimeout(timeout)
}

// readResponse reads from bulk IN until a <response> element is found,
// using DefaultTimeout.
func (s *Session) readResponse() (*Response, error) {
	return s.readResponseTimeout(device.DefaultTimeout)
}

// readResponseTimeout reads from bulk IN until a <response> element is found,
// using the given timeout as both the overall deadline and per-read timeout.
func (s *Session) readResponseTimeout(timeout time.Duration) (*Response, error) {
	var buf bytes.Buffer
	rbuf := make([]byte, 65536)

	deadline := time.Now().Add(timeout)
	for !containsResponse(buf.Bytes()) {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("firehose response timeout after %v (received %d bytes)", timeout, buf.Len())
		}
		n, err := s.dev.ReadSome(rbuf, timeout)
		if err != nil {
			if buf.Len() == 0 {
				// Device sent nothing at all — caller may treat this as expected silence.
				return nil, fmt.Errorf("read response: %w: %w", ErrNoResponse, err)
			}
			return nil, fmt.Errorf("read response after %d bytes: %w", buf.Len(), err)
		}
		buf.Write(rbuf[:n])
		if buf.Len() > 1<<20 {
			return nil, fmt.Errorf("response buffer overflow (%d bytes)", buf.Len())
		}
	}

	resp, err := ParseResponse(buf.Bytes())
	if err != nil {
		return nil, err
	}
	if s.dev.Verbose {
		ack := "NAK"
		if resp.ACK {
			ack = "ACK"
		}
		fmt.Printf("[firehose] << %s logs=%v\n", ack, resp.Logs)
	} else if s.dev.ShowLogs && len(resp.Logs) > 0 {
		for _, l := range resp.Logs {
			fmt.Printf("[log] %s\n", l)
		}
	}
	return resp, nil
}

// readWriteResponse reads the final response after a write, tolerating
// log-only XML fragments that arrive before the response (or before silence).
// If the device sends logs but no <response>, the logs are printed and the
// error is reported as ErrNoResponse so the caller can handle it gracefully.
func (s *Session) readWriteResponse() (*Response, error) {
	var buf bytes.Buffer
	rbuf := make([]byte, 65536)

	timeout := device.DefaultTimeout
	var readErr error
	for !containsResponse(buf.Bytes()) {
		n, err := s.dev.ReadSome(rbuf, timeout)
		if err != nil {
			readErr = err
			break
		}
		buf.Write(rbuf[:n])
		if buf.Len() > 1<<20 {
			return nil, fmt.Errorf("response buffer overflow (%d bytes)", buf.Len())
		}
	}

	data := buf.Bytes()

	// Print any log entries we received, even if there's no <response>.
	if len(data) > 0 {
		if resp, err := ParseResponse(data); err == nil {
			if s.dev.Verbose {
				ack := "NAK"
				if resp.ACK {
					ack = "ACK"
				}
				fmt.Printf("[firehose] << %s logs=%v\n", ack, resp.Logs)
			} else if s.dev.ShowLogs && len(resp.Logs) > 0 {
				for _, l := range resp.Logs {
					fmt.Printf("[log] %s\n", l)
				}
			}
			return resp, nil
		}
		// Got some XML but no <response> — extract and show any logs.
		if logs := extractLogs(data); len(logs) > 0 {
			if s.dev.Verbose || s.dev.ShowLogs {
				for _, l := range logs {
					fmt.Printf("[log] %s\n", l)
				}
			}
		}
	}

	if buf.Len() > 0 && readErr != nil {
		return nil, fmt.Errorf("read write response after %d bytes: %w", buf.Len(), readErr)
	}
	if readErr != nil {
		return nil, fmt.Errorf("read write response: %w: %w", ErrNoResponse, readErr)
	}
	return nil, fmt.Errorf("read write response: %w", ErrNoResponse)
}

// countingReader wraps an io.Reader and calls progress on each read.
type countingReader struct {
	r        io.Reader
	total    uint64
	done     uint64
	callback func(done, total uint64)
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	cr.done += uint64(n)
	if cr.callback != nil {
		cr.callback(cr.done, cr.total)
	}
	return n, err
}

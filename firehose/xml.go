package firehose

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// xmlCmd wraps a command element in the standard Firehose XML envelope.
func xmlCmd(inner string) []byte {
	s := `<?xml version="1.0" ?><data>` + inner + "\n</data>"
	return []byte(s)
}

// ConfigureCmd builds the configure XML command.
func ConfigureCmd(maxPayloadToTarget int) []byte {
	return xmlCmd(fmt.Sprintf(
		`<configure MemoryName="eMMC" Verbose="0" AlwaysValidate="0"`+
			` MaxDigestTableSizeInBytes="2048"`+
			` MaxPayloadSizeToTargetInBytes="%d"`+
			` ZLPAwareHost="1" SkipStorageInit="0" SkipWrite="0" />`,
		maxPayloadToTarget,
	))
}

// ReadCmd builds a read XML command.
func ReadCmd(startSector, numSectors uint64) []byte {
	return xmlCmd(fmt.Sprintf(
		`<read SECTOR_SIZE_IN_BYTES="512" num_partition_sectors="%d"`+
			` physical_partition_number="0" start_sector="%d" />`,
		numSectors, startSector,
	))
}

// ProgramCmd builds a program (write) XML command.
func ProgramCmd(startSector, numSectors uint64) []byte {
	return xmlCmd(fmt.Sprintf(
		`<program SECTOR_SIZE_IN_BYTES="512" num_partition_sectors="%d"`+
			` physical_partition_number="0" start_sector="%d" />`,
		numSectors, startSector,
	))
}

// SHA256Cmd builds a getsha256digest XML command.
func SHA256Cmd(startSector, numSectors uint64) []byte {
	return xmlCmd(fmt.Sprintf(
		`<getsha256digest SECTOR_SIZE_IN_BYTES="512" num_partition_sectors="%d"`+
			` physical_partition_number="0" start_sector="%d" />`,
		numSectors, startSector,
	))
}

// StorageInfoCmd builds a getstorageinfo XML command.
func StorageInfoCmd() []byte {
	return xmlCmd(`<getstorageinfo physical_partition_number="0" />`)
}

// ResetCmd builds a power-reset XML command.
func ResetCmd() []byte {
	return xmlCmd(`<power value="reset" />`)
}

// --- Response parsing ---

// xmlData is the top-level XML structure for responses.
type xmlData struct {
	Responses []xmlResponse `xml:"response"`
	Logs      []xmlLog      `xml:"log"`
}

type xmlResponse struct {
	Value                        string `xml:"value,attr"`
	MaxPayloadSizeToTargetInBytes string `xml:"MaxPayloadSizeToTargetInBytes,attr"`
	MaxPayloadSizeFromTargetInBytes string `xml:"MaxPayloadSizeFromTargetInBytes,attr"`
	MaxXMLSizeInBytes             string `xml:"MaxXMLSizeInBytes,attr"`
	MemoryName                   string `xml:"MemoryName,attr"`
	TargetName                   string `xml:"TargetName,attr"`
}

type xmlLog struct {
	Value string `xml:"value,attr"`
}

// Response holds the parsed result of a Firehose XML response.
type Response struct {
	ACK        bool
	Logs       []string
	Attrs      map[string]string
}

// ParseResponse parses a Firehose XML response buffer.
// It tolerates multiple XML documents concatenated in a single buffer,
// as well as leading/trailing whitespace.
func ParseResponse(data []byte) (*Response, error) {
	// The device often sends multiple XML fragments; we just need the <response>.
	// Wrap in a root element to handle multi-document responses.
	wrapped := []byte("<root>" + string(data) + "</root>")

	type root struct {
		Responses []xmlResponse `xml:"data>response"`
		Logs      []xmlLog      `xml:"data>log"`
	}
	var r root
	if err := xml.Unmarshal(wrapped, &r); err != nil {
		return nil, fmt.Errorf("parse firehose XML: %w\nraw: %q", err, data)
	}

	if len(r.Responses) == 0 {
		return nil, fmt.Errorf("no <response> element in: %q", data)
	}
	resp := r.Responses[len(r.Responses)-1] // use last response

	var logs []string
	for _, l := range r.Logs {
		logs = append(logs, l.Value)
	}

	attrs := map[string]string{
		"MaxPayloadSizeToTargetInBytes":   resp.MaxPayloadSizeToTargetInBytes,
		"MaxPayloadSizeFromTargetInBytes": resp.MaxPayloadSizeFromTargetInBytes,
		"MaxXMLSizeInBytes":               resp.MaxXMLSizeInBytes,
		"MemoryName":                      resp.MemoryName,
		"TargetName":                      resp.TargetName,
	}

	return &Response{
		ACK:   strings.EqualFold(resp.Value, "ACK"),
		Logs:  logs,
		Attrs: attrs,
	}, nil
}

// FindSHA256InLogs searches log entries for a digest of the form "Digest <hex>".
func FindSHA256InLogs(logs []string) (string, bool) {
	for _, l := range logs {
		if strings.HasPrefix(l, "Digest ") {
			hex := strings.TrimPrefix(l, "Digest ")
			hex = strings.TrimSpace(hex)
			return strings.ToLower(hex), true
		}
	}
	return "", false
}

// containsResponse returns true if b contains a <response element.
func containsResponse(b []byte) bool {
	return bytes.Contains(b, []byte("<response"))
}

// extractLogs extracts log values from XML data that may not contain a
// <response> element. Used to show diagnostic logs from the device even
// when the final ACK is missing.
func extractLogs(data []byte) []string {
	wrapped := []byte("<root>" + string(data) + "</root>")
	type root struct {
		Logs []xmlLog `xml:"data>log"`
	}
	var r root
	if err := xml.Unmarshal(wrapped, &r); err != nil {
		return nil
	}
	var logs []string
	for _, l := range r.Logs {
		logs = append(logs, l.Value)
	}
	return logs
}

// Package sahara implements the Qualcomm Sahara binary protocol for loader upload.
// All integers are little-endian uint32 unless noted.
package sahara

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// Command IDs.
const (
	CmdHelloReq   = 0x01
	CmdHelloRsp   = 0x02
	CmdReadData   = 0x03
	CmdEndXfer    = 0x04
	CmdDoneReq    = 0x05
	CmdDoneRsp    = 0x06
	CmdReadData64 = 0x12
)

// Mode values in HELLO_REQ.
const (
	ModeImageTxPending = 0x00
	ModeImageTxComplete = 0x01
	ModeMemoryDebug    = 0x02
	ModeCommand        = 0x03
)

// hdr is the common 8-byte packet header.
type hdr struct {
	Cmd uint32
	Len uint32
}

// HelloReq is the HELLO_REQ packet sent by the device (48 bytes).
type HelloReq struct {
	Cmd              uint32
	Len              uint32
	Version          uint32
	VersionSupported uint32
	CmdPacketLength  uint32
	Mode             uint32
	Reserved         [6]uint32
}

// HelloRsp is the HELLO_RSP packet sent by the host (48 bytes).
type HelloRsp struct {
	Cmd             uint32
	Len             uint32
	Version         uint32
	VersionMin      uint32
	CmdPacketLength uint32
	Mode            uint32
	Reserved        [6]uint32
}

// ReadData is the READ_DATA packet sent by the device (20 bytes).
type ReadData struct {
	Cmd        uint32
	Len        uint32
	ImageID    uint32
	DataOffset uint32
	DataLen    uint32
}

// ReadData64 is the READ_DATA_64 packet sent by the device (32 bytes).
type ReadData64 struct {
	Cmd        uint32
	Len        uint32
	ImageID    uint64
	DataOffset uint64
	DataLen    uint64
}

// EndTransfer is the END_TRANSFER packet sent by the device (16 bytes).
type EndTransfer struct {
	Cmd     uint32
	Len     uint32
	ImageID uint32
	Status  uint32
}

// DoneReq is the DONE_REQ packet sent by the host (8 bytes).
type DoneReq struct {
	Cmd uint32
	Len uint32
}

// DoneRsp is the DONE_RSP packet sent by the device (8 bytes).
type DoneRsp struct {
	Cmd uint32
	Len uint32
}

func marshalLE(v any) []byte {
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
		panic(fmt.Sprintf("sahara marshal: %v", err))
	}
	return buf.Bytes()
}

func unmarshalLE(data []byte, v any) error {
	return binary.Read(bytes.NewReader(data), binary.LittleEndian, v)
}

// MakeHelloRsp builds a HELLO_RSP echoing values from a HELLO_REQ.
func MakeHelloRsp(req *HelloReq) []byte {
	rsp := HelloRsp{
		Cmd:             CmdHelloRsp,
		Len:             0x30,
		Version:         req.Version,
		VersionMin:      1,
		CmdPacketLength: req.CmdPacketLength,
		Mode:            ModeImageTxPending,
	}
	return marshalLE(&rsp)
}

// MakeDoneReq builds a DONE_REQ packet.
func MakeDoneReq() []byte {
	return marshalLE(&DoneReq{Cmd: CmdDoneReq, Len: 0x08})
}

// ParseHdr decodes the 8-byte common header.
func ParseHdr(b []byte) (hdr, error) {
	var h hdr
	if err := unmarshalLE(b, &h); err != nil {
		return h, fmt.Errorf("parse header: %w", err)
	}
	return h, nil
}

// ParseHelloReq decodes a HELLO_REQ from a 48-byte buffer.
func ParseHelloReq(b []byte) (*HelloReq, error) {
	var p HelloReq
	if err := unmarshalLE(b, &p); err != nil {
		return nil, fmt.Errorf("parse HELLO_REQ: %w", err)
	}
	if p.Cmd != CmdHelloReq {
		return nil, fmt.Errorf("expected HELLO_REQ (0x%02x), got 0x%02x", CmdHelloReq, p.Cmd)
	}
	return &p, nil
}

// ParseReadData decodes a READ_DATA from the remaining 12 bytes after the header.
func ParseReadData(hdrBytes, rest []byte) (*ReadData, error) {
	b := append(hdrBytes, rest...)
	var p ReadData
	if err := unmarshalLE(b, &p); err != nil {
		return nil, fmt.Errorf("parse READ_DATA: %w", err)
	}
	return &p, nil
}

// ParseReadData64 decodes a READ_DATA_64 from the remaining 24 bytes after the header.
func ParseReadData64(hdrBytes, rest []byte) (*ReadData64, error) {
	b := append(hdrBytes, rest...)
	var p ReadData64
	if err := unmarshalLE(b, &p); err != nil {
		return nil, fmt.Errorf("parse READ_DATA_64: %w", err)
	}
	return &p, nil
}

// ParseEndTransfer decodes an END_TRANSFER from the remaining 8 bytes after the header.
func ParseEndTransfer(hdrBytes, rest []byte) (*EndTransfer, error) {
	b := append(hdrBytes, rest...)
	var p EndTransfer
	if err := unmarshalLE(b, &p); err != nil {
		return nil, fmt.Errorf("parse END_TRANSFER: %w", err)
	}
	return &p, nil
}

// ParseDoneRsp decodes a DONE_RSP from an 8-byte buffer.
func ParseDoneRsp(b []byte) (*DoneRsp, error) {
	var p DoneRsp
	if err := unmarshalLE(b, &p); err != nil {
		return nil, fmt.Errorf("parse DONE_RSP: %w", err)
	}
	if p.Cmd != CmdDoneRsp {
		return nil, fmt.Errorf("expected DONE_RSP (0x%02x), got 0x%02x", CmdDoneRsp, p.Cmd)
	}
	return &p, nil
}

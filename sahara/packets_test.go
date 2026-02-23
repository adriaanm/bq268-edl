package sahara

import (
	"encoding/binary"
	"testing"
)

func makeHelloReqBytes(version, mode uint32) []byte {
	p := HelloReq{
		Cmd:             CmdHelloReq,
		Len:             0x30,
		Version:         version,
		VersionSupported: 1,
		CmdPacketLength: 0,
		Mode:            mode,
	}
	return marshalLE(&p)
}

func TestParseHelloReq(t *testing.T) {
	b := makeHelloReqBytes(2, ModeImageTxPending)
	got, err := ParseHelloReq(b)
	if err != nil {
		t.Fatalf("ParseHelloReq: %v", err)
	}
	if got.Version != 2 {
		t.Errorf("Version: got %d, want 2", got.Version)
	}
	if got.Mode != ModeImageTxPending {
		t.Errorf("Mode: got %d, want %d", got.Mode, ModeImageTxPending)
	}
}

func TestMakeHelloRsp(t *testing.T) {
	req := &HelloReq{Version: 2, CmdPacketLength: 20, Mode: ModeImageTxPending}
	b := MakeHelloRsp(req)
	if len(b) != 48 {
		t.Fatalf("HelloRsp len: got %d, want 48", len(b))
	}
	cmd := binary.LittleEndian.Uint32(b[0:4])
	if cmd != CmdHelloRsp {
		t.Errorf("Cmd: got 0x%x, want 0x%x", cmd, CmdHelloRsp)
	}
	version := binary.LittleEndian.Uint32(b[8:12])
	if version != 2 {
		t.Errorf("Version: got %d, want 2", version)
	}
	mode := binary.LittleEndian.Uint32(b[20:24])
	if mode != ModeImageTxPending {
		t.Errorf("Mode: got %d, want %d", mode, ModeImageTxPending)
	}
}

func TestMakeDoneReq(t *testing.T) {
	b := MakeDoneReq()
	if len(b) != 8 {
		t.Fatalf("DoneReq len: got %d, want 8", len(b))
	}
	cmd := binary.LittleEndian.Uint32(b[0:4])
	if cmd != CmdDoneReq {
		t.Errorf("Cmd: got 0x%x, want 0x%x", cmd, CmdDoneReq)
	}
}

func TestParseReadData(t *testing.T) {
	rd := ReadData{
		Cmd:        CmdReadData,
		Len:        0x14,
		ImageID:    1,
		DataOffset: 0x1000,
		DataLen:    4096,
	}
	full := marshalLE(&rd)
	got, err := ParseReadData(full[:8], full[8:])
	if err != nil {
		t.Fatalf("ParseReadData: %v", err)
	}
	if got.DataOffset != 0x1000 {
		t.Errorf("DataOffset: got 0x%x, want 0x1000", got.DataOffset)
	}
	if got.DataLen != 4096 {
		t.Errorf("DataLen: got %d, want 4096", got.DataLen)
	}
}

func TestParseReadData64(t *testing.T) {
	rd := ReadData64{
		Cmd:        CmdReadData64,
		Len:        0x20,
		ImageID:    1,
		DataOffset: 0x2000,
		DataLen:    8192,
	}
	full := marshalLE(&rd)
	got, err := ParseReadData64(full[:8], full[8:])
	if err != nil {
		t.Fatalf("ParseReadData64: %v", err)
	}
	if got.DataOffset != 0x2000 {
		t.Errorf("DataOffset: got 0x%x, want 0x2000", got.DataOffset)
	}
	if got.DataLen != 8192 {
		t.Errorf("DataLen: got %d, want 8192", got.DataLen)
	}
}

func TestParseDoneRsp(t *testing.T) {
	b := marshalLE(&DoneRsp{Cmd: CmdDoneRsp, Len: 0x08})
	got, err := ParseDoneRsp(b)
	if err != nil {
		t.Fatalf("ParseDoneRsp: %v", err)
	}
	if got.Cmd != CmdDoneRsp {
		t.Errorf("Cmd: got 0x%x, want 0x%x", got.Cmd, CmdDoneRsp)
	}
}

func TestParseDoneRspWrongCmd(t *testing.T) {
	b := marshalLE(&DoneRsp{Cmd: 0xFF, Len: 0x08})
	_, err := ParseDoneRsp(b)
	if err == nil {
		t.Fatal("expected error for wrong cmd, got nil")
	}
}

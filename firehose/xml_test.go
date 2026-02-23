package firehose

import (
	"strings"
	"testing"
)

func TestConfigureCmd(t *testing.T) {
	b := ConfigureCmd(1048576)
	s := string(b)
	if !strings.Contains(s, `MaxPayloadSizeToTargetInBytes="1048576"`) {
		t.Errorf("missing MaxPayloadSizeToTargetInBytes: %s", s)
	}
	if !strings.Contains(s, `MemoryName="eMMC"`) {
		t.Errorf("missing MemoryName: %s", s)
	}
}

func TestReadCmd(t *testing.T) {
	b := ReadCmd(131072, 65536)
	s := string(b)
	if !strings.Contains(s, `start_sector="131072"`) {
		t.Errorf("missing start_sector: %s", s)
	}
	if !strings.Contains(s, `num_partition_sectors="65536"`) {
		t.Errorf("missing num_partition_sectors: %s", s)
	}
}

func TestParseResponseACK(t *testing.T) {
	raw := `<?xml version="1.0" ?><data><response value="ACK" MaxPayloadSizeToTargetInBytes="1048576" MaxPayloadSizeFromTargetInBytes="8192" MaxXMLSizeInBytes="4096" MemoryName="eMMC" TargetName="MSM8909" /></data>`
	resp, err := ParseResponse([]byte(raw))
	if err != nil {
		t.Fatalf("ParseResponse: %v", err)
	}
	if !resp.ACK {
		t.Error("expected ACK=true")
	}
	if resp.Attrs["MaxPayloadSizeToTargetInBytes"] != "1048576" {
		t.Errorf("MaxPayloadSizeToTargetInBytes: got %q", resp.Attrs["MaxPayloadSizeToTargetInBytes"])
	}
}

func TestParseResponseNAK(t *testing.T) {
	raw := `<?xml version="1.0" ?><data><log value="Error: not supported" /><response value="NAK" /></data>`
	resp, err := ParseResponse([]byte(raw))
	if err != nil {
		t.Fatalf("ParseResponse: %v", err)
	}
	if resp.ACK {
		t.Error("expected ACK=false for NAK response")
	}
	if len(resp.Logs) == 0 {
		t.Error("expected log entries")
	}
	if resp.Logs[0] != "Error: not supported" {
		t.Errorf("log: got %q", resp.Logs[0])
	}
}

func TestFindSHA256InLogs(t *testing.T) {
	logs := []string{"Digest abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"}
	hex, ok := FindSHA256InLogs(logs)
	if !ok {
		t.Fatal("expected digest found")
	}
	if hex != "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789" {
		t.Errorf("hex: got %q", hex)
	}
}

func TestFindSHA256NotFound(t *testing.T) {
	_, ok := FindSHA256InLogs([]string{"no digest here"})
	if ok {
		t.Error("expected not found")
	}
}

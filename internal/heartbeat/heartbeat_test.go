package heartbeat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteCreatesHeartbeatJSON(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecord("v0.1.0", "127.0.0.1:6262", true)
	path, err := Write(dir, rec)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if path != filepath.Join(dir, FileName) {
		t.Fatalf("path = %s, want %s", path, filepath.Join(dir, FileName))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("heartbeat.json is not valid JSON: %v", err)
	}
	for _, k := range []string{"ts", "unix", "pid", "version", "gateway_ok", "listen"} {
		if _, ok := obj[k]; !ok {
			t.Fatalf("heartbeat.json missing key %q: %s", k, raw)
		}
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.Version != "v0.1.0" || got.Listen != "127.0.0.1:6262" || !got.GatewayOK || got.PID <= 0 {
		t.Fatalf("record round-trip mismatch: %+v", got)
	}
	if _, err := time.Parse(time.RFC3339Nano, got.TS); err != nil {
		t.Fatalf("ts not RFC3339Nano: %q (%v)", got.TS, err)
	}
	if got.Unix <= 0 {
		t.Fatalf("unix = %d, want > 0", got.Unix)
	}
}

func TestWriteOverwritesAndNoTempLeft(t *testing.T) {
	dir := t.TempDir()
	first := Record{TS: "2026-01-01T00:00:00Z", Unix: 1767225600, PID: 1, Version: "old", GatewayOK: false, Listen: "127.0.0.1:1"}
	if _, err := Write(dir, first); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	second := Record{TS: "2026-01-01T00:05:00Z", Unix: 1767225900, PID: 2, Version: "new", GatewayOK: true, Listen: "127.0.0.1:2"}
	if _, err := Write(dir, second); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.Version != "new" || !got.GatewayOK || got.Unix != 1767225900 {
		t.Fatalf("overwrite failed: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+".tmp")); err == nil {
		t.Fatal("temporary heartbeat file left behind")
	}
}

func TestWriteEmptyDirRejected(t *testing.T) {
	if _, err := Write("", Record{}); err == nil {
		t.Fatal("expected error for empty data dir")
	}
}

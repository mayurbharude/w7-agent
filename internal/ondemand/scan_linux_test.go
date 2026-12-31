//go:build linux

package ondemand

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScanResultReturnsGzipInOffsetChunks(t *testing.T) {
	want := make([]byte, scanChunkBytes+73)
	if _, err := rand.Read(want); err != nil {
		t.Fatalf("generate test result: %v", err)
	}
	releaseScan := make(chan struct{})
	manager := newScanManagerWithRunner(t.TempDir(), func(_ context.Context, path string) error {
		<-releaseScan
		file, err := os.Create(path)
		if err != nil {
			return err
		}
		writer := gzip.NewWriter(file)
		if _, err := writer.Write(want); err != nil {
			_ = file.Close()
			return err
		}
		if err := writer.Close(); err != nil {
			_ = file.Close()
			return err
		}
		return file.Close()
	})
	defer manager.close()

	startedValue, err := manager.start(context.Background(), nil)
	if err != nil {
		t.Fatalf("start scan: %v", err)
	}
	started := startedValue.(scanSnapshot)
	if started.ScanID == "" || started.State != "running" {
		t.Fatalf("start response = %#v, want scan ID and running state", started)
	}
	if _, err := manager.start(context.Background(), nil); err == nil || err.Error() != "busy" {
		t.Fatalf("second scan error = %v, want busy", err)
	}
	close(releaseScan)
	waitForScanCompletion(t, manager)

	var compressed []byte
	offset := int64(0)
	for {
		value, err := manager.result(context.Background(), mustJSON(t, map[string]any{
			"scan_id": started.ScanID,
			"offset":  offset,
		}))
		if err != nil {
			t.Fatalf("read scan chunk at %d: %v", offset, err)
		}
		chunk, ok := value.(scanChunk)
		if !ok {
			t.Fatalf("scan result type = %T, want scanChunk", value)
		}
		decoded, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil {
			t.Fatalf("decode chunk: %v", err)
		}
		if len(decoded) > scanChunkBytes {
			t.Fatalf("chunk has %d bytes, max is %d", len(decoded), scanChunkBytes)
		}
		compressed = append(compressed, decoded...)
		if chunk.ScanID != started.ScanID {
			t.Fatalf("chunk scan ID = %q, want %q", chunk.ScanID, started.ScanID)
		}
		if chunk.Done {
			break
		}
		if chunk.NextOffset <= offset {
			t.Fatalf("next offset %d did not advance from %d", chunk.NextOffset, offset)
		}
		offset = chunk.NextOffset
	}

	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("open concatenated gzip result: %v", err)
	}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read decompressed result: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close gzip reader: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("decompressed result length = %d, want %d", len(got), len(want))
	}
}

func TestScanResultRejectsInvalidOffsets(t *testing.T) {
	manager := newScanManagerWithRunner(t.TempDir(), func(_ context.Context, path string) error {
		return os.WriteFile(path, []byte("result"), 0o600)
	})
	defer manager.close()
	manager.state = &scanState{
		scanSnapshot: scanSnapshot{ScanID: "current", State: "done"},
		path:         filepath.Join(t.TempDir(), "result"),
	}
	if err := os.WriteFile(manager.state.path, []byte("result"), 0o600); err != nil {
		t.Fatalf("write test result: %v", err)
	}
	for _, args := range [][]byte{
		nil,
		[]byte(`{}`),
		[]byte(`{"scan_id":"current"}`),
		[]byte(`{"scan_id":"current","offset":-1}`),
		[]byte(`{"scan_id":"current","offset":7}`),
	} {
		if _, err := manager.result(context.Background(), args); err == nil {
			t.Fatalf("result(%s) succeeded, want invalid offset", args)
		}
	}
	_, err := manager.result(context.Background(), mustJSON(t, map[string]any{"scan_id": "wrong", "offset": 0}))
	if err == nil || err.Error() != "scan_id_mismatch" {
		t.Fatalf("wrong scan ID error = %v, want scan_id_mismatch", err)
	}
}

func TestScanResultRejectsReplacedScanID(t *testing.T) {
	manager := newScanManagerWithRunner(t.TempDir(), func(_ context.Context, path string) error {
		return os.WriteFile(path, []byte("compressed-result"), 0o600)
	})
	defer manager.close()

	firstValue, err := manager.start(context.Background(), nil)
	if err != nil {
		t.Fatalf("start first scan: %v", err)
	}
	firstID := firstValue.(scanSnapshot).ScanID
	waitForScanCompletion(t, manager)

	secondValue, err := manager.start(context.Background(), nil)
	if err != nil {
		t.Fatalf("start replacement scan: %v", err)
	}
	secondID := secondValue.(scanSnapshot).ScanID
	if secondID == firstID {
		t.Fatal("replacement scan reused the previous scan ID")
	}
	waitForScanCompletion(t, manager)

	_, err = manager.result(context.Background(), mustJSON(t, map[string]any{"scan_id": firstID, "offset": 0}))
	if err == nil || err.Error() != "scan_id_mismatch" {
		t.Fatalf("replaced scan ID error = %v, want scan_id_mismatch", err)
	}
}

func waitForScanCompletion(t *testing.T, manager *scanManager) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		value, err := manager.status(context.Background(), nil)
		if err != nil {
			t.Fatalf("scan status: %v", err)
		}
		status := value.(scanSnapshot)
		if status.State == "done" {
			return
		}
		if status.State == "failed" {
			t.Fatalf("scan failed: %s", status.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("scan did not complete before test deadline")
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal test request: %v", err)
	}
	return data
}

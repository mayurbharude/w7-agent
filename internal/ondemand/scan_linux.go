//go:build linux

package ondemand

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	scanTimeout    = 15 * time.Minute
	scanChunkBytes = 512 * 1024
)

type scanState struct {
	scanSnapshot
	path   string
	cancel context.CancelFunc
	done   chan struct{}
}

type scanManager struct {
	mu            sync.Mutex
	dir           string
	state         *scanState
	runner        func(context.Context, string) error
	supportedFunc func() bool
}

func newScanManager() *scanManager {
	dir := strings.TrimSpace(os.Getenv("STATE_DIRECTORY"))
	if dir == "" {
		dir = os.TempDir()
	}
	manager := newScanManagerWithRunner(dir, runTrivyScan)
	manager.supportedFunc = func() bool { return !dockerContainer() }
	return manager
}

func newScanManagerWithRunner(dir string, runner func(context.Context, string) error) *scanManager {
	return &scanManager{
		dir:           dir,
		runner:        runner,
		supportedFunc: func() bool { return true },
	}
}

func (m *scanManager) supported() bool {
	return m.supportedFunc()
}

func (m *scanManager) start(parent context.Context, _ []byte) (any, error) {
	if !m.supported() {
		return scanSnapshot{State: "unsupported"}, nil
	}

	scanID, err := newScanID()
	if err != nil {
		return nil, fmt.Errorf("generate_scan_id: %w", err)
	}
	m.mu.Lock()
	if m.state != nil && m.state.State == "running" {
		m.mu.Unlock()
		return nil, errors.New("busy")
	}
	if m.state != nil && m.state.path != "" {
		_ = os.Remove(m.state.path)
	}

	ctx, cancel := context.WithTimeout(parent, scanTimeout)
	startedAt := time.Now().UTC()
	state := &scanState{
		scanSnapshot: scanSnapshot{ScanID: scanID, State: "running", StartedAt: &startedAt},
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	started := state.scanSnapshot
	m.state = state
	m.mu.Unlock()

	go m.run(ctx, state)
	return started, nil
}

func (m *scanManager) run(ctx context.Context, state *scanState) {
	defer close(state.done)

	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		m.finish(state, "", fmt.Errorf("scan_result_storage_failed: %w", err))
		return
	}
	file, err := os.CreateTemp(m.dir, "w7-scan-*.json.gz")
	if err != nil {
		m.finish(state, "", fmt.Errorf("scan_result_storage_failed: %w", err))
		return
	}
	resultPath := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(resultPath)
		m.finish(state, "", fmt.Errorf("scan_result_storage_failed: %w", err))
		return
	}
	if err := m.runner(ctx, resultPath); err != nil {
		_ = os.Remove(resultPath)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = errors.New("timeout")
		} else if errors.Is(ctx.Err(), context.Canceled) {
			err = errors.New("canceled")
		} else {
			err = fmt.Errorf("scan_failed: %w", err)
		}
		m.finish(state, "", err)
		return
	}
	m.finish(state, resultPath, nil)
}

func (m *scanManager) finish(state *scanState, path string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != state {
		if path != "" {
			_ = os.Remove(path)
		}
		return
	}
	finishedAt := time.Now().UTC()
	state.FinishedAt = &finishedAt
	state.cancel()
	if err != nil {
		state.State = "failed"
		state.Error = err.Error()
		return
	}
	state.State = "done"
	state.path = path
}

func (m *scanManager) status(_ context.Context, _ []byte) (any, error) {
	if !m.supported() {
		return scanSnapshot{State: "unsupported"}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil {
		return scanSnapshot{State: "idle"}, nil
	}
	return m.state.scanSnapshot, nil
}

func (m *scanManager) result(_ context.Context, args []byte) (any, error) {
	if !m.supported() {
		return nil, errors.New("unsupported")
	}
	var request struct {
		ScanID string `json:"scan_id"`
		Offset *int64 `json:"offset"`
	}
	if err := json.Unmarshal(args, &request); err != nil || strings.TrimSpace(request.ScanID) == "" || request.Offset == nil || *request.Offset < 0 {
		return nil, errors.New("invalid_request")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil || m.state.ScanID != request.ScanID {
		return nil, errors.New("scan_id_mismatch")
	}
	if m.state.State != "done" || m.state.path == "" {
		return nil, errors.New("not_ready")
	}

	file, err := os.Open(m.state.path)
	if err != nil {
		return nil, fmt.Errorf("scan_result_unavailable: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("scan_result_unavailable: %w", err)
	}
	offset := *request.Offset
	if offset > info.Size() {
		return nil, errors.New("invalid_offset")
	}
	length := info.Size() - offset
	if length > scanChunkBytes {
		length = scanChunkBytes
	}
	chunk := make([]byte, length)
	n, err := file.ReadAt(chunk, offset)
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("read_scan_result: %w", err)
	}
	chunk = chunk[:n]
	nextOffset := offset + int64(n)
	return scanChunk{
		ScanID:     request.ScanID,
		Data:       base64.StdEncoding.EncodeToString(chunk),
		NextOffset: nextOffset,
		Done:       nextOffset == info.Size(),
	}, nil
}

func newScanID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func (m *scanManager) close() {
	m.mu.Lock()
	state := m.state
	if state != nil && state.cancel != nil {
		state.cancel()
	}
	m.mu.Unlock()
	if state == nil {
		return
	}
	if state.done != nil {
		<-state.done
	}
	m.mu.Lock()
	if m.state == state {
		if state.path != "" {
			_ = os.Remove(state.path)
		}
		m.state = nil
	}
	m.mu.Unlock()
}

func dockerContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	data, err := os.ReadFile("/proc/1/cgroup")
	if err == nil && strings.Contains(strings.ToLower(string(data)), "docker") {
		return true
	}
	return false
}

func runTrivyScan(ctx context.Context, resultPath string) error {
	trivyPath, err := exec.LookPath("trivy")
	if err != nil {
		return errors.New("trivy_unavailable")
	}
	nicePath, err := exec.LookPath("nice")
	if err != nil {
		return errors.New("priority_unavailable")
	}
	file, err := os.Create(resultPath)
	if err != nil {
		return fmt.Errorf("create_scan_result: %w", err)
	}
	gzipWriter := gzip.NewWriter(file)
	cmd := exec.CommandContext(ctx, nicePath, "-n", "19", trivyPath,
		"rootfs", "--scanners", "vuln", "--format", "json",
		"--skip-dirs", "/proc,/sys,/dev", "/")
	cmd.Stdout = gzipWriter
	cmd.Stderr = io.Discard
	runErr := cmd.Run()
	gzipErr := gzipWriter.Close()
	syncErr := file.Sync()
	closeErr := file.Close()
	if runErr != nil {
		return fmt.Errorf("trivy: %w", runErr)
	}
	if gzipErr != nil {
		return fmt.Errorf("compress_scan_result: %w", gzipErr)
	}
	if syncErr != nil {
		return fmt.Errorf("sync_scan_result: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close_scan_result: %w", closeErr)
	}
	return nil
}

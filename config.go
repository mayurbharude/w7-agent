package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const configFileName = "config.json"

type AgentConfig struct {
	Server  string `json:"server"`
	AgentID string `json:"agent_id"`
	Secret  string `json:"secret"`
}

func configPath(dir string) string {
	return filepath.Join(dir, configFileName)
}

func loadConfig(dir string) (*AgentConfig, error) {
	data, err := os.ReadFile(configPath(dir))
	if err != nil {
		return nil, err
	}
	var cfg AgentConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid config file: %w", err)
	}
	cfg.Server = strings.TrimRight(strings.TrimSpace(cfg.Server), "/")
	cfg.AgentID = strings.TrimSpace(cfg.AgentID)
	cfg.Secret = strings.TrimSpace(cfg.Secret)
	if cfg.Server == "" || cfg.AgentID == "" || cfg.Secret == "" {
		return nil, errors.New("incomplete agent config")
	}
	return &cfg, nil
}

func saveConfig(dir string, cfg *AgentConfig) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := configPath(dir)
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

type enrollRequest struct {
	Token   string `json:"token"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
}

type enrollResponse struct {
	AgentID string `json:"agent_id"`
	Secret  string `json:"secret"`
	Name    string `json:"name"`
	Error   string `json:"error"`
}

func enrollAgent(ctx context.Context, serverURL, token, configDir string) (*AgentConfig, error) {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		return nil, errors.New("server URL is required")
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, errors.New("enrollment token is required")
	}

	payload, err := json.Marshal(enrollRequest{
		Token:   tok,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Version: Version,
	})
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/api/agent/enroll", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("enroll request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("read enroll response: %w", err)
	}

	var parsed enrollResponse
	_ = json.Unmarshal(body, &parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if parsed.Error != "" {
			return nil, fmt.Errorf("enroll failed (%d): %s", resp.StatusCode, parsed.Error)
		}
		return nil, fmt.Errorf("enroll failed with HTTP %d", resp.StatusCode)
	}

	if parsed.AgentID == "" || parsed.Secret == "" {
		return nil, errors.New("enroll response missing agent_id or secret")
	}

	cfg := &AgentConfig{
		Server:  base,
		AgentID: parsed.AgentID,
		Secret:  parsed.Secret,
	}
	if err := saveConfig(configDir, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}


//go:build linux

package ondemand

import (
	"context"
	"fmt"
	"os"
)

const (
	authLogTailLines = 2000
	authLogMaxBytes  = 8 << 20
)

func handleAuthEvents(_ context.Context, _ []byte) (any, error) {
	path := ""
	for _, candidate := range []string{"/var/log/auth.log", "/var/log/secure"} {
		if _, err := os.Stat(candidate); err == nil {
			path = candidate
			break
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("stat %s: %w", candidate, err)
		}
	}
	if path == "" {
		return []AuthEvent{}, nil
	}
	lines, err := readLastLines(path, authLogTailLines, authLogMaxBytes)
	if err != nil {
		return nil, err
	}
	return parseAuthEvents(lines), nil
}

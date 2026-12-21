//go:build linux

package ondemand

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxConnections = 1000

func handleConnections(context.Context, []byte) (any, error) {
	var connections []Connection
	for _, file := range []struct {
		path string
		v6   bool
	}{
		{path: "/proc/net/tcp"},
		{path: "/proc/net/tcp6", v6: true},
	} {
		raw, err := os.ReadFile(file.path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", file.path, err)
		}
		parsed, err := parseProcNetTCP(string(raw), file.v6)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", file.path, err)
		}
		connections = append(connections, parsed...)
		if len(connections) >= maxConnections {
			connections = connections[:maxConnections]
			break
		}
	}

	processes := map[string]processOwner{}
	for _, entry := range connections {
		if _, ok := processes[entry.Inode]; !ok {
			processes[entry.Inode] = processOwner{}
		}
	}
	mapSocketOwners(processes)
	for i := range connections {
		owner := processes[connections[i].Inode]
		connections[i].PID = owner.pid
		connections[i].Process = owner.name
	}
	return connections, nil
}

type processOwner struct {
	pid  int
	name string
}

func mapSocketOwners(owners map[string]processOwner) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, process := range entries {
		pid, err := strconv.Atoi(process.Name())
		if err != nil || pid <= 0 || !process.IsDir() {
			continue
		}
		fdEntries, err := os.ReadDir(filepath.Join("/proc", process.Name(), "fd"))
		if err != nil {
			continue
		}
		for _, fd := range fdEntries {
			target, err := os.Readlink(filepath.Join("/proc", process.Name(), "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			if _, wanted := owners[inode]; !wanted || owners[inode].pid != 0 {
				continue
			}
			nameBytes, err := os.ReadFile(filepath.Join("/proc", process.Name(), "comm"))
			if err != nil {
				continue
			}
			owners[inode] = processOwner{pid: pid, name: strings.TrimSpace(string(nameBytes))}
		}
	}
}

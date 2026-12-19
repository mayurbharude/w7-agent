package main

import (
	"fmt"
	"strconv"
	"strings"
)

const frameMetrics byte = 8

type DiskMountMetric struct {
	Mount      string `json:"mount"`
	TotalBytes uint64 `json:"total_bytes"`
	UsedBytes  uint64 `json:"used_bytes"`
}

type HostMetrics struct {
	Hostname       string            `json:"hostname"`
	UptimeSec      float64           `json:"uptime_sec"`
	CPUPct         float64           `json:"cpu_pct"`
	CPUCores       int               `json:"cpu_cores"`
	LoadAvg        [3]float64        `json:"load_avg"`
	RAMTotalBytes  uint64            `json:"ram_total_bytes"`
	RAMUsedBytes   uint64            `json:"ram_used_bytes"`
	SwapTotalBytes uint64            `json:"swap_total_bytes"`
	SwapUsedBytes  uint64            `json:"swap_used_bytes"`
	OSName         string            `json:"os_name"`
	Disks          []DiskMountMetric `json:"disks"`
}

type cpuSample struct {
	idle  uint64
	total uint64
}

func parseProcStat(raw string) (cpuSample, error) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && fields[0] == "cpu" {
			var total uint64
			var idle uint64
			for i, f := range fields[1:] {
				v, err := strconv.ParseUint(f, 10, 64)
				if err != nil {
					return cpuSample{}, fmt.Errorf("parse /proc/stat field: %w", err)
				}
				total += v
				// idle (index 3) + iowait (index 4)
				if i == 3 || i == 4 {
					idle += v
				}
			}
			return cpuSample{idle: idle, total: total}, nil
		}
	}
	return cpuSample{}, fmt.Errorf("cpu line not found in /proc/stat")
}

func computeCPUPct(prev, curr cpuSample) float64 {
	if curr.total <= prev.total {
		return 0
	}
	totalDelta := curr.total - prev.total
	idleDelta := uint64(0)
	if curr.idle > prev.idle {
		idleDelta = curr.idle - prev.idle
	}
	busy := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	if busy < 0 {
		return 0
	}
	if busy > 100 {
		return 100
	}
	return busy
}

func parseProcLoadavg(raw string) ([3]float64, error) {
	var out [3]float64
	fields := strings.Fields(raw)
	if len(fields) < 3 {
		return out, fmt.Errorf("invalid /proc/loadavg")
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return out, fmt.Errorf("parse loadavg[%d]: %w", i, err)
		}
		out[i] = v
	}
	return out, nil
}

func parseProcMeminfo(raw string) (totalBytes uint64, usedBytes uint64, err error) {
	var totalKB uint64
	var availKB uint64
	var freeKB uint64
	var buffersKB uint64
	var cachedKB uint64
	hasTotal := false
	hasAvail := false

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, pErr := strconv.ParseUint(fields[1], 10, 64)
		if pErr != nil {
			continue
		}
		switch key {
		case "MemTotal":
			totalKB = val
			hasTotal = true
		case "MemAvailable":
			availKB = val
			hasAvail = true
		case "MemFree":
			freeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}

	if !hasTotal {
		return 0, 0, fmt.Errorf("MemTotal missing in /proc/meminfo")
	}
	if !hasAvail {
		availKB = freeKB + buffersKB + cachedKB
	}
	if availKB > totalKB {
		availKB = totalKB
	}
	return totalKB * 1024, (totalKB - availKB) * 1024, nil
}

func parseProcSwapMeminfo(raw string) (totalBytes uint64, usedBytes uint64) {
	var totalKB uint64
	var freeKB uint64
	hasTotal := false
	hasFree := false

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "SwapTotal":
			totalKB = val
			hasTotal = true
		case "SwapFree":
			freeKB = val
			hasFree = true
		}
	}

	if !hasTotal {
		return 0, 0
	}
	totalBytes = totalKB * 1024
	if !hasFree {
		return totalBytes, 0
	}
	if freeKB > totalKB {
		freeKB = totalKB
	}
	return totalBytes, (totalKB - freeKB) * 1024
}

func parseOSReleaseName(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "PRETTY_NAME" {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			if name, err := strconv.Unquote(value); err == nil {
				return name
			}
			return ""
		}
		if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			return value[1 : len(value)-1]
		}
		return value
	}
	return ""
}

func parseProcUptime(raw string) (float64, error) {
	fields := strings.Fields(raw)
	if len(fields) < 1 {
		return 0, fmt.Errorf("invalid /proc/uptime")
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("parse /proc/uptime: %w", err)
	}
	return v, nil
}

func parseProcMounts(raw string) []string {
	var mounts []string
	seen := make(map[string]struct{})
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		dev := fields[0]
		mountPoint := fields[1]
		fsType := fields[2]

		if fsType == "tmpfs" || fsType == "overlay" || fsType == "proc" || fsType == "sysfs" ||
			fsType == "devtmpfs" || fsType == "devpts" || fsType == "cgroup" || fsType == "cgroup2" ||
			fsType == "squashfs" || fsType == "autofs" || fsType == "mqueue" || fsType == "hugetlbfs" ||
			fsType == "debugfs" || fsType == "tracefs" || fsType == "securityfs" || fsType == "pstore" ||
			fsType == "fusectl" || fsType == "configfs" || fsType == "binfmt_misc" || fsType == "nsfs" ||
			fsType == "ramfs" {
			continue
		}
		if !strings.HasPrefix(dev, "/") && !strings.Contains(dev, ":") {
			continue
		}
		if _, ok := seen[mountPoint]; ok {
			continue
		}
		seen[mountPoint] = struct{}{}
		mounts = append(mounts, mountPoint)
	}
	return mounts
}

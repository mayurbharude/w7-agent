//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"syscall"
	"time"
)

func collectHostMetrics(prev *cpuSample) (HostMetrics, cpuSample, error) {
	var m HostMetrics

	hostname, _ := os.Hostname()
	m.Hostname = hostname

	statBytes, err := os.ReadFile("/proc/stat")
	if err != nil {
		return m, cpuSample{}, err
	}
	currCPU, err := parseProcStat(string(statBytes))
	if err != nil {
		return m, cpuSample{}, err
	}
	if prev != nil && prev.total > 0 {
		m.CPUPct = computeCPUPct(*prev, currCPU)
	}

	if loadBytes, err := os.ReadFile("/proc/loadavg"); err == nil {
		if la, lErr := parseProcLoadavg(string(loadBytes)); lErr == nil {
			m.LoadAvg = la
		}
	}

	if memBytes, err := os.ReadFile("/proc/meminfo"); err == nil {
		if tot, used, mErr := parseProcMeminfo(string(memBytes)); mErr == nil {
			m.RAMTotalBytes = tot
			m.RAMUsedBytes = used
		}
	}

	if upBytes, err := os.ReadFile("/proc/uptime"); err == nil {
		if up, uErr := parseProcUptime(string(upBytes)); uErr == nil {
			m.UptimeSec = up
		}
	}

	if mountBytes, err := os.ReadFile("/proc/mounts"); err == nil {
		for _, mp := range parseProcMounts(string(mountBytes)) {
			var st syscall.Statfs_t
			if sErr := syscall.Statfs(mp, &st); sErr != nil {
				continue
			}
			total := st.Blocks * uint64(st.Bsize)
			avail := st.Bfree * uint64(st.Bsize)
			if total == 0 {
				continue
			}
			used := uint64(0)
			if total > avail {
				used = total - avail
			}
			m.Disks = append(m.Disks, DiskMountMetric{
				Mount:      mp,
				TotalBytes: total,
				UsedBytes:  used,
			})
		}
	}

	return m, currCPU, nil
}

func startMetricsLoop(ctx context.Context, sess *tunnelSession) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("W7_METRICS")), "false") {
		return
	}

	var prev *cpuSample
	if _, firstCPU, err := collectHostMetrics(nil); err == nil {
		prev = &firstCPU
	}

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			metrics, nextCPU, err := collectHostMetrics(prev)
			if err != nil {
				continue
			}
			prev = &nextCPU
			payload, mErr := json.Marshal(metrics)
			if mErr != nil {
				continue
			}
			_ = sess.writeFrame(ctx, frameMetrics, 0, payload)
		}
	}
}


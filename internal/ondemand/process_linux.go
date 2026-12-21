//go:build linux

package ondemand

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"sort"
	"strconv"
	"strings"
	"time"
)

const procClockTicks = 100

type Process struct {
	PID        int       `json:"pid"`
	PPID       int       `json:"ppid"`
	User       string    `json:"user"`
	Name       string    `json:"name"`
	Cmdline    string    `json:"cmdline"`
	State      string    `json:"state"`
	RSSBytes   uint64    `json:"rss_bytes"`
	Threads    int       `json:"threads"`
	StartedAt  time.Time `json:"started_at"`
	CPUPercent float64   `json:"cpu_percent"`
}

type processSample struct {
	process Process
	ticks   uint64
}

func handleProcesses(ctx context.Context, _ []byte) (any, error) {
	firstTotal, err := readTotalJiffies()
	if err != nil {
		return nil, err
	}
	first, err := readProcessSamples()
	if err != nil {
		return nil, err
	}

	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}

	secondTotal, err := readTotalJiffies()
	if err != nil {
		return nil, err
	}
	totalDelta := uint64(0)
	if secondTotal > firstTotal {
		totalDelta = secondTotal - firstTotal
	}
	second, err := readProcessSamples()
	if err != nil {
		return nil, err
	}

	for pid, sample := range second {
		previous, found := first[pid]
		if found && totalDelta > 0 && sample.ticks >= previous.ticks {
			sample.process.CPUPercent = float64(sample.ticks-previous.ticks) / float64(totalDelta) * 100
		}
		second[pid] = sample
	}

	processes := make([]Process, 0, len(second))
	for _, sample := range second {
		processes = append(processes, sample.process)
	}
	sort.Slice(processes, func(i, j int) bool {
		if processes[i].CPUPercent == processes[j].CPUPercent {
			return processes[i].PID < processes[j].PID
		}
		return processes[i].CPUPercent > processes[j].CPUPercent
	})
	if len(processes) > 200 {
		processes = processes[:200]
	}
	return processes, nil
}

func readTotalJiffies() (uint64, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, fmt.Errorf("read /proc/stat: %w", err)
	}
	fields := strings.Fields(strings.SplitN(string(data), "\n", 2)[0])
	if len(fields) < 2 || fields[0] != "cpu" {
		return 0, fmt.Errorf("invalid /proc/stat cpu line")
	}
	var total uint64
	for _, field := range fields[1:] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse /proc/stat cpu jiffies: %w", err)
		}
		total += value
	}
	return total, nil
}

func readBootTime() (time.Time, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, fmt.Errorf("read /proc/stat: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "btime" {
			seconds, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return time.Time{}, fmt.Errorf("parse /proc/stat btime: %w", err)
			}
			return time.Unix(seconds, 0), nil
		}
	}
	return time.Time{}, fmt.Errorf("btime missing in /proc/stat")
}

func readProcessSamples() (map[int]processSample, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read /proc: %w", err)
	}
	bootTime, err := readBootTime()
	if err != nil {
		return nil, err
	}

	samples := make(map[int]processSample)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || !entry.IsDir() {
			continue
		}
		base := "/proc/" + entry.Name()
		statBytes, err := os.ReadFile(base + "/stat")
		if err != nil {
			continue
		}
		stat, err := parseProcessStat(string(statBytes))
		if err != nil {
			continue
		}
		statusBytes, err := os.ReadFile(base + "/status")
		if err != nil {
			continue
		}
		status, err := parseProcessStatus(string(statusBytes))
		if err != nil {
			continue
		}
		userName := strconv.FormatUint(uint64(status.UID), 10)
		if account, err := user.LookupId(userName); err == nil {
			userName = account.Username
		}
		cmdlineBytes, _ := os.ReadFile(base + "/cmdline")
		cmdline := strings.Join(strings.Split(strings.TrimRight(string(cmdlineBytes), "\x00"), "\x00"), " ")
		if cmdline == "" {
			cmdline = stat.Name
		}
		cmdline = truncateRunes(redact(cmdline), 300)
		rss := status.RSSBytes
		if rss == 0 && stat.RSSPages > 0 {
			rss = uint64(stat.RSSPages) * uint64(os.Getpagesize())
		}
		threads := status.Threads
		if threads == 0 {
			threads = stat.Threads
		}
		startedAt := bootTime.Add(time.Duration(stat.StartTicks) * time.Second / procClockTicks)
		samples[pid] = processSample{
			process: Process{
				PID:       pid,
				PPID:      stat.PPID,
				User:      userName,
				Name:      stat.Name,
				Cmdline:   cmdline,
				State:     stat.State,
				RSSBytes:  rss,
				Threads:   threads,
				StartedAt: startedAt,
			},
			ticks: stat.UserTicks + stat.SystemTicks,
		}
	}
	return samples, nil
}

func truncateRunes(value string, maxRunes int) string {
	if len([]rune(value)) <= maxRunes {
		return value
	}
	return string([]rune(value)[:maxRunes])
}

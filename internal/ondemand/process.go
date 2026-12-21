package ondemand

import (
	"fmt"
	"strconv"
	"strings"
)

type processStat struct {
	PID         int
	Name        string
	State       string
	PPID        int
	UserTicks   uint64
	SystemTicks uint64
	Threads     int
	StartTicks  uint64
	RSSPages    int64
}

type processStatus struct {
	UID      uint32
	RSSBytes uint64
	Threads  int
}

func parseProcessStat(raw string) (processStat, error) {
	open := strings.IndexByte(raw, '(')
	close := strings.LastIndexByte(raw, ')')
	if open <= 0 || close <= open {
		return processStat{}, fmt.Errorf("invalid process stat")
	}

	pid, err := strconv.Atoi(strings.TrimSpace(raw[:open]))
	if err != nil {
		return processStat{}, fmt.Errorf("parse process pid: %w", err)
	}
	fields := strings.Fields(raw[close+1:])
	if len(fields) <= 21 {
		return processStat{}, fmt.Errorf("incomplete process stat")
	}

	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return processStat{}, fmt.Errorf("parse process ppid: %w", err)
	}
	utime, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		return processStat{}, fmt.Errorf("parse process utime: %w", err)
	}
	stime, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		return processStat{}, fmt.Errorf("parse process stime: %w", err)
	}
	threads, err := strconv.Atoi(fields[17])
	if err != nil {
		return processStat{}, fmt.Errorf("parse process threads: %w", err)
	}
	startTicks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return processStat{}, fmt.Errorf("parse process starttime: %w", err)
	}
	rssPages, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return processStat{}, fmt.Errorf("parse process rss: %w", err)
	}

	return processStat{
		PID:         pid,
		Name:        raw[open+1 : close],
		State:       fields[0],
		PPID:        ppid,
		UserTicks:   utime,
		SystemTicks: stime,
		Threads:     threads,
		StartTicks:  startTicks,
		RSSPages:    rssPages,
	}, nil
}

func parseProcessStatus(raw string) (processStatus, error) {
	var status processStatus
	var hasUID bool
	for _, line := range strings.Split(raw, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		fields := strings.Fields(value)
		switch key {
		case "Uid":
			if len(fields) == 0 {
				return status, fmt.Errorf("empty process Uid")
			}
			uid, err := strconv.ParseUint(fields[0], 10, 32)
			if err != nil {
				return status, fmt.Errorf("parse process Uid: %w", err)
			}
			status.UID = uint32(uid)
			hasUID = true
		case "VmRSS":
			if len(fields) == 0 {
				continue
			}
			kb, err := strconv.ParseUint(fields[0], 10, 64)
			if err == nil {
				status.RSSBytes = kb * 1024
			}
		case "Threads":
			if len(fields) == 0 {
				continue
			}
			threads, err := strconv.Atoi(fields[0])
			if err == nil {
				status.Threads = threads
			}
		}
	}
	if !hasUID {
		return status, fmt.Errorf("process Uid missing")
	}
	return status, nil
}

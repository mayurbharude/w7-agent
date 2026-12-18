package main

import (
	"math"
	"testing"
)

func TestProcParsers(t *testing.T) {
	stat1 := `cpu  1000 10 200 8000 50 0 10 0 0 0
cpu0 500 5 100 4000 25 0 5 0 0 0
`
	stat2 := `cpu  1200 10 250 8700 50 0 10 0 0 0
cpu0 600 5 125 4350 25 0 5 0 0 0
`
	s1, err := parseProcStat(stat1)
	if err != nil {
		t.Fatalf("parseProcStat(1) failed: %v", err)
	}
	s2, err := parseProcStat(stat2)
	if err != nil {
		t.Fatalf("parseProcStat(2) failed: %v", err)
	}
	// total delta = 200 + 50 + 700 = 950; idle delta = 700; busy = 250/950 * 100 ~= 26.3158%
	pct := computeCPUPct(s1, s2)
	if math.Abs(pct-26.315789) > 0.01 {
		t.Errorf("expected cpu pct ~26.32, got %f", pct)
	}

	la, err := parseProcLoadavg("0.42 0.37 0.29 2/185 12345\n")
	if err != nil {
		t.Fatalf("parseProcLoadavg failed: %v", err)
	}
	if la[0] != 0.42 || la[1] != 0.37 || la[2] != 0.29 {
		t.Errorf("unexpected loadavg: %+v", la)
	}

	memRaw := `MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:    8192000 kB
Buffers:          512000 kB
Cached:          4096000 kB
`
	tot, used, err := parseProcMeminfo(memRaw)
	if err != nil {
		t.Fatalf("parseProcMeminfo failed: %v", err)
	}
	if tot != 16384000*1024 || used != 8192000*1024 {
		t.Errorf("unexpected meminfo total=%d used=%d", tot, used)
	}

	up, err := parseProcUptime("12345.67 45678.90\n")
	if err != nil {
		t.Fatalf("parseProcUptime failed: %v", err)
	}
	if math.Abs(up-12345.67) > 0.001 {
		t.Errorf("unexpected uptime: %f", up)
	}

	mountsRaw := `proc /proc proc rw,nosuid,nodev,noexec,relatime 0 0
tmpfs /run tmpfs rw,nosuid,nodev,mode=755 0 0
overlay /var/lib/docker/overlay2/abc/merged overlay rw 0 0
/dev/sda1 / ext4 rw,relatime 0 0
/dev/sdb1 /data xfs rw,relatime 0 0
`
	mounts := parseProcMounts(mountsRaw)
	if len(mounts) != 2 || mounts[0] != "/" || mounts[1] != "/data" {
		t.Errorf("expected [/ /data], got %v", mounts)
	}
}


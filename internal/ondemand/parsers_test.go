package ondemand

import "testing"

func TestParseProcessStat(t *testing.T) {
	raw := "123 (name with ) parens) S 45 0 0 0 0 0 0 0 0 0 17 23 0 0 20 0 4 0 987 0 12"
	got, err := parseProcessStat(raw)
	if err != nil {
		t.Fatalf("parseProcessStat() error = %v", err)
	}
	if got.PID != 123 || got.Name != "name with ) parens" || got.State != "S" || got.PPID != 45 {
		t.Fatalf("parsed identity = %#v", got)
	}
	if got.UserTicks != 17 || got.SystemTicks != 23 || got.Threads != 4 || got.StartTicks != 987 || got.RSSPages != 12 {
		t.Fatalf("parsed counters = %#v", got)
	}
}

func TestParseProcessStatus(t *testing.T) {
	got, err := parseProcessStatus("Name:\tworker\nUid:\t1001\t1001\t1001\t1001\nVmRSS:\t256 kB\nThreads:\t3\n")
	if err != nil {
		t.Fatalf("parseProcessStatus() error = %v", err)
	}
	if got.UID != 1001 || got.RSSBytes != 256*1024 || got.Threads != 3 {
		t.Fatalf("parseProcessStatus() = %#v", got)
	}
}

func TestParseServices(t *testing.T) {
	got := parseServices("cron.service loaded active running Regular background program processing daemon\nbad\nssh.service loaded inactive dead OpenBSD Secure Shell server\n")
	if len(got) != 2 {
		t.Fatalf("got %d services, want 2", len(got))
	}
	want := Service{
		Name:        "cron.service",
		Load:        "loaded",
		Active:      "active",
		Sub:         "running",
		Description: "Regular background program processing daemon",
	}
	if got[0] != want {
		t.Fatalf("first service = %#v, want %#v", got[0], want)
	}
}

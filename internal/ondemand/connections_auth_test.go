package ondemand

import (
	"os"
	"testing"
)

func TestParseProcNetTCP(t *testing.T) {
	raw := " sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"  0: 0100007F:1F90 020200C0:0050 01 00000000:00000000 00:00000000 00000000 1000 0 12345\n" +
		"  1: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 99\n" +
		"  2: 0100007F:AAAA 020200C0:0050 02 00000000:00000000 00:00000000 00000000 1000 0 12346\n"
	got, err := parseProcNetTCP(raw, false)
	if err != nil {
		t.Fatalf("parseProcNetTCP() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2", len(got))
	}
	if got[0].RemoteIP != "192.0.2.2" || got[0].RemotePort != 80 || got[0].LocalPort != 8080 || got[0].State != "ESTABLISHED" || got[0].Inode != "12345" {
		t.Fatalf("established row = %#v", got[0])
	}
	if got[1].State != "LISTEN" || got[1].LocalPort != 22 {
		t.Fatalf("listening row = %#v", got[1])
	}
}

func TestParseProcNetTCP6(t *testing.T) {
	raw := "sl local_address remote_address st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode\n" +
		"0: 00000000000000000000000001000000:1F90 00000000000000000000000002000000:0050 01 0:0 00:0 0 0 0 123\n"
	got, err := parseProcNetTCP(raw, true)
	if err != nil {
		t.Fatalf("parseProcNetTCP() error = %v", err)
	}
	if len(got) != 1 || got[0].RemoteIP != "::2" {
		t.Fatalf("parsed rows = %#v", got)
	}
}

func TestParseAuthEvents(t *testing.T) {
	lines := []string{
		"Dec 21 10:00:00 host sshd[1]: Failed password for invalid user root from 192.0.2.10 port 22 ssh2",
		"Dec 21 10:01:00 host sshd[2]: Invalid user guest from 192.0.2.11 port 22",
		"Dec 21 10:02:00 host sshd[3]: Accepted publickey for alice from 192.0.2.12 port 22 ssh2",
		"Dec 21 10:03:00 host sshd[4]: Connection closed",
	}
	got := parseAuthEvents(lines)
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3", len(got))
	}
	if got[0].Time != "Dec 21 10:02:00" || got[0].User != "alice" || got[0].IP != "192.0.2.12" || got[0].Result != "accepted" || got[0].Method != "publickey" {
		t.Fatalf("accepted event = %#v", got[0])
	}
	if got[1].User != "guest" || got[1].Result != "invalid_user" {
		t.Fatalf("invalid user event = %#v", got[1])
	}
	if got[2].User != "root" || got[2].Result != "failed" || got[2].Method != "password" {
		t.Fatalf("failed event = %#v", got[2])
	}
}

func TestReadLastLines(t *testing.T) {
	path := t.TempDir() + "/auth.log"
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\n"), 0600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got, err := readLastLines(path, 2, 1024)
	if err != nil {
		t.Fatalf("readLastLines() error = %v", err)
	}
	if len(got) != 2 || got[0] != "three" || got[1] != "four" {
		t.Fatalf("lines = %#v, want [three four]", got)
	}
}

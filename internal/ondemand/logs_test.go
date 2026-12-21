package ondemand

import (
	"strings"
	"testing"
)

func TestValidateLogArgs(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
		lines   int
	}{
		{name: "journal defaults", raw: `{"source":"journal"}`, lines: 200},
		{name: "journal filters", raw: `{"source":"journal","unit":"sshd.service","priority":"warning","lines":25}`, lines: 25},
		{name: "fixed file", raw: `{"source":"file","file":"/var/log/auth.log","lines":500}`, lines: 500},
		{name: "invalid source", raw: `{"source":"other"}`, wantErr: true},
		{name: "invalid unit path traversal", raw: `{"source":"journal","unit":"../secret"}`, wantErr: true},
		{name: "invalid unit injection", raw: `{"source":"journal","unit":"sshd;id"}`, wantErr: true},
		{name: "invalid priority injection", raw: `{"source":"journal","priority":"info;id"}`, wantErr: true},
		{name: "invalid file traversal", raw: `{"source":"file","file":"/var/log/../../etc/passwd"}`, wantErr: true},
		{name: "invalid file", raw: `{"source":"file","file":"/tmp/test.log"}`, wantErr: true},
		{name: "invalid lines", raw: `{"source":"journal","lines":501}`, wantErr: true},
		{name: "unknown field", raw: `{"source":"journal","extra":"value"}`, wantErr: true},
		{name: "journal file field", raw: `{"source":"journal","file":"/var/log/syslog"}`, wantErr: true},
		{name: "file unit field", raw: `{"source":"file","file":"/var/log/syslog","unit":"sshd"}`, wantErr: true},
		{name: "trailing JSON", raw: `{"source":"journal"}{}`, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, err := validateLogArgs([]byte(test.raw))
			if (err != nil) != test.wantErr {
				t.Fatalf("parseLogArgs() error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && args.Lines != test.lines {
				t.Fatalf("lines = %d, want %d", args.Lines, test.lines)
			}
			if err != nil && err.Error() != "invalid_args" {
				t.Fatalf("error = %q, want invalid_args", err)
			}
		})
	}
}

func TestRedactLogLinesCapsAndRedacts(t *testing.T) {
	lines := redactLogLines([]byte("--password=hidden\n"), 1)
	if len(lines) != 1 || lines[0] != "--password=***" {
		t.Fatalf("redactLogLines() = %#v", lines)
	}
	if got := truncateLogLine(strings.Repeat("x", 1001), 1000); len([]rune(got)) != 1000 {
		t.Fatalf("truncated line length = %d, want 1000", len([]rune(got)))
	}
}

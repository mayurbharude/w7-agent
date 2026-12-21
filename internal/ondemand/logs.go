package ondemand

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

const (
	defaultLogLines = 200
	maxLogLines     = 500
	maxLogLineSize  = 1000
	maxJournalBytes = 1 << 20
)

var (
	logUnitPattern = regexp.MustCompile(`^[a-zA-Z0-9@._-]{1,64}$`)
	logPriorities  = map[string]struct{}{
		"emerg": {}, "alert": {}, "crit": {}, "err": {},
		"warning": {}, "notice": {}, "info": {}, "debug": {},
	}
	allowedLogFiles = map[string]struct{}{
		"/var/log/syslog":   {},
		"/var/log/messages": {},
		"/var/log/auth.log": {},
		"/var/log/secure":   {},
		"/var/log/kern.log": {},
	}
)

type LogArgs struct {
	Source   string `json:"source"`
	Unit     string `json:"unit,omitempty"`
	Priority string `json:"priority,omitempty"`
	Lines    int    `json:"lines,omitempty"`
	File     string `json:"file,omitempty"`
}

func validateLogArgs(raw []byte) (LogArgs, error) {
	var args LogArgs
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return LogArgs{}, errors.New("invalid_args")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return LogArgs{}, errors.New("invalid_args")
	}
	if args.Lines == 0 {
		args.Lines = defaultLogLines
	}
	if args.Lines < 1 || args.Lines > maxLogLines {
		return LogArgs{}, errors.New("invalid_args")
	}

	switch args.Source {
	case "journal":
		if args.File != "" ||
			(args.Unit != "" && !logUnitPattern.MatchString(args.Unit)) {
			return LogArgs{}, errors.New("invalid_args")
		}
		if args.Priority != "" {
			if _, ok := logPriorities[args.Priority]; !ok {
				return LogArgs{}, errors.New("invalid_args")
			}
		}
	case "file":
		if args.Unit != "" || args.Priority != "" {
			return LogArgs{}, errors.New("invalid_args")
		}
		if _, ok := allowedLogFiles[args.File]; !ok {
			return LogArgs{}, errors.New("invalid_args")
		}
	default:
		return LogArgs{}, errors.New("invalid_args")
	}
	return args, nil
}

func redactLogLines(raw []byte, maxLines int) []string {
	if len(raw) == 0 {
		return []string{}
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		line = truncateLogLine(line, maxLogLineSize)
		result = append(result, redact(line))
	}
	return result
}

func truncateLogLine(line string, maxRunes int) string {
	runes := []rune(line)
	if len(runes) <= maxRunes {
		return line
	}
	return string(runes[:maxRunes])
}

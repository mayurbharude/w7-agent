//go:build linux

package ondemand

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
)

func handleLogs(ctx context.Context, raw []byte) (any, error) {
	args, err := validateLogArgs(raw)
	if err != nil {
		return nil, err
	}

	switch args.Source {
	case "journal":
		commandArgs := []string{"-n", strconv.Itoa(args.Lines), "--no-pager", "-o", "short-iso"}
		if args.Unit != "" {
			commandArgs = append(commandArgs, "-u", args.Unit)
		}
		if args.Priority != "" {
			commandArgs = append(commandArgs, "-p", args.Priority)
		}
		command := exec.CommandContext(ctx, "journalctl", commandArgs...)
		var output limitedLogBuffer
		output.limit = maxJournalBytes
		command.Stdout = &output
		if err := command.Run(); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return nil, err
			}
			return nil, err
		}
		return redactLogLines(output.Bytes(), args.Lines), nil
	case "file":
		lines, err := readLastLines(args.File, args.Lines, maxJournalBytes)
		if err != nil {
			if os.IsNotExist(err) {
				return []string{}, nil
			}
			return nil, err
		}
		result := make([]string, 0, len(lines))
		for _, line := range lines {
			result = append(result, redact(truncateLogLine(line, maxLogLineSize)))
		}
		return result, nil
	default:
		return nil, errors.New("invalid_args")
	}
}

type limitedLogBuffer struct {
	data  []byte
	limit int
}

func (b *limitedLogBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - len(b.data)
	if remaining > 0 {
		if len(value) > remaining {
			b.data = append(b.data, value[:remaining]...)
		} else {
			b.data = append(b.data, value...)
		}
	}
	return len(value), nil
}

func (b *limitedLogBuffer) Bytes() []byte {
	return b.data
}

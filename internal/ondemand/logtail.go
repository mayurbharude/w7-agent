package ondemand

import (
	"bytes"
	"fmt"
	"os"
)

func readLastLines(path string, maxLines, maxBytes int) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	position := info.Size()
	const chunkSize = 4096
	var tail []byte
	newlines := 0
	for position > 0 && len(tail) < maxBytes && newlines <= maxLines {
		readSize := int64(chunkSize)
		if position < readSize {
			readSize = position
		}
		start := position - readSize
		chunk := make([]byte, int(readSize))
		n, err := file.ReadAt(chunk, start)
		if err != nil && n == 0 {
			return nil, fmt.Errorf("read auth log tail: %w", err)
		}
		chunk = chunk[:n]
		tail = append(chunk, tail...)
		newlines += bytes.Count(chunk, []byte{'\n'})
		position = start
	}
	if len(tail) > maxBytes {
		tail = tail[len(tail)-maxBytes:]
		if index := bytes.IndexByte(tail, '\n'); index >= 0 {
			tail = tail[index+1:]
		}
	}
	lines := bytes.Split(tail, []byte{'\n'})
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	result := make([]string, len(lines))
	for i := range lines {
		result[i] = string(lines[i])
	}
	return result, nil
}

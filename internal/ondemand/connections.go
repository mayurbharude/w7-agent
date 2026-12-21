package ondemand

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

type Connection struct {
	LocalPort  uint16 `json:"local_port"`
	RemoteIP   string `json:"remote_ip"`
	RemotePort uint16 `json:"remote_port"`
	State      string `json:"state"`
	Inode      string `json:"inode"`
	PID        int    `json:"pid,omitempty"`
	Process    string `json:"process,omitempty"`
}

func parseProcNetTCP(raw string, ipv6 bool) ([]Connection, error) {
	var connections []Connection
	for lineNo, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if lineNo == 0 || len(fields) < 10 {
			continue
		}
		_, localPort, err := parseProcAddress(fields[1], ipv6)
		if err != nil {
			return nil, fmt.Errorf("parse local address on line %d: %w", lineNo+1, err)
		}
		remoteIP, remotePort, err := parseProcAddress(fields[2], ipv6)
		if err != nil {
			return nil, fmt.Errorf("parse remote address on line %d: %w", lineNo+1, err)
		}
		state := ""
		switch strings.ToUpper(fields[3]) {
		case "01":
			state = "ESTABLISHED"
		case "0A":
			state = "LISTEN"
		default:
			continue
		}
		connections = append(connections, Connection{
			LocalPort:  localPort,
			RemoteIP:   remoteIP,
			RemotePort: remotePort,
			State:      state,
			Inode:      fields[9],
		})
	}
	return connections, nil
}

func parseProcAddress(value string, ipv6 bool) (string, uint16, error) {
	parts := strings.Split(value, ":")
	expectedAddressLength := net.IPv4len * 2
	if ipv6 {
		expectedAddressLength = net.IPv6len * 2
	}
	if len(parts) != 2 || len(parts[0]) != expectedAddressLength {
		return "", 0, fmt.Errorf("invalid proc address %q", value)
	}
	port, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		return "", 0, fmt.Errorf("invalid proc port: %w", err)
	}
	raw, err := hexToBytes(parts[0])
	if err != nil {
		return "", 0, err
	}
	if ipv6 {
		if len(raw) != net.IPv6len {
			return "", 0, fmt.Errorf("invalid IPv6 address length")
		}
		for i := 0; i < len(raw); i += 4 {
			raw[i], raw[i+1], raw[i+2], raw[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
		}
	} else if len(raw) != net.IPv4len {
		return "", 0, fmt.Errorf("invalid IPv4 address length")
	} else {
		raw[0], raw[3] = raw[3], raw[0]
		raw[1], raw[2] = raw[2], raw[1]
	}
	return net.IP(raw).String(), uint16(port), nil
}

func hexToBytes(value string) ([]byte, error) {
	if len(value)%2 != 0 {
		return nil, fmt.Errorf("invalid address hex length")
	}
	bytes := make([]byte, len(value)/2)
	for i := range bytes {
		n, err := strconv.ParseUint(value[i*2:i*2+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid address hex: %w", err)
		}
		bytes[i] = byte(n)
	}
	return bytes, nil
}

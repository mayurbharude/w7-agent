package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	frameProbeReq byte = 9
	frameProbeRes byte = 10

	maxConcurrentProbes = 8
	defaultProbeTimeout = 5 * time.Second
	maxProbeTimeout     = 15 * time.Second
	maxHTTPBodyBytes    = 64 * 1024
	maxHTTPRedirects    = 3
)

type ProbeRequest struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Target       string `json:"target"`
	TimeoutMs    int    `json:"timeout_ms"`
	ExpectStatus string `json:"expect_status"`
}

type ProbeResponse struct {
	ID        string `json:"id"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	Status    int    `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
}

func disabledProbeResponse(req ProbeRequest) ProbeResponse {
	return ProbeResponse{ID: req.ID, OK: false, Error: "disabled"}
}

func clampProbeTimeout(timeoutMs int) time.Duration {
	if timeoutMs <= 0 {
		return defaultProbeTimeout
	}
	d := time.Duration(timeoutMs) * time.Millisecond
	if d > maxProbeTimeout {
		return maxProbeTimeout
	}
	return d
}

func statusMatchesExpectation(code int, expect string) bool {
	spec := strings.TrimSpace(expect)
	if spec == "" {
		spec = "200-399"
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			bounds := strings.SplitN(part, "-", 2)
			lo, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			hi, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 == nil && err2 == nil && code >= lo && code <= hi {
				return true
			}
		} else if exact, err := strconv.Atoi(part); err == nil && code == exact {
			return true
		}
	}
	return false
}

func executeProbe(ctx context.Context, allowlist *Allowlist, req ProbeRequest) ProbeResponse {
	timeout := clampProbeTimeout(req.TimeoutMs)
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	switch strings.ToLower(strings.TrimSpace(req.Kind)) {
	case "http":
		status, err := probeHTTP(probeCtx, allowlist, req.Target, req.ExpectStatus)
		lat := time.Since(start).Milliseconds()
		if err != nil {
			return ProbeResponse{ID: req.ID, OK: false, LatencyMs: lat, Status: status, Error: err.Error()}
		}
		return ProbeResponse{ID: req.ID, OK: true, LatencyMs: lat, Status: status}

	case "tcp":
		err := probeTCP(probeCtx, allowlist, req.Target)
		lat := time.Since(start).Milliseconds()
		if err != nil {
			return ProbeResponse{ID: req.ID, OK: false, LatencyMs: lat, Error: err.Error()}
		}
		return ProbeResponse{ID: req.ID, OK: true, LatencyMs: lat}

	case "icmp":
		err := probeICMP(probeCtx, allowlist, req.Target)
		lat := time.Since(start).Milliseconds()
		if err != nil {
			return ProbeResponse{ID: req.ID, OK: false, LatencyMs: lat, Error: err.Error()}
		}
		return ProbeResponse{ID: req.ID, OK: true, LatencyMs: lat}

	default:
		return ProbeResponse{ID: req.ID, OK: false, LatencyMs: 0, Error: fmt.Sprintf("unsupported probe kind %q", req.Kind)}
	}
}

func probeHTTP(ctx context.Context, allowlist *Allowlist, rawURL, expectStatus string) (int, error) {
	currURL := strings.TrimSpace(rawURL)
	for hop := 0; hop <= maxHTTPRedirects; hop++ {
		parsed, err := url.Parse(currURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			return 0, fmt.Errorf("invalid http(s) target URL")
		}
		host := parsed.Hostname()
		port := 80
		if parsed.Scheme == "https" {
			port = 443
		}
		if pStr := parsed.Port(); pStr != "" {
			p, pErr := strconv.Atoi(pStr)
			if pErr != nil || p < 1 || p > 65535 {
				return 0, fmt.Errorf("invalid URL port")
			}
			port = p
		}

		resolvedIP, err := allowlist.Check(ctx, host, port)
		if err != nil {
			return 0, err
		}

		pinnedAddr := net.JoinHostPort(resolvedIP, strconv.Itoa(port))
		tr := &http.Transport{
			DialContext: func(dCtx context.Context, network, _ string) (net.Conn, error) {
				d := &net.Dialer{}
				return d.DialContext(dCtx, network, pinnedAddr)
			},
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				ServerName: host,
			},
			DisableKeepAlives: true,
		}
		client := &http.Client{
			Transport: tr,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, currURL, nil)
		if err != nil {
			tr.CloseIdleConnections()
			return 0, err
		}

		resp, err := client.Do(httpReq)
		if err != nil {
			tr.CloseIdleConnections()
			return 0, err
		}

		_, _ = io.CopyN(io.Discard, resp.Body, maxHTTPBodyBytes)
		_ = resp.Body.Close()
		tr.CloseIdleConnections()

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return resp.StatusCode, fmt.Errorf("redirect without Location header")
			}
			if hop == maxHTTPRedirects {
				return resp.StatusCode, fmt.Errorf("exceeded max %d redirects", maxHTTPRedirects)
			}
			nextURL, rErr := parsed.Parse(loc)
			if rErr != nil {
				return resp.StatusCode, fmt.Errorf("invalid redirect URL")
			}
			currURL = nextURL.String()
			continue
		}

		if !statusMatchesExpectation(resp.StatusCode, expectStatus) {
			return resp.StatusCode, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
		}
		return resp.StatusCode, nil
	}
	return 0, fmt.Errorf("exceeded max %d redirects", maxHTTPRedirects)
}

func probeTCP(ctx context.Context, allowlist *Allowlist, target string) error {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(target))
	if err != nil {
		return fmt.Errorf("invalid host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port")
	}
	resolvedIP, err := allowlist.Check(ctx, host, port)
	if err != nil {
		return err
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(resolvedIP, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

func icmpChecksum(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i : i+2]))
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum > 0xffff {
		sum = (sum >> 16) + (sum & 0xffff)
	}
	return ^uint16(sum)
}

func isPermissionErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "operation not permitted") ||
		strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "access is denied")
}

func probeICMP(ctx context.Context, allowlist *Allowlist, target string) error {
	host := strings.TrimSpace(target)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	resolvedIP, err := allowlist.Check(ctx, host, 0)
	if err != nil {
		return err
	}

	network := "ip4:icmp"
	if strings.Contains(resolvedIP, ":") {
		network = "ip6:ipv6-icmp"
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, network, resolvedIP)
	if err != nil {
		if isPermissionErr(err) {
			return fmt.Errorf("icmp not permitted")
		}
		return err
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	pkt := make([]byte, 8)
	if network == "ip4:icmp" {
		pkt[0] = 8 // Echo Request
	} else {
		pkt[0] = 128 // ICMPv6 Echo Request
	}
	binary.BigEndian.PutUint16(pkt[4:6], uint16(os.Getpid()&0xffff))
	binary.BigEndian.PutUint16(pkt[6:8], 1)
	binary.BigEndian.PutUint16(pkt[2:4], icmpChecksum(pkt))

	if _, err := conn.Write(pkt); err != nil {
		if isPermissionErr(err) {
			return fmt.Errorf("icmp not permitted")
		}
		return err
	}

	reply := make([]byte, 128)
	if _, err := conn.Read(reply); err != nil {
		return err
	}
	return nil
}

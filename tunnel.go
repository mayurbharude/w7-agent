package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/mayurbharude/w7-agent/internal/ondemand"
)

const (
	frameOpen     byte = 1
	frameOpenOK   byte = 2
	frameOpenErr  byte = 3
	frameData     byte = 4
	frameClose    byte = 5
	frameHello    byte = 6
	frameRequest  byte = 11
	frameResponse byte = 12

	headerBytes   = 5
	maxStreams    = 64
	dialTimeout   = 10 * time.Second
	minBackoff    = 1 * time.Second
	maxBackoff    = 60 * time.Second
	readChunkSize = 32 * 1024
)

func encodeFrame(frameType byte, streamID uint32, payload []byte) []byte {
	frame := make([]byte, headerBytes+len(payload))
	frame[0] = frameType
	binary.BigEndian.PutUint32(frame[1:5], streamID)
	copy(frame[headerBytes:], payload)
	return frame
}

func buildWSURL(serverURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(serverURL))
	if err != nil {
		return "", err
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "wss", "ws":
	default:
		return "", fmt.Errorf("unsupported server scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/agent/ws"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

type tunnelSession struct {
	conn        *websocket.Conn
	allowlist   *Allowlist
	writeMu     sync.Mutex
	streamsMu   sync.Mutex
	streams     map[uint32]net.Conn
	probeSem    chan struct{}
	ondemandSem chan struct{}
	ondemand    *ondemand.Dispatcher
	caps        agentCapabilities
}

func (s *tunnelSession) writeFrame(ctx context.Context, frameType byte, streamID uint32, payload []byte) error {
	frame := encodeFrame(frameType, streamID, payload)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	wCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return s.conn.Write(wCtx, websocket.MessageBinary, frame)
}

func (s *tunnelSession) closeAllStreams() {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	for id, c := range s.streams {
		_ = c.Close()
		delete(s.streams, id)
	}
}

func (s *tunnelSession) handleOpen(ctx context.Context, streamID uint32, target string) {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(target))
	if err != nil {
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte("invalid host:port"))
		return
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte("invalid port"))
		return
	}

	s.streamsMu.Lock()
	if len(s.streams) >= maxStreams {
		s.streamsMu.Unlock()
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte("max concurrent streams reached (64)"))
		return
	}
	s.streamsMu.Unlock()

	checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
	resolvedIP, err := s.allowlist.Check(checkCtx, host, port)
	checkCancel()
	if err != nil {
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte(err.Error()))
		return
	}

	dialer := &net.Dialer{Timeout: dialTimeout}
	tcpConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(resolvedIP, strconv.Itoa(port)))
	if err != nil {
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte(err.Error()))
		return
	}

	s.streamsMu.Lock()
	if len(s.streams) >= maxStreams {
		s.streamsMu.Unlock()
		_ = tcpConn.Close()
		_ = s.writeFrame(ctx, frameOpenErr, streamID, []byte("max concurrent streams reached (64)"))
		return
	}
	s.streams[streamID] = tcpConn
	s.streamsMu.Unlock()

	if err := s.writeFrame(ctx, frameOpenOK, streamID, nil); err != nil {
		s.removeAndCloseStream(streamID)
		return
	}

	go s.pumpTCPToWS(ctx, streamID, tcpConn)
}

func (s *tunnelSession) removeAndCloseStream(streamID uint32) {
	s.streamsMu.Lock()
	c, ok := s.streams[streamID]
	if ok {
		delete(s.streams, streamID)
	}
	s.streamsMu.Unlock()
	if ok && c != nil {
		_ = c.Close()
	}
}

func (s *tunnelSession) pumpTCPToWS(ctx context.Context, streamID uint32, tcpConn net.Conn) {
	defer s.removeAndCloseStream(streamID)
	buf := make([]byte, readChunkSize)
	for {
		n, err := tcpConn.Read(buf)
		if n > 0 {
			if wErr := s.writeFrame(ctx, frameData, streamID, buf[:n]); wErr != nil {
				return
			}
		}
		if err != nil {
			if err != io.EOF {
				_ = s.writeFrame(ctx, frameClose, streamID, []byte(err.Error()))
			} else {
				_ = s.writeFrame(ctx, frameClose, streamID, nil)
			}
			return
		}
	}
}

func runSession(ctx context.Context, cfg *AgentConfig, allowlist *Allowlist, caps agentCapabilities) error {
	wsURL, err := buildWSURL(cfg.Server)
	if err != nil {
		return err
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, 15*time.Second)
	defer dialCancel()

	conn, _, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + cfg.AgentID + "." + cfg.Secret},
		},
	})
	if err != nil {
		return err
	}
	conn.SetReadLimit(4 * 1024 * 1024)
	defer conn.CloseNow()

	sess := &tunnelSession{
		conn:        conn,
		allowlist:   allowlist,
		streams:     make(map[uint32]net.Conn),
		probeSem:    make(chan struct{}, maxConcurrentProbes),
		ondemandSem: make(chan struct{}, 2),
		ondemand:    ondemand.New(Version, caps.names()),
		caps:        caps,
	}
	defer sess.closeAllStreams()
	defer sess.ondemand.Close()

	helloBytes, _ := json.Marshal(map[string]any{
		"version": Version,
		"os":      runtime.GOOS,
		"arch":    runtime.GOARCH,
		"caps":    caps.names(),
	})
	if err := sess.writeFrame(ctx, frameHello, 0, helloBytes); err != nil {
		return fmt.Errorf("send HELLO: %w", err)
	}
	log.Printf("connected to %s (agent_id=%s)", wsURL, cfg.AgentID)

	metricsCtx, metricsCancel := context.WithCancel(ctx)
	defer metricsCancel()
	go startMetricsLoop(metricsCtx, sess)

	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if msgType != websocket.MessageBinary || len(data) < headerBytes {
			continue
		}

		frameType := data[0]
		streamID := binary.BigEndian.Uint32(data[1:5])
		payload := data[headerBytes:]

		switch frameType {
		case frameOpen:
			if !sess.caps.has("tunnel") {
				_ = sess.writeFrame(ctx, frameOpenErr, streamID, []byte("disabled"))
				continue
			}
			go sess.handleOpen(ctx, streamID, string(payload))
		case frameData:
			if !sess.caps.has("tunnel") {
				continue
			}
			sess.streamsMu.Lock()
			tcpConn := sess.streams[streamID]
			sess.streamsMu.Unlock()
			if tcpConn != nil && len(payload) > 0 {
				if _, wErr := tcpConn.Write(payload); wErr != nil {
					sess.removeAndCloseStream(streamID)
					_ = sess.writeFrame(ctx, frameClose, streamID, nil)
				}
			}
		case frameClose:
			sess.removeAndCloseStream(streamID)
		case frameProbeReq:
			var req ProbeRequest
			if err := json.Unmarshal(payload, &req); err != nil {
				errBytes, _ := json.Marshal(ProbeResponse{OK: false, Error: "invalid probe request JSON"})
				_ = sess.writeFrame(ctx, frameProbeRes, 0, errBytes)
				continue
			}
			if !sess.caps.has("probe") {
				out, _ := json.Marshal(disabledProbeResponse(req))
				_ = sess.writeFrame(ctx, frameProbeRes, 0, out)
				continue
			}
			select {
			case sess.probeSem <- struct{}{}:
				go func(r ProbeRequest) {
					defer func() { <-sess.probeSem }()
					res := executeProbe(ctx, sess.allowlist, r)
					out, _ := json.Marshal(res)
					_ = sess.writeFrame(ctx, frameProbeRes, 0, out)
				}(req)
			default:
				busyBytes, _ := json.Marshal(ProbeResponse{
					ID:    req.ID,
					OK:    false,
					Error: "probe concurrency limit reached (max 8)",
				})
				_ = sess.writeFrame(ctx, frameProbeRes, 0, busyBytes)
			}
		case frameRequest:
			var req ondemand.Request
			if err := json.Unmarshal(payload, &req); err != nil {
				sess.sendOnDemandResponse(ctx, ondemand.Response{
					OK:    false,
					Error: "invalid_request",
				})
				continue
			}
			select {
			case sess.ondemandSem <- struct{}{}:
				go func(r ondemand.Request) {
					defer func() { <-sess.ondemandSem }()
					res := sess.ondemand.Dispatch(ctx, r)
					sess.sendOnDemandResponse(ctx, res)
				}(req)
			default:
				sess.sendOnDemandResponse(ctx, ondemand.Response{
					ID:    req.ID,
					OK:    false,
					Error: "busy",
				})
			}
		}
	}
}

func (s *tunnelSession) sendOnDemandResponse(ctx context.Context, res ondemand.Response) {
	payload := ondemand.MarshalResponse(res)
	_ = s.writeFrame(ctx, frameResponse, 0, payload)
}

func runTunnelLoop(ctx context.Context, cfg *AgentConfig, allowlist *Allowlist, caps agentCapabilities) {
	backoff := minBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		start := time.Now()
		err := runSession(ctx, cfg, allowlist, caps)
		if ctx.Err() != nil {
			return
		}
		// Reset backoff if the session stayed connected for at least 30s.
		if time.Since(start) >= 30*time.Second {
			backoff = minBackoff
		}
		jitter := time.Duration(rand.Int64N(int64(backoff/2 + 1)))
		wait := backoff + jitter
		if wait > maxBackoff {
			wait = maxBackoff
		}
		log.Printf("disconnected (%v); reconnecting in %s", err, wait.Round(time.Millisecond))

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

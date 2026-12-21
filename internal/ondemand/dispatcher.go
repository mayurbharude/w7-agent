package ondemand

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"
)

const maxResponseBytes = 1 << 20

type Request struct {
	ID   string          `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args"`
}

type Response struct {
	ID        string `json:"id"`
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
	Data      any    `json:"data"`
	Truncated bool   `json:"truncated,omitempty"`
}

type handler func(context.Context, []byte) (any, error)

type Dispatcher struct {
	handlers map[string]handler
	caps     map[string]bool
}

func New(version string, enabledCapabilities ...[]string) *Dispatcher {
	caps := make(map[string]bool)
	if len(enabledCapabilities) == 0 {
		for _, name := range []string{"inspect", "logs"} {
			caps[name] = true
		}
		if strings.EqualFold(strings.TrimSpace(os.Getenv("W7_ENABLE_USERS")), "true") {
			caps["users"] = true
		}
	} else {
		for _, name := range enabledCapabilities[0] {
			caps[name] = true
		}
	}
	return &Dispatcher{
		caps: caps,
		handlers: map[string]handler{
			"ping": func(context.Context, []byte) (any, error) {
				return map[string]string{"version": version}, nil
			},
			"processes":   handleProcesses,
			"services":    handleServices,
			"users":       handleUsers,
			"connections": handleConnections,
			"auth_events": handleAuthEvents,
			"logs":        handleLogs,
		},
	}
}

func (d *Dispatcher) Dispatch(parent context.Context, req Request) Response {
	h, ok := d.handlers[req.Op]
	if !ok {
		return Response{ID: req.ID, OK: false, Error: "unsupported_op"}
	}
	if capability := operationCapability(req.Op); capability != "" && !d.caps[capability] {
		return Response{ID: req.ID, OK: false, Error: "disabled"}
	}

	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()

	data, err := h(ctx, req.Args)
	if err != nil {
		return Response{ID: req.ID, OK: false, Error: err.Error()}
	}
	return Response{ID: req.ID, OK: true, Data: data}
}

func operationCapability(op string) string {
	switch op {
	case "processes", "services", "connections":
		return "inspect"
	case "logs", "auth_events":
		return "logs"
	case "users":
		return "users"
	default:
		return ""
	}
}

func MarshalResponse(res Response) []byte {
	payload, err := json.Marshal(res)
	if err != nil {
		res.OK = false
		res.Error = "response_encode_failed"
		res.Data = nil
		payload, _ = json.Marshal(res)
	}
	if len(payload) <= maxResponseBytes {
		return payload
	}

	res.Truncated = true
	res.Data = nil
	for {
		payload, err = json.Marshal(res)
		if err == nil && len(payload) <= maxResponseBytes {
			return payload
		}
		if len(res.Error) > 0 {
			res.Error = truncateString(res.Error, len(res.Error)/2)
		} else if len(res.ID) > 0 {
			res.ID = truncateString(res.ID, len(res.ID)/2)
		} else {
			fallback, _ := json.Marshal(Response{
				OK:        false,
				Error:     "response_too_large",
				Truncated: true,
			})
			return fallback
		}
	}
}

func truncateString(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	end := 0
	for i := range value {
		if i > maxBytes {
			return value[:end]
		}
		if i > 0 {
			end = i
		}
	}
	return value[:end]
}

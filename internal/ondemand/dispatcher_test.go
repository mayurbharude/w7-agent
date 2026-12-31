package ondemand

import (
	"context"
	"encoding/json"
	"testing"
)

func TestRedact(t *testing.T) {
	input := "--password=one --pass=two -pthree password=four passwd=five token=six secret=seven api_key=eight apikey=nine Authorization: Bearer ten"
	want := "--password=*** --pass=*** -p*** password=*** passwd=*** token=*** secret=*** api_key=*** apikey=*** Authorization: Bearer ***"
	if got := redact(input); got != want {
		t.Fatalf("redact() = %q, want %q", got, want)
	}
}

func TestDispatchUnknownOperation(t *testing.T) {
	response := New("test-version").Dispatch(context.Background(), Request{
		ID: "request-1",
		Op: "not-allowed",
	})
	if response.ID != "request-1" {
		t.Fatalf("response ID = %q, want %q", response.ID, "request-1")
	}
	if response.OK {
		t.Fatal("response OK = true, want false")
	}
	if response.Error != "unsupported_op" {
		t.Fatalf("response error = %q, want %q", response.Error, "unsupported_op")
	}
	if response.Data != nil {
		t.Fatalf("response data = %#v, want nil", response.Data)
	}
}

func TestDispatchDisabledOperation(t *testing.T) {
	response := New("test-version", []string{"logs"}).Dispatch(context.Background(), Request{
		ID: "request-2",
		Op: "processes",
	})
	if response.OK || response.Error != "disabled" {
		t.Fatalf("response = %#v, want disabled failure", response)
	}
}

func TestDispatchScanRequiresCapability(t *testing.T) {
	dispatcher := New("test-version", []string{})
	response := dispatcher.Dispatch(context.Background(), Request{
		ID: "scan-1",
		Op: "scan_start",
	})
	if !dispatcher.scan.supported() {
		if !response.OK {
			t.Fatalf("unsupported platform response = %#v, want unsupported state", response)
		}
		state, ok := response.Data.(scanSnapshot)
		if !ok || state.State != "unsupported" {
			t.Fatalf("unsupported platform data = %#v, want unsupported state", response.Data)
		}
		return
	}
	if response.OK || response.Error != "disabled" {
		t.Fatalf("response = %#v, want disabled failure", response)
	}
}

func TestPingAlwaysEnabled(t *testing.T) {
	response := New("test-version", []string{}).Dispatch(context.Background(), Request{ID: "ping-2", Op: "ping"})
	if !response.OK {
		t.Fatalf("ping response = %#v, want success", response)
	}
}

func TestDispatchPing(t *testing.T) {
	response := New("test-version").Dispatch(context.Background(), Request{ID: "ping-1", Op: "ping"})
	if !response.OK {
		t.Fatalf("response error = %q, want success", response.Error)
	}
	data, ok := response.Data.(map[string]string)
	if !ok || data["version"] != "test-version" {
		t.Fatalf("response data = %#v, want version test-version", response.Data)
	}
}

func TestMarshalResponseCapsPayload(t *testing.T) {
	payload := MarshalResponse(Response{
		ID:   "large",
		OK:   true,
		Data: string(make([]byte, maxResponseBytes+1)),
	})
	if len(payload) > maxResponseBytes {
		t.Fatalf("response has %d bytes, max is %d", len(payload), maxResponseBytes)
	}
	var response Response
	if err := json.Unmarshal(payload, &response); err != nil {
		t.Fatalf("unmarshal capped response: %v", err)
	}
	if !response.Truncated || response.Data != nil {
		t.Fatalf("capped response = %#v, want truncated with nil data", response)
	}
}

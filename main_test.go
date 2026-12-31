package main

import (
	"reflect"
	"testing"
)

func TestParseAgentCapabilitiesUnsetPreservesDefaults(t *testing.T) {
	caps, err := parseAgentCapabilities("", false, false, false)
	if err != nil {
		t.Fatalf("parseAgentCapabilities() error = %v", err)
	}
	want := []string{"tunnel", "probe", "metrics", "inspect", "logs"}
	if got := caps.names(); !reflect.DeepEqual(got, want) {
		t.Fatalf("capability names = %#v, want %#v", got, want)
	}
}

func TestParseAgentCapabilitiesExplicit(t *testing.T) {
	caps, err := parseAgentCapabilities("logs, inspect,users,scan", true, false, false)
	if err != nil {
		t.Fatalf("parseAgentCapabilities() error = %v", err)
	}
	want := []string{"inspect", "logs", "users", "scan"}
	if got := caps.names(); !reflect.DeepEqual(got, want) {
		t.Fatalf("capability names = %#v, want %#v", got, want)
	}
}

func TestParseAgentCapabilitiesScanIsOptIn(t *testing.T) {
	caps, err := parseAgentCapabilities("", false, false, false)
	if err != nil {
		t.Fatalf("parseAgentCapabilities() error = %v", err)
	}
	if caps.has("scan") {
		t.Fatal("scan is enabled by default")
	}
	caps, err = parseAgentCapabilities("scan", true, false, false)
	if err != nil {
		t.Fatalf("parseAgentCapabilities() with scan error = %v", err)
	}
	if !caps.has("scan") {
		t.Fatal("scan capability was not enabled")
	}
}

func TestParseAgentCapabilitiesUsersOptInAndMetricsOverride(t *testing.T) {
	caps, err := parseAgentCapabilities("tunnel,metrics", true, true, true)
	if err != nil {
		t.Fatalf("parseAgentCapabilities() error = %v", err)
	}
	want := []string{"tunnel", "users"}
	if got := caps.names(); !reflect.DeepEqual(got, want) {
		t.Fatalf("capability names = %#v, want %#v", got, want)
	}
}

func TestParseAgentCapabilitiesUnknownName(t *testing.T) {
	if _, err := parseAgentCapabilities("tunnel,unknown", true, false, false); err == nil {
		t.Fatal("expected unknown capability error")
	}
}

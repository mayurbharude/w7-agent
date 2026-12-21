package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPProbesWithAllowlist(t *testing.T) {
	ctx := context.Background()
	allowlist, err := ParseAllowlist("")
	if err != nil {
		t.Fatalf("ParseAllowlist failed: %v", err)
	}

	var hops int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("healthy"))
		case "/err":
			w.WriteHeader(http.StatusInternalServerError)
		case "/redir":
			hops++
			if hops <= 4 {
				http.Redirect(w, r, fmt.Sprintf("/redir?hop=%d", hops), http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. 200 OK
	resOK := executeProbe(ctx, allowlist, ProbeRequest{
		ID:           "p1",
		Kind:         "http",
		Target:       srv.URL + "/ok",
		TimeoutMs:    3000,
		ExpectStatus: "200-399",
	})
	if !resOK.OK || resOK.Status != 200 {
		t.Fatalf("expected OK 200, got %+v", resOK)
	}

	// 2. Status mismatch
	resBad := executeProbe(ctx, allowlist, ProbeRequest{
		ID:           "p2",
		Kind:         "http",
		Target:       srv.URL + "/err",
		TimeoutMs:    3000,
		ExpectStatus: "200",
	})
	if resBad.OK || resBad.Status != 500 {
		t.Fatalf("expected failure with status 500, got %+v", resBad)
	}

	// 3. Too many redirects (> 3)
	resRedir := executeProbe(ctx, allowlist, ProbeRequest{
		ID:        "p3",
		Kind:      "http",
		Target:    srv.URL + "/redir",
		TimeoutMs: 3000,
	})
	if resRedir.OK || !strings.Contains(resRedir.Error, "redirects") {
		t.Fatalf("expected max redirects error, got %+v", resRedir)
	}

	// 4. TCP probe against httptest listener
	addr := strings.TrimPrefix(srv.URL, "http://")
	resTCP := executeProbe(ctx, allowlist, ProbeRequest{
		ID:        "p4",
		Kind:      "tcp",
		Target:    addr,
		TimeoutMs: 3000,
	})
	if !resTCP.OK {
		t.Fatalf("expected TCP probe OK, got %+v", resTCP)
	}

	// 5. Public IP denied by default allowlist
	resBlocked := executeProbe(ctx, allowlist, ProbeRequest{
		ID:        "p5",
		Kind:      "http",
		Target:    "http://8.8.8.8/",
		TimeoutMs: 1000,
	})
	if resBlocked.OK {
		t.Fatalf("expected public IP probe to be denied by allowlist")
	}
}

func TestDisabledProbeResponse(t *testing.T) {
	response := disabledProbeResponse(ProbeRequest{ID: "probe-1"})
	if response.ID != "probe-1" || response.OK || response.Error != "disabled" {
		t.Fatalf("disabledProbeResponse() = %#v", response)
	}
}

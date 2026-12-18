package main

import (
	"context"
	"testing"
)

func TestAllowlistDefaultAndOverrides(t *testing.T) {
	ctx := context.Background()

	def, err := ParseAllowlist("")
	if err != nil {
		t.Fatalf("ParseAllowlist empty failed: %v", err)
	}

	// Default allows loopback and RFC1918
	for _, host := range []string{"127.0.0.1", "::1", "10.1.2.3", "172.16.5.4", "192.168.1.50"} {
		if _, err := def.Check(ctx, host, 3306); err != nil {
			t.Errorf("expected default allowlist to allow %s, got err: %v", host, err)
		}
	}

	// Default denies public IPs and link-local metadata
	for _, host := range []string{"8.8.8.8", "169.254.169.254", "172.32.0.1"} {
		if _, err := def.Check(ctx, host, 3306); err == nil {
			t.Errorf("expected default allowlist to deny %s", host)
		}
	}

	// Custom W7_ALLOW replaces default, and 169.254.0.0/16 is still always denied
	custom, err := ParseAllowlist("10.20.0.0/16:5432, 169.254.169.254:80, db.internal:3306")
	if err != nil {
		t.Fatalf("ParseAllowlist custom failed: %v", err)
	}

	if _, err := custom.Check(ctx, "10.20.1.10", 5432); err != nil {
		t.Errorf("expected custom CIDR:port to allow 10.20.1.10:5432, got %v", err)
	}
	if _, err := custom.Check(ctx, "10.20.1.10", 3306); err == nil {
		t.Errorf("expected custom CIDR:port to deny wrong port 3306")
	}
	if _, err := custom.Check(ctx, "192.168.1.1", 3306); err == nil {
		t.Errorf("expected W7_ALLOW to replace default RFC1918 allowlist")
	}
	if _, err := custom.Check(ctx, "169.254.169.254", 80); err == nil {
		t.Errorf("expected 169.254.169.254 to always be denied even when listed in W7_ALLOW")
	}
}


package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

var (
	linkLocalV4 = netip.MustParsePrefix("169.254.0.0/16")
	defaultNets = []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}
)

type allowRule struct {
	prefix *netip.Prefix
	host   string
	port   int // 0 means any port
}

type Allowlist struct {
	useDefault bool
	rules      []allowRule
}

func ParseAllowlist(raw string) (*Allowlist, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return &Allowlist{useDefault: true}, nil
	}

	parts := strings.Split(trimmed, ",")
	rules := make([]allowRule, 0, len(parts))
	for _, item := range parts {
		entry := strings.TrimSpace(item)
		if entry == "" {
			continue
		}

		hostPart := entry
		port := 0
		if h, p, err := net.SplitHostPort(entry); err == nil {
			hostPart = h
			parsedPort, err := strconv.Atoi(p)
			if err != nil || parsedPort < 1 || parsedPort > 65535 {
				return nil, fmt.Errorf("invalid port in W7_ALLOW entry %q", entry)
			}
			port = parsedPort
		} else {
			// Also support CIDR:port where SplitHostPort might fail if not bracketed
			lastColon := strings.LastIndex(entry, ":")
			if lastColon > 0 && !strings.Contains(entry, "]") && strings.Contains(entry[:lastColon], "/") {
				pStr := entry[lastColon+1:]
				parsedPort, err := strconv.Atoi(pStr)
				if err != nil || parsedPort < 1 || parsedPort > 65535 {
					return nil, fmt.Errorf("invalid port in W7_ALLOW entry %q", entry)
				}
				hostPart = entry[:lastColon]
				port = parsedPort
			}
		}

		hostPart = strings.Trim(strings.TrimSpace(hostPart), "[]")
		if hostPart == "" {
			return nil, fmt.Errorf("empty host in W7_ALLOW entry %q", entry)
		}

		if pfx, err := netip.ParsePrefix(hostPart); err == nil {
			masked := pfx.Masked()
			rules = append(rules, allowRule{prefix: &masked, port: port})
			continue
		}
		if addr, err := netip.ParseAddr(hostPart); err == nil {
			u := addr.Unmap()
			pfx := netip.PrefixFrom(u, u.BitLen())
			rules = append(rules, allowRule{prefix: &pfx, port: port})
			continue
		}

		rules = append(rules, allowRule{host: strings.ToLower(hostPart), port: port})
	}

	if len(rules) == 0 {
		return &Allowlist{useDefault: true}, nil
	}
	return &Allowlist{useDefault: false, rules: rules}, nil
}

func isAlwaysDeniedIP(addr netip.Addr) bool {
	u := addr.Unmap()
	return u.Is4() && linkLocalV4.Contains(u)
}

func isDefaultAllowedIP(addr netip.Addr) bool {
	u := addr.Unmap()
	if isAlwaysDeniedIP(u) {
		return false
	}
	for _, pfx := range defaultNets {
		if pfx.Contains(u) {
			return true
		}
	}
	return false
}

// Check validates target host:port against the allowlist and returns the resolved IP to dial.
// When port is 0 (e.g. ICMP), port restrictions on rules are ignored.
func (a *Allowlist) Check(ctx context.Context, host string, port int) (string, error) {
	if port < 0 || port > 65535 {
		return "", fmt.Errorf("invalid port %d", port)
	}
	cleanHost := strings.Trim(strings.TrimSpace(host), "[]")
	if cleanHost == "" {
		return "", fmt.Errorf("empty host")
	}

	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(cleanHost); err == nil {
		addrs = []netip.Addr{ip.Unmap()}
	} else {
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", cleanHost)
		if err != nil || len(ips) == 0 {
			return "", fmt.Errorf("dns lookup failed for %q", cleanHost)
		}
		for _, ip := range ips {
			addrs = append(addrs, ip.Unmap())
		}
	}

	// Always deny 169.254.0.0/16 regardless of W7_ALLOW.
	for _, addr := range addrs {
		if isAlwaysDeniedIP(addr) {
			return "", fmt.Errorf("target %s (%s) is in denied link-local range 169.254.0.0/16", cleanHost, addr.String())
		}
	}

	if a.useDefault {
		for _, addr := range addrs {
			if isDefaultAllowedIP(addr) {
				return addr.String(), nil
			}
		}
		return "", fmt.Errorf("target %s is not in default loopback/RFC1918 allowlist", cleanHost)
	}

	lowerHost := strings.ToLower(cleanHost)
	for _, rule := range a.rules {
		if port > 0 && rule.port != 0 && rule.port != port {
			continue
		}
		if rule.host != "" && rule.host == lowerHost {
			return addrs[0].String(), nil
		}
		if rule.prefix != nil {
			for _, addr := range addrs {
				if rule.prefix.Contains(addr) {
					return addr.String(), nil
				}
			}
		}
	}

	return "", fmt.Errorf("target %s:%d is not permitted by W7_ALLOW", cleanHost, port)
}


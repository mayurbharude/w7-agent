# w7-agent

`w7-agent` is a lightweight Linux agent that connects to a W7 server to provide
an authenticated network tunnel and host health probes. It never executes
commands, only relays allowlisted TCP and runs fixed probes (HTTP, TCP, and
ICMP).

## Linux installation

Set the server URL and one-time enrollment token, then install the latest
release. The installer verifies the downloaded binary against `checksums.txt`
before installing it as a systemd service.

```sh
export W7_SERVER="https://w7.example.com"
export W7_TOKEN="your-one-time-enrollment-token"
curl -fsSL https://raw.githubusercontent.com/mayurbharude/w7-agent/main/install.sh | sudo -E sh
```

The agent runs as the `w7-agent` system user. To configure runtime options on
Linux, create a systemd override:

```sh
sudo systemctl edit w7-agent
```

Add environment entries under the `[Service]` section, then apply them:

```ini
[Service]
Environment="W7_ALLOW=10.0.0.0/8,192.168.1.10:443"
Environment="W7_METRICS=false"
```

```sh
sudo systemctl daemon-reload
sudo systemctl restart w7-agent
```

## Docker installation

The image is published for `linux/amd64` and `linux/arm64`. Mount a persistent
volume at `/data` to retain enrollment configuration:

```sh
docker volume create w7-agent-data
docker run -d --name w7-agent --restart unless-stopped \
  -e W7_SERVER="https://w7.example.com" \
  -e W7_TOKEN="your-one-time-enrollment-token" \
  -e W7_ALLOW="10.0.0.0/8,192.168.1.10:443" \
  -e W7_METRICS="true" \
  -v w7-agent-data:/data \
  ghcr.io/mayurbharude/w7-agent:latest
```

## Environment variables

| Variable | Purpose |
| --- | --- |
| `W7_SERVER` | W7 server base URL; required with `W7_TOKEN` for initial enrollment. |
| `W7_TOKEN` | One-time enrollment token; exchanged for stored agent credentials. |
| `W7_ALLOW` | Comma-separated hosts, IPs, or CIDRs; entries may include a port. Empty defaults to loopback and RFC1918 networks. |
| `W7_METRICS` | Set to `false` to disable Linux host metrics; enabled by default on Linux. |
| `W7_CAPS` | Optional comma-separated capabilities: `tunnel`, `probe`, `metrics`, `inspect`, `logs`, `users`. Unset preserves current behavior; when set, only listed capabilities are enabled. Unknown names prevent startup. |
| `W7_ENABLE_USERS` | Set to `true` to enable the read-only Users view; alternatively, include `users` in `W7_CAPS`. Users remain disabled by default. |

## Uninstall

For a Linux systemd installation, run:

```sh
curl -fsSL https://raw.githubusercontent.com/mayurbharude/w7-agent/main/install.sh | sudo env UNINSTALL=1 sh
```

For Docker:

```sh
docker rm -f w7-agent
docker volume rm w7-agent-data
```

## Security model

1. Agent identity is established by exchanging a one-time enrollment token for stored credentials.
2. The agent initiates an authenticated WebSocket connection to the configured W7 server.
3. It never executes shell commands, scripts, or arbitrary programs.
4. TCP forwarding is permitted only to destinations allowed by `W7_ALLOW`.
5. Empty `W7_ALLOW` defaults to loopback and private RFC1918 IPv4 networks.
6. IPv4 link-local destinations (`169.254.0.0/16`) are always denied.
7. Probes are fixed HTTP GET, TCP connect, and ICMP checks, subject to the same allowlist.
8. Linux metrics are read from host procfs; disable collection with `W7_METRICS=false`.
9. `W7_CAPS` can disable tunnel forwarding, probes, metrics, and groups of on-demand operations (`inspect`, `logs`, `users`). When unset, current feature behavior is preserved. `W7_METRICS=false` disables metrics even when the `metrics` capability is enabled.
10. User/account and login details are available only when explicitly enabled with `W7_ENABLE_USERS=true` or `users` in `W7_CAPS`; the agent reads `/etc/passwd` and `/etc/group` and uses fixed `last` and `who` commands. It never reads `/etc/shadow`.

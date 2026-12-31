package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

var Version = "0.1.0"

const (
	defaultEnrollDir = "/etc/w7-agent"
	defaultDockerDir = "/data"
)

var capabilityNames = []string{"tunnel", "probe", "metrics", "inspect", "logs", "users", "scan"}

type agentCapabilities struct {
	enabled map[string]bool
}

func parseAgentCapabilities(value string, isSet bool, enableUsers, disableMetrics bool) (agentCapabilities, error) {
	enabled := make(map[string]bool, len(capabilityNames))
	if !isSet {
		for _, name := range capabilityNames {
			if name != "users" && name != "scan" {
				enabled[name] = true
			}
		}
	} else if strings.TrimSpace(value) != "" {
		for _, name := range strings.Split(value, ",") {
			name = strings.TrimSpace(name)
			if !isKnownCapability(name) {
				return agentCapabilities{}, fmt.Errorf("unknown W7_CAPS capability %q", name)
			}
			enabled[name] = true
		}
	}
	if enableUsers {
		enabled["users"] = true
	}
	if disableMetrics {
		delete(enabled, "metrics")
	}
	return agentCapabilities{enabled: enabled}, nil
}

func isKnownCapability(name string) bool {
	for _, known := range capabilityNames {
		if name == known {
			return true
		}
	}
	return false
}

func (c agentCapabilities) has(name string) bool {
	return c.enabled[name]
}

func (c agentCapabilities) names() []string {
	names := make([]string, 0, len(c.enabled))
	for _, name := range capabilityNames {
		if c.has(name) {
			names = append(names, name)
		}
	}
	return names
}

func main() {
	log.SetOutput(os.Stdout)
	log.SetFlags(log.LstdFlags | log.LUTC)

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "version":
		fmt.Printf("w7-agent %s\n", Version)
	case "enroll":
		if err := cmdEnroll(os.Args[2:]); err != nil {
			log.Fatalf("enroll error: %v", err)
		}
	case "run":
		if err := cmdRun(os.Args[2:]); err != nil {
			log.Fatalf("run error: %v", err)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Usage:")
	fmt.Println("  w7-agent enroll --server URL --token TOKEN [--config-dir /etc/w7-agent]")
	fmt.Println("  w7-agent run [--config-dir /etc/w7-agent]")
	fmt.Println("  w7-agent version")
}

func cmdEnroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	server := fs.String("server", "", "W7 server base URL")
	token := fs.String("token", "", "One-time enrollment token")
	configDir := fs.String("config-dir", defaultEnrollDir, "Directory to store agent config")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := enrollAgent(context.Background(), *server, *token, *configDir)
	if err != nil {
		return err
	}
	log.Printf("enrolled successfully (agent_id=%s, config_dir=%s)", cfg.AgentID, *configDir)
	return nil
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	configDir := fs.String("config-dir", "", "Directory containing config.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	capsValue, capsSet := os.LookupEnv("W7_CAPS")
	caps, err := parseAgentCapabilities(
		capsValue,
		capsSet,
		strings.EqualFold(strings.TrimSpace(os.Getenv("W7_ENABLE_USERS")), "true"),
		strings.EqualFold(strings.TrimSpace(os.Getenv("W7_METRICS")), "false"),
	)
	if err != nil {
		return err
	}

	envServer := os.Getenv("W7_SERVER")
	envToken := os.Getenv("W7_TOKEN")

	dir := *configDir
	if dir == "" {
		if envServer != "" && envToken != "" {
			dir = defaultDockerDir
		} else {
			dir = defaultEnrollDir
		}
	}

	cfg, err := loadConfig(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && envServer != "" && envToken != "" {
			log.Printf("no config found in %s; enrolling automatically via W7_SERVER", dir)
			cfg, err = enrollAgent(context.Background(), envServer, envToken, dir)
			if err != nil {
				return err
			}
			log.Printf("enrolled successfully (agent_id=%s)", cfg.AgentID)
		} else {
			return fmt.Errorf("load config from %s: %w", dir, err)
		}
	}

	allowlist, err := ParseAllowlist(os.Getenv("W7_ALLOW"))
	if err != nil {
		return fmt.Errorf("parse W7_ALLOW: %w", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	runTunnelLoop(ctx, cfg, allowlist, caps)
	log.Printf("agent stopped")
	return nil
}

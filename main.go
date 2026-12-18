package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

var Version = "0.1.0"

const (
	defaultEnrollDir = "/etc/w7-agent"
	defaultDockerDir = "/data"
)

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

	runTunnelLoop(ctx, cfg, allowlist)
	log.Printf("agent stopped")
	return nil
}


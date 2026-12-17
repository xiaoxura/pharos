package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/xiaoxura/pharos/internal/agent"
	"github.com/xiaoxura/pharos/internal/config"
	"github.com/xiaoxura/pharos/internal/version"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-v", "--version":
			fmt.Printf("pharos-agent %s (%s)\n", version.AgentVersion, version.Commit)
			return
		case "update":
			if err := runAgentUpdate(os.Args[2:]); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				os.Exit(1)
			}
			return
		case "help", "-h", "--help":
			printAgentUsage()
			return
		}
	}

	fs := flag.NewFlagSet("pharos-agent", flag.ExitOnError)
	cfgPath := fs.String("config", "", "path to config.yml (defaults to config.yml next to binary)")
	hostFlag := fs.String("host", "", "controller host")
	portFlag := fs.Int("port", 0, "controller port")
	tlsFlag := fs.Bool("tls", false, "connect using wss/https")
	idFlag := fs.String("id", "", "agent node id")
	tokenFlag := fs.String("token", "", "agent auth token")
	intervalFlag := fs.Int("interval", 0, "report interval in seconds")
	autoUpdateFlag := fs.Bool("auto-update", false, "enable periodic self-update")
	updateSourceFlag := fs.String("update-source", "", "update source: auto | controller | github")
	updateMirrorFlag := fs.String("update-mirror", "", "optional https:// GitHub mirror prefix")
	_ = fs.Parse(os.Args[1:])

	cfg, _, err := config.LoadAgentConfig(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if *hostFlag != "" {
		cfg.Server.Host = *hostFlag
	}
	if *portFlag > 0 {
		cfg.Server.Port = *portFlag
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "tls" {
			cfg.Server.TLS = *tlsFlag
		}
		if f.Name == "auto-update" {
			cfg.Agent.AutoUpdate = *autoUpdateFlag
		}
	})
	if *idFlag != "" {
		cfg.Agent.ID = *idFlag
	}
	if *tokenFlag != "" {
		cfg.Agent.Token = *tokenFlag
	}
	if *intervalFlag > 0 {
		cfg.Report.IntervalSec = *intervalFlag
	}
	if *updateSourceFlag != "" {
		cfg.Agent.UpdateSource = *updateSourceFlag
	}
	if *updateMirrorFlag != "" {
		cfg.Agent.UpdateMirror = *updateMirrorFlag
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runner := agent.NewRunner(cfg, logger)
	if err := runner.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printAgentUsage() {
	fmt.Println(`Pharos Agent - Lightweight Monitoring Agent

Usage:
  pharos-agent [flags]           Start the monitoring agent
  pharos-agent update [flags]    Update pharos-agent binary and restart service
  pharos-agent version           Print agent version

Update flags:
  --config <PATH>                Path to config.yml (defaults to config.yml beside binary)
  --source <auto|controller|github>  Download source (default: from config.yml or auto)
  --mirror <URL>                 Optional https:// GitHub mirror prefix (e.g. https://gh-proxy.org/)
  --force                        Reinstall even if already at latest version
  --allow-http                   Allow downloading from a plain HTTP controller
  --no-restart                   Replace binary without restarting pharos-agent.service`)
}

func runAgentUpdate(args []string) error {
	fs := flag.NewFlagSet("pharos-agent update", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "path to config.yml")
	source := fs.String("source", "", "download source: auto | controller | github")
	mirror := fs.String("mirror", "", "optional https:// GitHub mirror prefix")
	force := fs.Bool("force", false, "reinstall even if already at latest version")
	allowHTTP := fs.Bool("allow-http", false, "allow downloading from plain HTTP controller")
	noRestart := fs.Bool("no-restart", false, "replace binary without restarting systemd service")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, _, err := config.LoadAgentConfig(*cfgPath)
	if err != nil {
		// Allow `--source github` even without a config.yml
		if strings.EqualFold(strings.TrimSpace(*source), "github") {
			cfg = config.DefaultAgentConfig()
		} else {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return agent.RunManualUpdate(ctx, agent.ManualUpdateOptions{
		Config:    cfg,
		Source:    *source,
		Mirror:    *mirror,
		Force:     *force,
		AllowHTTP: *allowHTTP,
		NoRestart: *noRestart,
		Out:       os.Stdout,
	})
}

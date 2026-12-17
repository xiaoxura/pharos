package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/xiaoxura/pharos/internal/agent"
	"github.com/xiaoxura/pharos/internal/config"
	"github.com/xiaoxura/pharos/internal/version"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "-v" || os.Args[1] == "--version") {
		fmt.Printf("pharos-agent %s (%s)\n", version.AgentVersion, version.Commit)
		return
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

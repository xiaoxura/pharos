package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/xiaoxura/pharos/internal/agent"
	"github.com/xiaoxura/pharos/internal/config"
	"github.com/xiaoxura/pharos/internal/server"
	"github.com/xiaoxura/pharos/internal/store"
	"github.com/xiaoxura/pharos/internal/version"
	"github.com/xiaoxura/pharos/web"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "server":
		if err := runServer(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "agent":
		if err := runAgent(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "mcp":
		if err := runMCPBridge(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Printf("pharos %s (%s)\n", version.Version, version.Commit)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Pharos - Lightweight Server Probe

Usage:
  pharos server [flags]    Start the controller server and web dashboard
  pharos agent  [flags]    Start the monitoring agent on a target server
  pharos mcp    [flags]    Run a local MCP stdio bridge to a Pharos server
  pharos version           Print version information`)
}

func runServer(args []string) error {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "path to config.yml (optional, defaults to config.yml next to binary)")
	hostFlag := fs.String("host", "", "override listen host")
	portFlag := fs.Int("port", 0, "override listen port")
	dataDirFlag := fs.String("data-dir", "", "override data directory (defaults to pharos-data beside binary)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, loadedPath, err := config.LoadServerConfig(*cfgPath)
	if err != nil {
		return err
	}
	if *hostFlag != "" {
		cfg.Server.Host = *hostFlag
	}
	if *portFlag > 0 {
		cfg.Server.Port = *portFlag
	}

	paths, err := config.EnsureDataDirs(*dataDirFlag)
	if err != nil {
		return err
	}

	logger, closeLog := buildLogger(cfg.Log.Level, filepath.Join(paths.Logs, "server.log"))
	defer closeLog()

	dbPath := filepath.Join(paths.DB, "pharos.db")
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	staticFS, err := web.DistFS()
	if err != nil {
		return err
	}

	srv := server.New(st, logger, staticFS)
	exeDir, _ := config.ExecutableDir()
	srv.SetAgentAssetDirs(paths.Agents, exeDir)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv.StartBackground(ctx)

	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	init, _ := st.IsInitialized(ctx)
	logger.Info("pharos server starting",
		"addr", addr,
		"data_dir", paths.Root,
		"db", dbPath,
		"config", loadedPath,
		"initialized", init,
	)

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

func runAgent(args []string) error {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "path to config.yml (optional)")
	hostFlag := fs.String("host", "", "controller host")
	portFlag := fs.Int("port", 0, "controller port")
	tlsFlag := fs.Bool("tls", false, "connect using wss/https")
	idFlag := fs.String("id", "", "agent node id")
	tokenFlag := fs.String("token", "", "agent auth token")
	intervalFlag := fs.Int("interval", 0, "report interval in seconds")
	autoUpdateFlag := fs.Bool("auto-update", false, "enable periodic self-update")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, _, err := config.LoadAgentConfig(*cfgPath)
	if err != nil {
		return err
	}
	if *hostFlag != "" {
		cfg.Server.Host = *hostFlag
	}
	if *portFlag > 0 {
		cfg.Server.Port = *portFlag
	}
	// Only override booleans if explicitly passed.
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
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runner := agent.NewRunner(cfg, logger)
	return runner.Run(ctx)
}

func buildLogger(levelStr string, logFile string) (*slog.Logger, func()) {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	var w io.Writer = os.Stdout
	closeFn := func() {}
	if logFile != "" {
		if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			w = io.MultiWriter(os.Stdout, f)
			closeFn = func() { _ = f.Close() }
		}
	}

	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})), closeFn
}

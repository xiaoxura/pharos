package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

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
	case "update":
		if err := runControllerUpdate(os.Args[2:]); err != nil {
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
  pharos update [flags]    Update controller binary from GitHub Releases (supports --mirror)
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
	srv.SetBackupDir(paths.Backups)
	srv.SetTrustedProxies(cfg.Server.TrustedProxies)
	srv.SetClientIPHeader(cfg.Server.ClientIPHeader)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var restartRequested atomic.Bool
	srv.SetSelfRestartHandler(func() {
		restartRequested.Store(true)
		stop()
	})

	init, _ := st.IsInitialized(ctx)
	if !init {
		setupToken, err := resolveSetupToken(os.Getenv("PHAROS_SETUP_TOKEN"), cfg.Server.SetupToken)
		if err != nil {
			return fmt.Errorf("generate setup token: %w", err)
		}
		if setupToken != "" {
			srv.SetSetupToken(setupToken)
			logger.Warn("first-run setup protection enabled; use this one-time setup token in the web setup wizard", "setup_token", setupToken)
		} else {
			logger.Warn("first-run setup protection DISABLED by setup_token=disabled; anyone who can reach this server can create the admin account")
		}
	}

	srv.StartBackground(ctx)

	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	logger.Info("pharos server starting",
		"addr", addr,
		"data_dir", paths.Root,
		"db", dbPath,
		"config", loadedPath,
		"initialized", init,
	)

	tlsCert, tlsKey := strings.TrimSpace(cfg.TLS.CertFile), strings.TrimSpace(cfg.TLS.KeyFile)
	acmeDomain := strings.TrimSpace(cfg.TLS.AcmeDomain)
	if (tlsCert == "") != (tlsKey == "") {
		return errors.New("tls.cert_file and tls.key_file must both be set")
	}

	var domains []string
	domainSet := make(map[string]bool)
	if acmeDomain != "" {
		for _, d := range strings.Split(acmeDomain, ",") {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
				domains = append(domains, d)
				domainSet[d] = true
			}
		}
		if len(domains) == 0 {
			return errors.New("tls.acme_domain must contain at least one valid domain")
		}
		if cfg.Server.Port != 443 {
			logger.Warn("acme enabled on non-443 port; Let's Encrypt TLS-ALPN requires 443 and HTTP-01 requires :80", "port", cfg.Server.Port)
		}
	}

	var redirectServer *http.Server
	if len(domains) > 0 {
		mgr := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(domains...),
			Email:      strings.TrimSpace(cfg.TLS.AcmeEmail),
			Cache:      autocert.DirCache(paths.Certs),
		}
		httpSrv.TLSConfig = mgr.TLSConfig()
		redirectServer = &http.Server{
			Addr: ":80",
			Handler: mgr.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				reqHost := req.Host
				if h, _, err := net.SplitHostPort(reqHost); err == nil {
					reqHost = h
				}
				reqHost = strings.ToLower(strings.TrimSpace(reqHost))
				if !domainSet[reqHost] {
					http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
					return
				}
				targetHost := reqHost
				if cfg.Server.Port != 443 {
					targetHost = net.JoinHostPort(reqHost, strconv.Itoa(cfg.Server.Port))
				}
				http.Redirect(w, req, "https://"+targetHost+req.URL.RequestURI(), http.StatusMovedPermanently)
			})),
			ReadHeaderTimeout: 10 * time.Second,
		}
	}

	errCh := make(chan error, 1)
	go func() {
		var err error
		switch {
		case redirectServer != nil:
			go func() {
				if serr := redirectServer.ListenAndServe(); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
					logger.Warn("acme HTTP-01 challenge listener on :80 failed (TLS-ALPN may still work)", "err", serr)
				}
			}()
			logger.Info("acme tls enabled", "domains", strings.Join(domains, ","))
			err = httpSrv.ListenAndServeTLS("", "")
		case tlsCert != "" && tlsKey != "":
			logger.Info("https enabled", "cert_file", tlsCert, "key_file", tlsKey)
			err = httpSrv.ListenAndServeTLS(tlsCert, tlsKey)
		default:
			err = httpSrv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if redirectServer != nil {
			_ = redirectServer.Shutdown(shutCtx)
		}
		err := httpSrv.Shutdown(shutCtx)
		if restartRequested.Load() {
			_ = st.Close()
			if os.Getenv("INVOCATION_ID") != "" {
				// Running under systemd: clean exit lets systemd Restart=always start the updated binary.
				logger.Info("self-update complete, exiting for systemd restart")
				return nil
			}
			logger.Info("self-update complete, re-executing updated binary")
			return execSelf()
		}
		return err
	case err := <-errCh:
		if redirectServer != nil {
			_ = redirectServer.Close()
		}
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

// setupTokenDisabled is the explicit opt-out value for first-run setup protection.
const setupTokenDisabled = "disabled"

// resolveSetupToken picks the first-run setup token: PHAROS_SETUP_TOKEN wins over
// server.setup_token; when neither is set a random one-time token is generated.
// Protection is always on (even on loopback, which is the usual reverse-proxy
// setup and still reachable from the internet through the proxy) unless the
// operator explicitly sets the value to "disabled", in which case "" is returned.
func resolveSetupToken(envVal, cfgVal string) (string, error) {
	token := strings.TrimSpace(envVal)
	if token == "" {
		token = strings.TrimSpace(cfgVal)
	}
	if strings.EqualFold(token, setupTokenDisabled) {
		return "", nil
	}
	if token != "" {
		return token, nil
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

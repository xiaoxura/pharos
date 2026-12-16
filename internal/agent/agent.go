package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/config"
	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/version"
)

type Runner struct {
	cfg       config.AgentConfig
	collector *Collector
	logger    *slog.Logger
}

func NewRunner(cfg config.AgentConfig, logger *slog.Logger) *Runner {
	return &Runner{
		cfg:       cfg,
		collector: NewCollector(),
		logger:    logger,
	}
}

func (r *Runner) wsURL() string {
	scheme := "ws"
	if r.cfg.Server.TLS {
		scheme = "wss"
	}
	u := url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(r.cfg.Server.Host, strconv.Itoa(r.cfg.Server.Port)),
		Path:   "/api/agent/ws",
	}
	return u.String()
}

// Run loops indefinitely with exponential backoff until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) error {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return nil
		}

		connectedAt := time.Now()
		err := r.runSession(ctx)
		if ctx.Err() != nil {
			return nil
		}

		// Reset backoff if the session stayed connected long enough.
		if time.Since(connectedAt) > 20*time.Second {
			backoff = time.Second
		}

		r.logger.Warn("agent disconnected, reconnecting", "err", err, "backoff", backoff.String())
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (r *Runner) runSession(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	headers := http.Header{}
	headers.Set("X-Agent-ID", r.cfg.Agent.ID)
	headers.Set("X-Agent-Token", r.cfg.Agent.Token)

	endpoint := r.wsURL()
	conn, resp, err := websocket.Dial(dialCtx, endpoint, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		if resp != nil {
			return fmt.Errorf("dial %s (http %d): %w", endpoint, resp.StatusCode, err)
		}
		return fmt.Errorf("dial %s: %w", endpoint, err)
	}
	defer func() {
		_ = conn.Close(websocket.StatusNormalClosure, "shutdown")
	}()

	r.logger.Info("agent connected", "server", endpoint, "agent_id", r.cfg.Agent.ID)

	// Send initial host info.
	hostInfo := r.collector.CollectHostInfo(ctx, version.Version)
	if err := writeJSON(ctx, conn, model.AgentMessage{
		Type:     "hello",
		HostInfo: &hostInfo,
	}); err != nil {
		return fmt.Errorf("send hello: %w", err)
	}

	// Send first metric sample immediately so dashboard reflects live data right away.
	first := r.collector.Collect(ctx)
	if err := writeJSON(ctx, conn, model.AgentMessage{
		Type:    "metrics",
		Metrics: &first,
	}); err != nil {
		return fmt.Errorf("send initial metrics: %w", err)
	}

	readErrCh := make(chan error, 1)
	go func() {
		for {
			_, _, err := conn.Read(ctx)
			if err != nil {
				readErrCh <- err
				return
			}
		}
	}()

	interval := time.Duration(r.cfg.Report.IntervalSec) * time.Second
	metricTicker := time.NewTicker(interval)
	defer metricTicker.Stop()

	hostInfoTicker := time.NewTicker(10 * time.Minute)
	defer hostInfoTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErrCh:
			return fmt.Errorf("connection closed: %w", err)
		case <-metricTicker.C:
			snap := r.collector.Collect(ctx)
			if err := writeJSON(ctx, conn, model.AgentMessage{
				Type:    "metrics",
				Metrics: &snap,
			}); err != nil {
				return fmt.Errorf("send metrics: %w", err)
			}
		case <-hostInfoTicker.C:
			hi := r.collector.CollectHostInfo(ctx, version.Version)
			if err := writeJSON(ctx, conn, model.AgentMessage{
				Type:     "hello",
				HostInfo: &hi,
			}); err != nil {
				return fmt.Errorf("send host_info: %w", err)
			}
		}
	}
}

func writeJSON(ctx context.Context, conn *websocket.Conn, msg model.AgentMessage) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, payload)
}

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
	"sync"
	"sync/atomic"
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
	updating  atomic.Bool
}

func NewRunner(cfg config.AgentConfig, logger *slog.Logger) *Runner {
	return &Runner{
		cfg:       cfg,
		collector: NewCollectorWithOptions(cfg.Report.NetInterfaces, cfg.Report.IgnoreInterfaces),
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
	r.startAutoUpdater(ctx)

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

// maxServerMessageBytes caps a single message from the controller. coder/websocket
// defaults to 32 KiB, which a "probes" list exceeds at roughly 120-150 targets;
// the read then fails, the agent reconnects, receives the same list again and
// loops forever. The controller already accepts 1 MiB from agents.
const maxServerMessageBytes = 4 << 20

func dialServer(ctx context.Context, endpoint string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	conn, resp, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		return nil, resp, err
	}
	conn.SetReadLimit(maxServerMessageBytes)
	return conn, resp, nil
}

func (r *Runner) runSession(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	headers := http.Header{}
	headers.Set("X-Agent-ID", r.cfg.Agent.ID)
	headers.Set("X-Agent-Token", r.cfg.Agent.Token)

	endpoint := r.wsURL()
	conn, resp, err := dialServer(dialCtx, endpoint, headers)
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

	var writeMu sync.Mutex
	sendMsg := func(msg model.AgentMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeJSON(ctx, conn, msg)
	}

	// Send initial host info immediately so node appears online without waiting for public IP lookup.
	hostInfo := r.collector.CollectHostInfo(ctx, version.AgentVersion)
	if err := sendMsg(model.AgentMessage{
		Type:     "hello",
		HostInfo: &hostInfo,
	}); err != nil {
		return fmt.Errorf("send hello: %w", err)
	}

	// Send first metric sample immediately so dashboard reflects live data right away.
	first := r.collector.Collect(ctx)
	if err := sendMsg(model.AgentMessage{
		Type:    "metrics",
		Metrics: &first,
	}); err != nil {
		return fmt.Errorf("send initial metrics: %w", err)
	}

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	var pubMu sync.RWMutex
	var cachedPub PublicNetInfo

	refreshPublicNet := func() {
		netInfo := DetectPublicNet(sessionCtx)
		if sessionCtx.Err() != nil {
			return
		}
		pubMu.Lock()
		if netInfo.IPv4 != "" {
			cachedPub.IPv4 = netInfo.IPv4
		}
		if netInfo.IPv6 != "" {
			cachedPub.IPv6 = netInfo.IPv6
		}
		if netInfo.CountryCode != "" {
			cachedPub.CountryCode = netInfo.CountryCode
		}
		cur := cachedPub
		pubMu.Unlock()

		if cur.IPv4 == "" && cur.IPv6 == "" && cur.CountryCode == "" {
			return
		}
		hi := r.collector.CollectHostInfo(sessionCtx, version.AgentVersion)
		hi.PublicIPv4 = cur.IPv4
		hi.PublicIPv6 = cur.IPv6
		hi.GeoCountryCode = cur.CountryCode
		_ = sendMsg(model.AgentMessage{
			Type:     "hello",
			HostInfo: &hi,
		})
	}

	go refreshPublicNet()

	prober := NewProbeScheduler()
	go prober.Run(sessionCtx, func(results []model.ProbeResult) {
		_ = sendMsg(model.AgentMessage{
			Type:         "probe_results",
			ProbeResults: results,
		})
	})

	readErrCh := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				readErrCh <- err
				return
			}
			var srvMsg model.ServerMessage
			if json.Unmarshal(data, &srvMsg) == nil {
				switch srvMsg.Type {
				case "probes":
					prober.SetTargets(srvMsg.Probes)
				case "update":
					go r.triggerUpdate(ctx, true, srvMsg.Source)
				}
			}
		}
	}()

	interval := time.Duration(r.cfg.Report.IntervalSec) * time.Second
	metricTicker := time.NewTicker(interval)
	defer metricTicker.Stop()

	// Send lightweight keepalive pings whenever the reporting interval could approach
	// or exceed the server's offline threshold (minimum configurable threshold is 10s).
	var pingCh <-chan time.Time
	if interval >= 8*time.Second {
		pingTicker := time.NewTicker(5 * time.Second)
		defer pingTicker.Stop()
		pingCh = pingTicker.C
	}

	hostInfoTicker := time.NewTicker(30 * time.Minute)
	defer hostInfoTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErrCh:
			return fmt.Errorf("connection closed: %w", err)
		case <-pingCh:
			if err := sendMsg(model.AgentMessage{Type: "ping"}); err != nil {
				return fmt.Errorf("send ping: %w", err)
			}
		case <-metricTicker.C:
			snap := r.collector.Collect(ctx)
			if err := sendMsg(model.AgentMessage{
				Type:    "metrics",
				Metrics: &snap,
			}); err != nil {
				return fmt.Errorf("send metrics: %w", err)
			}
		case <-hostInfoTicker.C:
			go refreshPublicNet()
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

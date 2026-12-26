package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

const (
	persistIntervalSec       = 10
	maxAgentClockSkewFuture  = 60
	maxAgentClockSkewPastSec = 300
)

func clampAgentTimestamp(ts, nowUnix int64) int64 {
	if ts <= 0 || ts > nowUnix+maxAgentClockSkewFuture || ts < nowUnix-maxAgentClockSkewPastSec {
		return nowUnix
	}
	return ts
}

type liveAgent struct {
	nodeID        string
	conn          *websocket.Conn
	writeMu       sync.Mutex
	connectedAt   time.Time
	lastSeen      time.Time
	lastPersisted int64
	latest        *model.MetricSnapshot
	hostInfo      *model.HostInfo
}

func (la *liveAgent) writeMsg(ctx context.Context, msg model.ServerMessage) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	la.writeMu.Lock()
	defer la.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return la.conn.Write(wctx, websocket.MessageText, payload)
}

type Hub struct {
	store  *store.Store
	logger *slog.Logger

	offlineThresholdSec atomic.Int64

	mu      sync.RWMutex
	agents  map[string]*liveAgent
	latest  map[string]*model.MetricSnapshot // survives brief disconnects
	traffic map[string]*store.TrafficState   // real-time per-node cycle traffic state

	probeCacheMu    sync.Mutex
	probeCache      map[string]*model.NodeProbeSummary
	probeCacheNodes map[string]struct{}
	probeCacheAt    time.Time
	probeCacheVer   uint64
}

func NewHub(st *store.Store, logger *slog.Logger) *Hub {
	h := &Hub{
		store:   st,
		logger:  logger,
		agents:  make(map[string]*liveAgent),
		latest:  make(map[string]*model.MetricSnapshot),
		traffic: make(map[string]*store.TrafficState),
	}
	sec := int64(45)
	if cfg, err := st.GetSettings(context.Background()); err == nil && cfg.OfflineThresholdSec >= 10 {
		sec = int64(cfg.OfflineThresholdSec)
	}
	h.offlineThresholdSec.Store(sec)
	return h
}

func (h *Hub) SetOfflineThreshold(sec int) {
	if sec < 10 {
		sec = 10
	}
	if sec > 300 {
		sec = 300
	}
	h.offlineThresholdSec.Store(int64(sec))
}

func (h *Hub) OfflineThreshold() time.Duration {
	sec := h.offlineThresholdSec.Load()
	if sec < 10 {
		sec = 45
	}
	return time.Duration(sec) * time.Second
}

func (h *Hub) ensureTrafficLoaded(ctx context.Context, nodeID string) {
	h.mu.RLock()
	_, ok := h.traffic[nodeID]
	h.mu.RUnlock()
	if ok {
		return
	}
	ts, err := h.store.GetTrafficState(ctx, nodeID)
	if err != nil {
		return
	}
	h.mu.Lock()
	if _, exists := h.traffic[nodeID]; !exists {
		cp := ts
		h.traffic[nodeID] = &cp
	}
	h.mu.Unlock()
}

// ReloadTraffic refreshes a node's traffic rules/calibration from SQLite while keeping latest raw NIC baselines.
func (h *Hub) ReloadTraffic(ctx context.Context, nodeID string) {
	ts, err := h.store.GetTrafficState(ctx, nodeID)
	if err != nil {
		return
	}
	h.mu.Lock()
	if prev, ok := h.traffic[nodeID]; ok {
		if ts.Version < prev.Version {
			h.mu.Unlock()
			return
		}
		if prev.LastRawIn > 0 || prev.LastRawOut > 0 {
			ts.LastRawIn = prev.LastRawIn
			ts.LastRawOut = prev.LastRawOut
		}
	}
	cp := ts
	h.traffic[nodeID] = &cp
	h.mu.Unlock()
}

func (h *Hub) HandleAgent(ctx context.Context, nodeID string, conn *websocket.Conn, peerIP string) {
	now := time.Now()
	la := &liveAgent{
		nodeID:      nodeID,
		conn:        conn,
		connectedAt: now,
		lastSeen:    now,
	}

	h.ensureTrafficLoaded(ctx, nodeID)

	h.mu.Lock()
	prev := h.agents[nodeID]
	h.agents[nodeID] = la
	h.mu.Unlock()
	if prev != nil {
		closeAgentConnAsync(prev.conn, websocket.StatusNormalClosure, "replaced by new connection")
	}

	h.logger.Info("agent connected", "node_id", nodeID)

	// Push current active probe targets assigned to this node right after connect.
	go func() {
		pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if targets, err := h.store.ListProbeTargetsForNode(pctx, nodeID, true); err == nil {
			_ = la.writeMsg(pctx, model.ServerMessage{Type: "probes", Probes: targets})
		}
	}()

	defer func() {
		var flushCopy *store.TrafficState
		h.mu.Lock()
		if cur, ok := h.agents[nodeID]; ok && cur == la {
			delete(h.agents, nodeID)
		}
		if ts, ok := h.traffic[nodeID]; ok {
			cp := *ts
			flushCopy = &cp
		}
		h.mu.Unlock()

		if flushCopy != nil {
			fctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := h.store.SaveTrafficState(fctx, nodeID, *flushCopy); errors.Is(err, store.ErrStaleTrafficState) {
				h.ReloadTraffic(fctx, nodeID)
			}
			cancel()
		}

		_ = conn.Close(websocket.StatusNormalClosure, "closed")
		h.logger.Info("agent disconnected", "node_id", nodeID)
	}()

	conn.SetReadLimit(1 << 20) // 1 MiB

	for {
		readCtx, cancel := context.WithTimeout(ctx, h.OfflineThreshold())
		_, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			return
		}

		var msg model.AgentMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			h.logger.Warn("invalid agent message", "node_id", nodeID, "err", err)
			continue
		}

		now := time.Now()
		switch msg.Type {
		case "hello":
			if msg.HostInfo != nil {
				hi := *msg.HostInfo
				// Preserve previously detected public IPs/country if this hello didn't carry them yet.
				h.mu.Lock()
				if h.agents[nodeID] != la {
					// Replaced, disconnected (token rotated / node deleted) or runtime reset.
					h.mu.Unlock()
					return
				}
				if la.hostInfo != nil {
					if hi.PublicIPv4 == "" {
						hi.PublicIPv4 = la.hostInfo.PublicIPv4
					}
					if hi.PublicIPv6 == "" {
						hi.PublicIPv6 = la.hostInfo.PublicIPv6
					}
					if hi.GeoCountryCode == "" {
						hi.GeoCountryCode = la.hostInfo.GeoCountryCode
					}
				}
				applyPeerIPFallback(&hi, peerIP)
				la.hostInfo = &hi
				la.lastSeen = now
				h.mu.Unlock()
				if err := h.store.UpdateNodeHostInfo(ctx, nodeID, hi); err != nil {
					h.logger.Error("update host info failed", "node_id", nodeID, "err", err)
				}
			}
		case "metrics":
			if msg.Metrics != nil {
				snap := *msg.Metrics
				snap.Timestamp = clampAgentTimestamp(snap.Timestamp, now.Unix())
				shouldPersist := false
				var trafficToSave *store.TrafficState

				h.mu.Lock()
				if h.agents[nodeID] != la {
					h.mu.Unlock()
					return
				}
				la.latest = &snap
				la.lastSeen = now
				h.latest[nodeID] = &snap

				if ts, ok := h.traffic[nodeID]; ok {
					ts.ApplySample(now, snap.NetInTotal, snap.NetOutTotal)
					if snap.Timestamp-la.lastPersisted >= persistIntervalSec {
						cp := *ts
						trafficToSave = &cp
					}
				}

				if snap.Timestamp-la.lastPersisted >= persistIntervalSec {
					la.lastPersisted = snap.Timestamp
					shouldPersist = true
				}
				h.mu.Unlock()

				if shouldPersist {
					if err := h.store.InsertMetric(ctx, nodeID, snap); err != nil {
						h.logger.Error("insert metric failed", "node_id", nodeID, "err", err)
					}
					if trafficToSave != nil {
						if err := h.store.SaveTrafficState(ctx, nodeID, *trafficToSave); errors.Is(err, store.ErrStaleTrafficState) {
							h.ReloadTraffic(ctx, nodeID)
						} else if err != nil {
							h.logger.Error("save traffic state failed", "node_id", nodeID, "err", err)
						}
					}
					_ = h.store.TouchNodeLastSeen(ctx, nodeID, snap.Timestamp)
				}
			}
		case "probe_results":
			if len(msg.ProbeResults) > 0 {
				sanitized := make([]model.ProbeResult, len(msg.ProbeResults))
				nowUnix := now.Unix()
				for i, r := range msg.ProbeResults {
					r.Timestamp = clampAgentTimestamp(r.Timestamp, nowUnix)
					sanitized[i] = r
				}
				if err := h.store.InsertProbeResults(ctx, nodeID, sanitized); err != nil {
					h.logger.Error("insert probe results failed", "node_id", nodeID, "err", err)
				} else {
					h.InvalidateProbeCache()
				}
			}
		case "ping":
			h.mu.Lock()
			if h.agents[nodeID] != la {
				h.mu.Unlock()
				return
			}
			la.lastSeen = now
			h.mu.Unlock()
			_ = la.writeMsg(ctx, model.ServerMessage{Type: "pong"})
		}
	}
}

// BroadcastProbes pushes each online agent its latest assigned enabled probe targets.
func (h *Hub) BroadcastProbes(ctx context.Context) {
	h.InvalidateProbeCache()
	allTargets, err := h.store.ListProbeTargets(ctx, true)
	if err != nil {
		return
	}
	h.mu.RLock()
	conns := make([]*liveAgent, 0, len(h.agents))
	for _, la := range h.agents {
		conns = append(conns, la)
	}
	h.mu.RUnlock()

	for _, la := range conns {
		nodeTargets := make([]model.ProbeTarget, 0, len(allTargets))
		for _, t := range allTargets {
			if t.AppliesToNode(la.nodeID) {
				t.NodeIDs = nil
				nodeTargets = append(nodeTargets, t)
			}
		}
		msg := model.ServerMessage{Type: "probes", Probes: nodeTargets}
		go func(a *liveAgent, m model.ServerMessage) {
			pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = a.writeMsg(pctx, m)
		}(la, msg)
	}
}

// TriggerNodeUpdate sends an immediate update command to one connected agent.
// source optionally overrides the agent's configured update_source ("auto" | "controller" | "github").
// Returns false if the node is currently offline.
func (h *Hub) TriggerNodeUpdate(nodeID, source string) bool {
	now := time.Now()
	threshold := h.OfflineThreshold()

	h.mu.RLock()
	la, ok := h.agents[nodeID]
	online := ok && la != nil && la.conn != nil && now.Sub(la.lastSeen) <= threshold
	h.mu.RUnlock()

	if !online {
		return false
	}

	msg := model.ServerMessage{Type: "update", Source: source}
	go func(a *liveAgent) {
		pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.writeMsg(pctx, msg)
	}(la)
	return true
}

// TriggerUpdateAll sends an immediate update command to online agents.
// When onlyOutdated is true, agents already at or newer than currentVer are skipped.
func (h *Hub) TriggerUpdateAll(onlyOutdated bool, currentVer, source string) (sent []string, skipped int) {
	now := time.Now()
	threshold := h.OfflineThreshold()
	cleanCur := strings.TrimPrefix(strings.TrimSpace(currentVer), "v")

	type target struct {
		id string
		la *liveAgent
	}
	h.mu.RLock()
	var targets []target
	for id, la := range h.agents {
		if la == nil || la.conn == nil || now.Sub(la.lastSeen) > threshold {
			continue
		}
		if onlyOutdated && cleanCur != "" && la.hostInfo != nil {
			agentVer := strings.TrimPrefix(strings.TrimSpace(la.hostInfo.AgentVersion), "v")
			if agentVer != "" && !compareSemver(cleanCur, agentVer) {
				skipped++
				continue
			}
		}
		targets = append(targets, target{id: id, la: la})
	}
	h.mu.RUnlock()

	msg := model.ServerMessage{Type: "update", Source: source}
	sent = make([]string, 0, len(targets))
	for _, t := range targets {
		sent = append(sent, t.id)
		go func(a *liveAgent) {
			pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = a.writeMsg(pctx, msg)
		}(t.la)
	}
	return sent, skipped
}

// ResetRuntime closes all live agent connections and clears in-memory caches.
// Used after a database restore so agents reconnect and re-authenticate.
func (h *Hub) ResetRuntime(ctx context.Context) {
	h.mu.Lock()
	conns := make([]*liveAgent, 0, len(h.agents))
	for _, la := range h.agents {
		conns = append(conns, la)
	}
	h.agents = make(map[string]*liveAgent)
	h.latest = make(map[string]*model.MetricSnapshot)
	h.traffic = make(map[string]*store.TrafficState)
	h.mu.Unlock()
	h.InvalidateProbeCache()

	if cfg, err := h.store.GetSettings(ctx); err == nil {
		h.SetOfflineThreshold(cfg.OfflineThresholdSec)
	}
	for _, la := range conns {
		closeAgentConnAsync(la.conn, websocket.StatusPolicyViolation, "database restored")
	}
}

func (h *Hub) DisconnectNode(nodeID string) {
	h.mu.Lock()
	la := h.agents[nodeID]
	delete(h.agents, nodeID)
	delete(h.latest, nodeID)
	delete(h.traffic, nodeID)
	h.mu.Unlock()
	h.InvalidateProbeCache()
	if la != nil {
		closeAgentConnAsync(la.conn, websocket.StatusPolicyViolation, "token rotated or node deleted")
	}
}

// closeAgentConnAsync runs the WebSocket close handshake off the caller's
// goroutine. Close waits for the peer's close frame (up to ~10s with
// coder/websocket), so it must never run while h.mu is held: that would stall
// every dashboard request and all agent ingestion, and a peer that never answers
// close frames could keep the controller frozen by reconnecting repeatedly.
func closeAgentConnAsync(c *websocket.Conn, code websocket.StatusCode, reason string) {
	if c == nil {
		return
	}
	go func() { _ = c.Close(code, reason) }()
}

func (h *Hub) BuildOverviews(ctx context.Context, includePrivate bool) ([]model.NodeOverview, error) {
	nodes, err := h.store.ListNodes(ctx, false)
	if err != nil {
		return nil, err
	}

	uptimeMap, _ := h.store.GetUptime30dMap(ctx)
	nodeIDs := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if !includePrivate && n.HideForGuest {
			continue
		}
		nodeIDs = append(nodeIDs, n.ID)
	}
	probeMap := h.getNodeProbeCards(ctx, nodeIDs)

	now := time.Now()
	threshold := h.OfflineThreshold()
	out := make([]model.NodeOverview, 0, len(nodes))
	missingLatest := make([]int, 0)

	h.mu.RLock()
	for _, n := range nodes {
		if !includePrivate && n.HideForGuest {
			continue
		}
		ov := model.NodeOverview{
			ID:           n.ID,
			Name:         n.Name,
			GroupName:    n.GroupName,
			Region:       n.Region,
			Tags:             n.Tags,
			Note:             n.Note,
			HideForGuest:     n.HideForGuest,
			BandwidthInMbps:  n.BandwidthInMbps,
			BandwidthOutMbps: n.BandwidthOutMbps,
			SortOrder:        n.SortOrder,
			LastSeenAt:   n.LastSeenAt,
			HostInfo:     n.HostInfo,
			Traffic:      n.Traffic,
			Billing:      n.Billing,
			Probes:       probeMap[n.ID],
			Uptime30d:    uptimeMap[n.ID],
			CreatedAt:    n.CreatedAt,
		}
		if ts, ok := h.traffic[n.ID]; ok {
			ov.Traffic = ts.ToStats(now)
		}
		if la, ok := h.agents[n.ID]; ok {
			ov.Online = now.Sub(la.lastSeen) <= threshold
			t := la.lastSeen.UTC()
			ov.LastSeenAt = &t
			if la.hostInfo != nil {
				ov.HostInfo = la.hostInfo
			}
			if la.latest != nil {
				snap := *la.latest
				snap.Detail = nil // Detail is heavy; serve only via single-node BuildNodeOverview.
				ov.Latest = &snap
			}
		} else if cached, ok := h.latest[n.ID]; ok {
			snap := *cached
			snap.Detail = nil
			ov.Latest = &snap
		}
		if ov.Latest == nil {
			missingLatest = append(missingLatest, len(out))
		}
		out = append(out, ov)
	}
	h.mu.RUnlock()

	for _, idx := range missingLatest {
		if m, err := h.store.LatestMetric(ctx, out[idx].ID); err == nil && m != nil {
			m.Detail = nil
			out[idx].Latest = m
		}
	}
	for i := range out {
		if out[i].Region == "" && out[i].HostInfo != nil && out[i].HostInfo.GeoCountryCode != "" {
			out[i].Region = out[i].HostInfo.GeoCountryCode
		}
		if !includePrivate {
			redactOverview(&out[i])
		}
	}
	return out, nil
}

func (h *Hub) BuildNodeOverview(ctx context.Context, nodeID string, includePrivate bool) (model.NodeOverview, error) {
	n, err := h.store.GetNode(ctx, nodeID, false)
	if err != nil {
		return model.NodeOverview{}, err
	}
	if !includePrivate && n.HideForGuest {
		return model.NodeOverview{}, store.ErrNotFound
	}

	now := time.Now()
	// Copy everything mutable while holding the lock: HandleAgent updates
	// lastSeen/latest/hostInfo under h.mu, so reading them after RUnlock races.
	var (
		live        bool
		lastSeen    time.Time
		liveHost    *model.HostInfo
		liveLatest  *model.MetricSnapshot
		cached      *model.MetricSnapshot
		liveTraffic *model.TrafficStats
	)
	h.mu.RLock()
	if la := h.agents[n.ID]; la != nil {
		live = true
		lastSeen = la.lastSeen
		liveHost = la.hostInfo
		if la.latest != nil {
			snap := *la.latest
			liveLatest = &snap
		}
	} else if c := h.latest[n.ID]; c != nil {
		snap := *c
		cached = &snap
	}
	if ts := h.traffic[n.ID]; ts != nil {
		st := ts.ToStats(now)
		liveTraffic = &st
	}
	h.mu.RUnlock()

	ov := model.NodeOverview{
		ID:           n.ID,
		Name:         n.Name,
		GroupName:    n.GroupName,
		Region:       n.Region,
		Tags:             n.Tags,
		Note:             n.Note,
		HideForGuest:     n.HideForGuest,
		BandwidthInMbps:  n.BandwidthInMbps,
		BandwidthOutMbps: n.BandwidthOutMbps,
		SortOrder:        n.SortOrder,
		LastSeenAt:   n.LastSeenAt,
		HostInfo:     n.HostInfo,
		Traffic:      n.Traffic,
		Billing:      n.Billing,
		CreatedAt:    n.CreatedAt,
	}
	if liveTraffic != nil {
		ov.Traffic = *liveTraffic
	}
	if live {
		ov.Online = now.Sub(lastSeen) <= h.OfflineThreshold()
		t := lastSeen.UTC()
		ov.LastSeenAt = &t
		if liveHost != nil {
			ov.HostInfo = liveHost
		}
		ov.Latest = liveLatest
	} else if cached != nil {
		ov.Latest = cached
	}
	if ov.Latest == nil {
		if m, err := h.store.LatestMetric(ctx, n.ID); err == nil && m != nil {
			ov.Latest = m
		}
	}
	if ov.Region == "" && ov.HostInfo != nil && ov.HostInfo.GeoCountryCode != "" {
		ov.Region = ov.HostInfo.GeoCountryCode
	}
	ov.Uptime30d = h.store.GetUptime30d(ctx, n.ID)
	if pm := h.getNodeProbeCards(ctx, []string{n.ID}); pm != nil {
		ov.Probes = pm[n.ID]
	}
	if !includePrivate {
		redactOverview(&ov)
	}
	return ov, nil
}

func redactOverview(ov *model.NodeOverview) {
	ov.Note = ""
	ov.HideForGuest = false
	if ov.HostInfo != nil {
		cp := *ov.HostInfo
		cp.Hostname = ""
		cp.PublicIPv4 = ""
		cp.PublicIPv6 = ""
		ov.HostInfo = &cp
	}
	if ov.Latest != nil {
		cp := *ov.Latest
		cp.Detail = nil
		ov.Latest = &cp
	}
}

func applyPeerIPFallback(hi *model.HostInfo, peerIP string) {
	if peerIP == "" {
		return
	}
	addr, err := netip.ParseAddr(peerIP)
	if err != nil || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return
	}
	if addr.Is4() && hi.PublicIPv4 == "" {
		hi.PublicIPv4 = addr.String()
	} else if addr.Is6() && hi.PublicIPv6 == "" {
		hi.PublicIPv6 = addr.String()
	}
}

func (h *Hub) InvalidateProbeCache() {
	h.probeCacheMu.Lock()
	h.probeCacheVer++
	h.probeCache = nil
	h.probeCacheNodes = nil
	h.probeCacheAt = time.Time{}
	h.probeCacheMu.Unlock()
}

func (h *Hub) getNodeProbeCards(ctx context.Context, nodeIDs []string) map[string]*model.NodeProbeSummary {
	if len(nodeIDs) == 0 {
		return nil
	}
	const probeCacheTTL = 4 * time.Second

	h.probeCacheMu.Lock()
	ver := h.probeCacheVer
	if h.probeCache != nil && time.Since(h.probeCacheAt) <= probeCacheTTL {
		allCovered := true
		for _, id := range nodeIDs {
			if _, ok := h.probeCacheNodes[id]; !ok {
				allCovered = false
				break
			}
		}
		if allCovered {
			cached := h.probeCache
			h.probeCacheMu.Unlock()
			return cached
		}
	}
	h.probeCacheMu.Unlock()

	cards, err := h.store.RecentNodeProbeCards(ctx, nodeIDs, store.DefaultProbeCardBars)
	if err != nil {
		return nil
	}
	covered := make(map[string]struct{}, len(nodeIDs))
	for _, id := range nodeIDs {
		covered[id] = struct{}{}
	}

	h.probeCacheMu.Lock()
	if h.probeCacheVer == ver {
		h.probeCache = cards
		h.probeCacheNodes = covered
		h.probeCacheAt = time.Now()
	}
	h.probeCacheMu.Unlock()
	return cards
}

func (h *Hub) IsOnline(nodeID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	la, ok := h.agents[nodeID]
	return ok && time.Since(la.lastSeen) <= h.OfflineThreshold()
}

func (h *Hub) LiveTraffic(nodeID string) (model.TrafficStats, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ts, ok := h.traffic[nodeID]
	if !ok {
		return model.TrafficStats{}, false
	}
	return ts.ToStats(time.Now()), true
}

func (h *Hub) LiveHostInfo(nodeID string) (*model.HostInfo, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	la, ok := h.agents[nodeID]
	if !ok || la == nil || la.hostInfo == nil {
		return nil, false
	}
	cp := *la.hostInfo
	return &cp, true
}

// StartJanitor periodically cleans expired sessions and metrics older than retention_days,
// and records per-node daily availability buckets for SLA reporting.
func (h *Hub) StartJanitor(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	availTicker := time.NewTicker(30 * time.Second)
	defer availTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-availTicker.C:
			h.recordAvailability(ctx)
		case <-ticker.C:
			_ = h.store.PruneExpiredSessions(ctx)
			if cfg, err := h.store.GetSettings(ctx); err == nil {
				cutoff := time.Now().AddDate(0, 0, -cfg.RetentionDays).Unix()
				if n, err := h.store.PruneOldMetrics(ctx, cutoff); err == nil && n > 0 {
					h.logger.Info("pruned expired metrics", "deleted", n, "retention_days", cfg.RetentionDays)
				}
				_, _ = h.store.PruneOldProbeResults(ctx, cutoff)
				_, _ = h.store.PruneResolvedAlerts(ctx, cutoff)
				cutoffDay := time.Now().AddDate(0, 0, -400).Unix() / 86400
				_, _ = h.store.PruneOldAvailability(ctx, cutoffDay)
				_ = h.store.Optimize(ctx)
			}
		}
	}
}

func (h *Hub) recordAvailability(ctx context.Context) {
	nodes, err := h.store.ListNodes(ctx, false)
	if err != nil || len(nodes) == 0 {
		return
	}
	now := time.Now()
	h.mu.RLock()
	online := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		if la, ok := h.agents[n.ID]; ok && now.Sub(la.lastSeen) <= h.OfflineThreshold() {
			online[n.ID] = true
		} else {
			online[n.ID] = false
		}
	}
	h.mu.RUnlock()
	_ = h.store.AddAvailability(ctx, now.Unix(), online, 30)
}

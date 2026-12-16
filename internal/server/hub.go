package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

const persistIntervalSec = 10

type liveAgent struct {
	nodeID        string
	conn          *websocket.Conn
	connectedAt   time.Time
	lastSeen      time.Time
	lastPersisted int64
	latest        *model.MetricSnapshot
	hostInfo      *model.HostInfo
}

type Hub struct {
	store  *store.Store
	logger *slog.Logger

	mu      sync.RWMutex
	agents  map[string]*liveAgent
	latest  map[string]*model.MetricSnapshot // survives brief disconnects
	traffic map[string]*store.TrafficState   // real-time per-node cycle traffic state
}

func NewHub(st *store.Store, logger *slog.Logger) *Hub {
	return &Hub{
		store:   st,
		logger:  logger,
		agents:  make(map[string]*liveAgent),
		latest:  make(map[string]*model.MetricSnapshot),
		traffic: make(map[string]*store.TrafficState),
	}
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
		if prev.LastRawIn > 0 || prev.LastRawOut > 0 {
			ts.LastRawIn = prev.LastRawIn
			ts.LastRawOut = prev.LastRawOut
		}
	}
	cp := ts
	h.traffic[nodeID] = &cp
	h.mu.Unlock()
}

func (h *Hub) HandleAgent(ctx context.Context, nodeID string, conn *websocket.Conn) {
	now := time.Now()
	la := &liveAgent{
		nodeID:      nodeID,
		conn:        conn,
		connectedAt: now,
		lastSeen:    now,
	}

	h.ensureTrafficLoaded(ctx, nodeID)

	h.mu.Lock()
	if prev, ok := h.agents[nodeID]; ok && prev.conn != nil {
		_ = prev.conn.Close(websocket.StatusNormalClosure, "replaced by new connection")
	}
	h.agents[nodeID] = la
	h.mu.Unlock()

	h.logger.Info("agent connected", "node_id", nodeID)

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
			_ = h.store.SaveTrafficState(fctx, nodeID, *flushCopy)
			cancel()
		}

		_ = conn.Close(websocket.StatusNormalClosure, "closed")
		h.logger.Info("agent disconnected", "node_id", nodeID)
	}()

	conn.SetReadLimit(1 << 20) // 1 MiB

	for {
		readCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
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
				h.mu.Lock()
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
				if snap.Timestamp <= 0 {
					snap.Timestamp = now.Unix()
				}
				shouldPersist := false
				var trafficToSave *store.TrafficState

				h.mu.Lock()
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
						if err := h.store.SaveTrafficState(ctx, nodeID, *trafficToSave); err != nil {
							h.logger.Error("save traffic state failed", "node_id", nodeID, "err", err)
						}
					}
					_ = h.store.TouchNodeLastSeen(ctx, nodeID, snap.Timestamp)
				}
			}
		case "ping":
			h.mu.Lock()
			la.lastSeen = now
			h.mu.Unlock()
			ack, _ := json.Marshal(model.ServerMessage{Type: "pong"})
			wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
			_ = conn.Write(wctx, websocket.MessageText, ack)
			wcancel()
		}
	}
}

func (h *Hub) DisconnectNode(nodeID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if la, ok := h.agents[nodeID]; ok && la.conn != nil {
		_ = la.conn.Close(websocket.StatusPolicyViolation, "token rotated or node deleted")
		delete(h.agents, nodeID)
	}
	delete(h.latest, nodeID)
	delete(h.traffic, nodeID)
}

func (h *Hub) BuildOverviews(ctx context.Context) ([]model.NodeOverview, error) {
	nodes, err := h.store.ListNodes(ctx, false)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()

	out := make([]model.NodeOverview, 0, len(nodes))
	for _, n := range nodes {
		ov := model.NodeOverview{
			ID:         n.ID,
			Name:       n.Name,
			GroupName:  n.GroupName,
			Region:     n.Region,
			Note:       n.Note,
			SortOrder:  n.SortOrder,
			LastSeenAt: n.LastSeenAt,
			HostInfo:   n.HostInfo,
			Traffic:    n.Traffic,
			CreatedAt:  n.CreatedAt,
		}
		if ts, ok := h.traffic[n.ID]; ok {
			ov.Traffic = ts.ToStats(now)
		}
		if la, ok := h.agents[n.ID]; ok {
			ov.Online = true
			t := la.lastSeen.UTC()
			ov.LastSeenAt = &t
			if la.hostInfo != nil {
				ov.HostInfo = la.hostInfo
			}
			if la.latest != nil {
				snap := *la.latest
				ov.Latest = &snap
			}
		} else if cached, ok := h.latest[n.ID]; ok {
			snap := *cached
			ov.Latest = &snap
		}
		if ov.Latest == nil {
			if m, err := h.store.LatestMetric(ctx, n.ID); err == nil && m != nil {
				ov.Latest = m
			}
		}
		out = append(out, ov)
	}
	return out, nil
}

func (h *Hub) BuildNodeOverview(ctx context.Context, nodeID string) (model.NodeOverview, error) {
	n, err := h.store.GetNode(ctx, nodeID, false)
	if err != nil {
		return model.NodeOverview{}, err
	}

	now := time.Now()
	h.mu.RLock()
	la := h.agents[n.ID]
	cached := h.latest[n.ID]
	ts := h.traffic[n.ID]
	var liveTraffic *model.TrafficStats
	if ts != nil {
		st := ts.ToStats(now)
		liveTraffic = &st
	}
	h.mu.RUnlock()

	ov := model.NodeOverview{
		ID:         n.ID,
		Name:       n.Name,
		GroupName:  n.GroupName,
		Region:     n.Region,
		Note:       n.Note,
		SortOrder:  n.SortOrder,
		LastSeenAt: n.LastSeenAt,
		HostInfo:   n.HostInfo,
		Traffic:    n.Traffic,
		CreatedAt:  n.CreatedAt,
	}
	if liveTraffic != nil {
		ov.Traffic = *liveTraffic
	}
	if la != nil {
		ov.Online = true
		t := la.lastSeen.UTC()
		ov.LastSeenAt = &t
		if la.hostInfo != nil {
			ov.HostInfo = la.hostInfo
		}
		if la.latest != nil {
			snap := *la.latest
			ov.Latest = &snap
		}
	} else if cached != nil {
		snap := *cached
		ov.Latest = &snap
	}
	if ov.Latest == nil {
		if m, err := h.store.LatestMetric(ctx, n.ID); err == nil && m != nil {
			ov.Latest = m
		}
	}
	return ov, nil
}

func (h *Hub) IsOnline(nodeID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.agents[nodeID]
	return ok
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

// StartJanitor periodically cleans expired sessions and metrics older than retention_days.
func (h *Hub) StartJanitor(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = h.store.PruneExpiredSessions(ctx)
			if cfg, err := h.store.GetSettings(ctx); err == nil {
				cutoff := time.Now().AddDate(0, 0, -cfg.RetentionDays).Unix()
				if n, err := h.store.PruneOldMetrics(ctx, cutoff); err == nil && n > 0 {
					h.logger.Info("pruned expired metrics", "deleted", n, "retention_days", cfg.RetentionDays)
				}
			}
		}
	}
}

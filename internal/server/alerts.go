package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

type alertCondition struct {
	Kind      string
	Severity  string
	Title     string
	Message   string
	Value     float64
	Threshold float64
}

type notifyPayload struct {
	Title     string  `json:"title"`
	Message   string  `json:"message"`
	Level     string  `json:"level"`
	Event     string  `json:"event"` // firing | resolved | test
	NodeID    string  `json:"node_id,omitempty"`
	NodeName  string  `json:"node_name,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	Value     float64 `json:"value,omitempty"`
	Threshold float64 `json:"threshold,omitempty"`
	Timestamp int64   `json:"ts"`
}

func (s *Server) runAlertLoop(ctx context.Context) {
	// Initial short delay so agents settle after controller restart.
	select {
	case <-ctx.Done():
		return
	case <-time.After(8 * time.Second):
	}
	s.evaluateAlerts(ctx)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.evaluateAlerts(ctx)
		}
	}
}

func (s *Server) evaluateAlerts(ctx context.Context) {
	now := time.Now()
	_, _ = s.store.AdvanceAutoRenewNodes(ctx, now)

	cfg, err := s.store.GetSettings(ctx)
	if err != nil || !cfg.AlertEnabled {
		return
	}
	if underMaintenance, err := s.store.ActiveMaintenanceAt(ctx, now.Unix()); err != nil || underMaintenance {
		return
	}
	nodes, err := s.hub.BuildOverviews(ctx, true)
	if err != nil {
		return
	}
	nodeByID := make(map[string]model.NodeOverview, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	probeStats, _ := s.store.RecentProbeStats(ctx, now.Add(-10*time.Minute).Unix())
	if cfg.AlertProbeLoss <= 0 {
		probeStats = nil
	}
	var tlsStats []store.TLSProbeStatus
	if cfg.AlertTLSDays > 0 {
		tlsStats, _ = s.store.RecentTLSProbeStatus(ctx, now.Add(-24*time.Hour).Unix())
	}

	active, err := s.store.ListActiveAlerts(ctx)
	if err != nil {
		return
	}
	activeByKey := make(map[string]model.AlertEvent, len(active))
	for _, a := range active {
		activeByKey[a.NodeID+"|"+a.Kind] = a
	}

	rawBreaching := make(map[string]alertCondition)
	offlineNodes := make(map[string]bool)
	for _, n := range nodes {
		if !n.Online {
			offlineNodes[n.ID] = true
		}
		base := n.Name
		if base == "" {
			base = n.ID
		}
		list := evaluateNodeConditions(cfg, n)
		for _, st := range probeStats {
			if st.NodeID != n.ID || st.Total < 3 {
				continue
			}
			loss := float64(st.Fail) / float64(st.Total) * 100
			if loss >= float64(cfg.AlertProbeLoss) {
				list = append(list, alertCondition{
					Kind:      "probe:" + st.TargetID,
					Severity:  "warning",
					Title:     fmt.Sprintf("拨测异常：%s / %s", base, st.TargetName),
					Message:   fmt.Sprintf("近 10 分钟探测「%s」丢包率 %.1f%%（%d/%d 次失败，阈值 %d%%）", st.TargetName, loss, st.Fail, st.Total, cfg.AlertProbeLoss),
					Value:     loss,
					Threshold: float64(cfg.AlertProbeLoss),
				})
			}
		}
		for _, c := range list {
			rawBreaching[n.ID+"|"+c.Kind] = c
		}
	}

	// Deduplicate TLS cert expiry alerts per target (pick the lowest days left, keeping
	// the existing firing alert's node_id if one is already active so alerts never flap across nodes).
	tlsUnreachableTargets := make(map[string]bool)
	if cfg.AlertTLSDays > 0 && len(tlsStats) > 0 {
		existingTLSNode := make(map[string]string)
		for _, a := range active {
			if strings.HasPrefix(a.Kind, "tls:") {
				if _, ok := nodeByID[a.NodeID]; ok {
					existingTLSNode[strings.TrimPrefix(a.Kind, "tls:")] = a.NodeID
				}
			}
		}
		bestByTarget := make(map[string]store.TLSProbeStatus)
		for _, st := range tlsStats {
			if _, exists := nodeByID[st.NodeID]; !exists {
				continue
			}
			if !st.HasCert {
				if _, hasValid := bestByTarget[st.TargetID]; !hasValid {
					tlsUnreachableTargets[st.TargetID] = true
				}
				continue
			}
			delete(tlsUnreachableTargets, st.TargetID)
			prev, ok := bestByTarget[st.TargetID]
			if !ok || st.DaysLeft < prev.DaysLeft {
				bestByTarget[st.TargetID] = st
			}
		}
		for targetID, st := range bestByTarget {
			if st.DaysLeft <= float64(cfg.AlertTLSDays) {
				sev := "warning"
				if st.DaysLeft <= 3 {
					sev = "critical"
				}
				ownerNodeID := st.NodeID
				if prevNode, ok := existingTLSNode[targetID]; ok {
					ownerNodeID = prevNode
				}
				title := fmt.Sprintf("TLS 证书临期：%s", st.TargetName)
				msg := fmt.Sprintf("目标「%s」（%s）证书剩余 %.0f 天（阈值 %d 天）", st.TargetName, st.Target, st.DaysLeft, cfg.AlertTLSDays)
				if st.DaysLeft <= 0 {
					sev = "critical"
					title = fmt.Sprintf("TLS 证书已过期：%s", st.TargetName)
					msg = fmt.Sprintf("目标「%s」（%s）证书已过期（剩余 %.1f 天）", st.TargetName, st.Target, st.DaysLeft)
				}
				rawBreaching[ownerNodeID+"|tls:"+targetID] = alertCondition{
					Kind:      "tls:" + targetID,
					Severity:  sev,
					Title:     title,
					Message:   msg,
					Value:     st.DaysLeft,
					Threshold: float64(cfg.AlertTLSDays),
				}
			}
		}
	}

	// Apply consecutive hold count debounce for instant live-metric conditions (cpu/mem/disk/temp).
	holdCount := cfg.AlertHoldCount
	if holdCount < 1 {
		holdCount = 1
	}
	firing := make(map[string]alertCondition, len(rawBreaching))
	s.alertMu.Lock()
	if s.alertStreaks == nil {
		s.alertStreaks = make(map[string]int)
	}
	for key, c := range rawBreaching {
		if isLiveMetricAlertKind(c.Kind) {
			s.alertStreaks[key]++
			if _, alreadyActive := activeByKey[key]; alreadyActive || s.alertStreaks[key] >= holdCount {
				firing[key] = c
			}
		} else {
			firing[key] = c
		}
	}
	for key := range s.alertStreaks {
		if _, ok := rawBreaching[key]; !ok {
			nodeID, kind, _ := strings.Cut(key, "|")
			if offlineNodes[nodeID] && isLiveMetricAlertKind(kind) {
				continue
			}
			delete(s.alertStreaks, key)
		}
	}
	s.alertMu.Unlock()

	// Resolve alerts whose condition is no longer firing.
	for key, a := range activeByKey {
		if _, still := firing[key]; still {
			continue
		}
		// If the node was deleted, clean up orphaned alert silently without sending a false recovery.
		if _, exists := nodeByID[a.NodeID]; !exists {
			_ = s.store.DeleteAlert(ctx, a.ID)
			continue
		}
		// When a node is offline, do not falsely resolve live metric alerts (cpu/mem/disk/temp).
		if offlineNodes[a.NodeID] && isLiveMetricAlertKind(a.Kind) {
			continue
		}
		// Do not falsely resolve an active TLS cert alert while the target is failing TLS handshakes.
		if strings.HasPrefix(a.Kind, "tls:") && tlsUnreachableTargets[strings.TrimPrefix(a.Kind, "tls:")] {
			continue
		}
		if err := s.store.ResolveAlert(ctx, a.ID, now.Unix()); err != nil {
			continue
		}
		a.Status = store.AlertStatusResolved
		s.clearNotifyRetry(a.ID)
		// Skip the recovery message when the firing one never went out, so
		// recipients never see an "[已恢复]" with no matching alert.
		if a.NotifiedAt != 0 {
			_ = s.sendAlertNotification(ctx, cfg, a, "resolved")
		}
	}

	// Create alerts for new firing conditions, or escalate existing alerts when severity worsens.
	for key, c := range firing {
		if existing, exists := activeByKey[key]; exists {
			if existing.Severity != c.Severity && c.Severity == "critical" {
				if err := s.store.UpdateAlertDetails(ctx, existing.ID, c.Severity, c.Title, c.Message, c.Value, c.Threshold); err == nil {
					existing.Severity = c.Severity
					existing.Title = c.Title
					existing.Message = c.Message
					existing.Value = c.Value
					existing.Threshold = c.Threshold
					s.notifyFiring(ctx, cfg, existing, now)
				}
			}
			continue
		}
		nodeID, _, _ := strings.Cut(key, "|")
		nodeName := nodeByID[nodeID].Name
		ev, err := s.store.CreateAlert(ctx, model.AlertEvent{
			NodeID:    nodeID,
			NodeName:  nodeName,
			Kind:      c.Kind,
			Severity:  c.Severity,
			Title:     c.Title,
			Message:   c.Message,
			Value:     c.Value,
			Threshold: c.Threshold,
			StartedAt: now.Unix(),
		})
		if err != nil {
			continue
		}
		s.notifyFiring(ctx, cfg, ev, now)
	}

	s.retryPendingNotifications(ctx, cfg, now)
}

// notifyRetryState is the backoff state of an active alert whose firing
// notification has not been delivered yet (notified_at == 0).
type notifyRetryState struct {
	attempts int
	next     time.Time
}

const (
	// Undelivered alerts older than this are not retried (e.g. alerts that were
	// raised long before a notification channel was configured).
	notifyRetryMaxAge = 24 * time.Hour
	// Bounds the time one evaluation cycle can spend on retries.
	notifyRetryMaxPerCycle = 10
)

func notifyRetryDelay(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return time.Minute
	case attempts == 2:
		return 2 * time.Minute
	case attempts == 3:
		return 5 * time.Minute
	case attempts == 4:
		return 10 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// notifyFiring sends a firing notification. On success it records notified_at;
// on failure it leaves notified_at at 0 and schedules a retry with backoff, so a
// webhook/Telegram outage during an incident no longer loses the alert.
func (s *Server) notifyFiring(ctx context.Context, cfg store.SiteSettings, a model.AlertEvent, now time.Time) {
	if !hasNotifyChannel(cfg) {
		return
	}
	if s.sendAlertNotification(ctx, cfg, a, "firing") {
		_ = s.store.MarkAlertNotified(ctx, a.ID, time.Now().Unix())
		s.clearNotifyRetry(a.ID)
		return
	}
	if a.NotifiedAt != 0 {
		// A failed escalation becomes pending again so it gets retried.
		_ = s.store.MarkAlertNotified(ctx, a.ID, 0)
	}
	s.alertMu.Lock()
	if s.notifyRetry == nil {
		s.notifyRetry = make(map[int64]*notifyRetryState)
	}
	st := s.notifyRetry[a.ID]
	if st == nil {
		st = &notifyRetryState{}
		s.notifyRetry[a.ID] = st
	}
	st.attempts++
	st.next = now.Add(notifyRetryDelay(st.attempts))
	s.alertMu.Unlock()
}

func (s *Server) clearNotifyRetry(id int64) {
	s.alertMu.Lock()
	delete(s.notifyRetry, id)
	s.alertMu.Unlock()
}

// retryPendingNotifications re-sends firing notifications for active alerts
// that have not been delivered yet, honouring each alert's backoff.
func (s *Server) retryPendingNotifications(ctx context.Context, cfg store.SiteSettings, now time.Time) {
	active, err := s.store.ListActiveAlerts(ctx)
	if err != nil {
		return
	}
	activeIDs := make(map[int64]bool, len(active))
	var due []model.AlertEvent
	s.alertMu.Lock()
	for _, a := range active {
		activeIDs[a.ID] = true
		if a.NotifiedAt != 0 || now.Sub(time.Unix(a.StartedAt, 0)) > notifyRetryMaxAge {
			continue
		}
		if st := s.notifyRetry[a.ID]; st != nil && now.Before(st.next) {
			continue
		}
		due = append(due, a)
	}
	for id := range s.notifyRetry {
		if !activeIDs[id] {
			delete(s.notifyRetry, id)
		}
	}
	s.alertMu.Unlock()

	if !hasNotifyChannel(cfg) {
		return
	}
	for i, a := range due {
		if i >= notifyRetryMaxPerCycle || ctx.Err() != nil {
			break
		}
		s.notifyFiring(ctx, cfg, a, now)
	}
}

func isLiveMetricAlertKind(kind string) bool {
	switch kind {
	case "cpu", "mem", "disk", "temp":
		return true
	default:
		return false
	}
}

func formatBytesHuman(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	return fmt.Sprintf("%.2f %s", float64(b)/float64(div), suffixes[exp])
}

func evaluateNodeConditions(cfg store.SiteSettings, n model.NodeOverview) []alertCondition {
	var out []alertCondition
	name := n.Name
	if name == "" {
		name = n.ID
	}
	if n.LastSeenAt != nil && !n.Online {
		out = append(out, alertCondition{
			Kind:      "offline",
			Severity:  "critical",
			Title:     "节点离线：" + name,
			Message:   fmt.Sprintf("节点「%s」已离线，最后在线时间 %s", name, n.LastSeenAt.Local().Format("2006-01-02 15:04:05")),
			Value:     0,
			Threshold: 0,
		})
	}
	if m := n.Latest; m != nil && n.Online {
		if cfg.AlertCPU > 0 && m.CPUPercent >= float64(cfg.AlertCPU) {
			out = append(out, alertCondition{
				Kind: "cpu", Severity: "warning",
				Title:   "CPU 使用率过高：" + name,
				Message: fmt.Sprintf("节点「%s」CPU 使用率 %.1f%%，超过阈值 %d%%", name, m.CPUPercent, cfg.AlertCPU),
				Value:   m.CPUPercent, Threshold: float64(cfg.AlertCPU),
			})
		}
		if cfg.AlertMem > 0 && m.MemPercent >= float64(cfg.AlertMem) {
			out = append(out, alertCondition{
				Kind: "mem", Severity: "warning",
				Title:   "内存使用率过高：" + name,
				Message: fmt.Sprintf("节点「%s」内存使用率 %.1f%%，超过阈值 %d%%", name, m.MemPercent, cfg.AlertMem),
				Value:   m.MemPercent, Threshold: float64(cfg.AlertMem),
			})
		}
		if cfg.AlertDisk > 0 && m.DiskPercent >= float64(cfg.AlertDisk) {
			out = append(out, alertCondition{
				Kind: "disk", Severity: "warning",
				Title:   "磁盘空间不足：" + name,
				Message: fmt.Sprintf("节点「%s」磁盘使用率 %.1f%%，超过阈值 %d%%", name, m.DiskPercent, cfg.AlertDisk),
				Value:   m.DiskPercent, Threshold: float64(cfg.AlertDisk),
			})
		}
		if cfg.AlertTemp > 0 && m.Temperature >= float64(cfg.AlertTemp) {
			out = append(out, alertCondition{
				Kind: "temp", Severity: "warning",
				Title:   "温度过高：" + name,
				Message: fmt.Sprintf("节点「%s」温度 %.1f°C，超过阈值 %d°C", name, m.Temperature, cfg.AlertTemp),
				Value:   m.Temperature, Threshold: float64(cfg.AlertTemp),
			})
		}
	}
	if cfg.AlertTraffic > 0 && n.Traffic.LimitBytes > 0 && n.Traffic.UsedPercent >= float64(cfg.AlertTraffic) {
		out = append(out, alertCondition{
			Kind: "traffic", Severity: "warning",
			Title:   "流量接近上限：" + name,
			Message: fmt.Sprintf("节点「%s」本周期流量已用 %.1f%%（%s / %s），超过阈值 %d%%", name, n.Traffic.UsedPercent, formatBytesHuman(n.Traffic.UsedTotal), formatBytesHuman(n.Traffic.LimitBytes), cfg.AlertTraffic),
			Value:   n.Traffic.UsedPercent, Threshold: float64(cfg.AlertTraffic),
		})
	}
	if cfg.AlertExpireDays > 0 && n.Billing.ExpiresAt > 0 {
		diffSec := n.Billing.ExpiresAt - time.Now().Unix()
		daysLeft := int64(math.Floor(float64(diffSec) / 86400.0))
		if diffSec <= 0 {
			out = append(out, alertCondition{
				Kind:      "expire",
				Severity:  "critical",
				Title:     "节点已到期：" + name,
				Message:   fmt.Sprintf("节点「%s」已于 %s 到期", name, time.Unix(n.Billing.ExpiresAt, 0).Format("2006-01-02")),
				Value:     float64(daysLeft),
				Threshold: float64(cfg.AlertExpireDays),
			})
		} else if daysLeft <= int64(cfg.AlertExpireDays) {
			remDays := int64(math.Ceil(float64(diffSec) / 86400.0))
			msg := fmt.Sprintf("节点「%s」将在 %d 天内到期（%s）", name, remDays, time.Unix(n.Billing.ExpiresAt, 0).Format("2006-01-02"))
			if n.Billing.AutoRenew {
				msg += "（已开启自动续费）"
			}
			out = append(out, alertCondition{
				Kind:      "expire",
				Severity:  "warning",
				Title:     "节点即将到期：" + name,
				Message:   msg,
				Value:     float64(remDays),
				Threshold: float64(cfg.AlertExpireDays),
			})
		}
	}
	return out
}

func hasNotifyChannel(cfg store.SiteSettings) bool {
	return cfg.NotifyWebhook != "" || (cfg.NotifyTelegramToken != "" && cfg.NotifyTelegramChat != "")
}

func (s *Server) sendAlertNotification(ctx context.Context, cfg store.SiteSettings, a model.AlertEvent, event string) bool {
	if !hasNotifyChannel(cfg) {
		return false
	}
	level := a.Severity
	if event == "resolved" {
		level = "info"
	}
	payload := notifyPayload{
		Title:     a.Title,
		Message:   a.Message,
		Level:     level,
		Event:     event,
		NodeID:    a.NodeID,
		NodeName:  a.NodeName,
		Kind:      a.Kind,
		Value:     a.Value,
		Threshold: a.Threshold,
		Timestamp: time.Now().Unix(),
	}
	if event == "resolved" {
		payload.Title = "[已恢复] " + a.Title
		payload.Message = "告警已恢复：" + a.Message
	}
	return s.deliverNotification(ctx, cfg, payload)
}

func (s *Server) deliverNotification(ctx context.Context, cfg store.SiteSettings, payload notifyPayload) bool {
	ok := false
	if cfg.NotifyWebhook != "" {
		if err := postWebhook(ctx, cfg.NotifyWebhook, cfg.NotifyWebhookKind, payload); err != nil {
			s.logger.Warn("webhook notification failed", "kind", cfg.NotifyWebhookKind, "err", err)
		} else {
			ok = true
		}
	}
	if cfg.NotifyTelegramToken != "" && cfg.NotifyTelegramChat != "" {
		if err := postTelegram(ctx, cfg.NotifyTelegramToken, cfg.NotifyTelegramChat, payload); err != nil {
			s.logger.Warn("telegram notification failed", "err", err)
		} else {
			ok = true
		}
	}
	return ok
}

func buildWebhookBody(kind string, payload notifyPayload) ([]byte, error) {
	text := fmt.Sprintf("%s\n%s", payload.Title, payload.Message)
	switch store.NormalizeWebhookKind(kind) {
	case "feishu":
		return json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": text},
		})
	case "dingtalk", "wecom":
		return json.Marshal(map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": text},
		})
	case "bark":
		barkLevel := "active"
		if payload.Level == "critical" {
			barkLevel = "timeSensitive"
		}
		return json.Marshal(map[string]any{
			"title": payload.Title,
			"body":  payload.Message,
			"group": "Pharos",
			"level": barkLevel,
		})
	case "discord":
		return json.Marshal(map[string]any{
			"content": fmt.Sprintf("**%s**\n%s", payload.Title, payload.Message),
		})
	default:
		return json.Marshal(payload)
	}
}

func postWebhook(ctx context.Context, endpoint, kind string, payload notifyPayload) error {
	body, err := buildWebhookBody(kind, payload)
	if err != nil {
		return err
	}
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(nctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return redactURLError("webhook request failed", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pharos-alert")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return redactURLError("webhook request failed", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func postTelegram(ctx context.Context, token, chatID string, payload notifyPayload) error {
	if !strings.Contains(token, ":") {
		return errors.New("invalid telegram bot token")
	}
	form := url.Values{}
	form.Set("chat_id", chatID)
	text := fmt.Sprintf("%s\n%s", payload.Title, payload.Message)
	if len([]rune(text)) > 3900 {
		text = string([]rune(text)[:3900])
	}
	form.Set("text", text)
	endpoint := "https://api.telegram.org/bot" + token + "/sendMessage"
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(nctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return redactURLError("telegram request failed", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return redactURLError("telegram request failed", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// redactURLError strips embedded URLs (which often contain webhook secrets or bot tokens)
// from *url.Error before errors are logged or surfaced.
func redactURLError(prefix string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("%s: %w", prefix, ue.Err)
	}
	return errors.New(prefix)
}

package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

func metricBucketForSpan(span int64) int64 {
	switch {
	case span <= 3600:
		return 10
	case span <= 6*3600:
		return 60
	case span <= 24*3600:
		return 240
	case span <= 7*86400:
		return 1800
	default:
		return 3600
	}
}

func probeBucketForSpan(span int64) int64 {
	switch {
	case span <= 3600:
		return 1
	case span <= 6*3600:
		return 120
	case span <= 24*3600:
		return 300
	case span <= 7*86400:
		return 1800
	default:
		return 3600
	}
}

// resolveTimeRange parses either ?from=&to= (unix seconds) for a custom range or the
// named ?range=1h|6h|24h|7d|30d shortcut.
func resolveTimeRange(r *http.Request, probe bool) (fromUnix, toUnix int64, rng string, bucketSec int64) {
	now := time.Now().Unix()
	q := r.URL.Query()
	fromStr := strings.TrimSpace(q.Get("from"))
	toStr := strings.TrimSpace(q.Get("to"))
	if fromStr != "" && toStr != "" {
		from, err1 := strconv.ParseInt(fromStr, 10, 64)
		to, err2 := strconv.ParseInt(toStr, 10, 64)
		if err1 == nil && err2 == nil && from >= 0 && to > from && to-from <= 366*86400 {
			if to > now+300 {
				to = now + 300
			}
			span := to - from
			if probe {
				return from, to, "custom", probeBucketForSpan(span)
			}
			return from, to, "custom", metricBucketForSpan(span)
		}
	}
	switch q.Get("range") {
	case "6h":
		return now - 6*3600, 0, "6h", pick(probe, 120, 60)
	case "24h":
		return now - 24*3600, 0, "24h", pick(probe, 300, 240)
	case "7d":
		return now - 7*86400, 0, "7d", pick(probe, 1800, 1800)
	case "30d":
		return now - 30*86400, 0, "30d", pick(probe, 3600, 3600)
	default:
		return now - 3600, 0, "1h", pick(probe, 1, 10)
	}
}

func pick(cond bool, a, b int64) int64 {
	if cond {
		return a
	}
	return b
}

type alertSettingsDTO struct {
	AlertEnabled        bool   `json:"alert_enabled"`
	AlertCPU            int    `json:"alert_cpu"`
	AlertMem            int    `json:"alert_mem"`
	AlertDisk           int    `json:"alert_disk"`
	AlertTemp           int    `json:"alert_temp"`
	AlertTraffic        int    `json:"alert_traffic"`
	AlertExpireDays     int    `json:"alert_expire_days"`
	AlertProbeLoss      int    `json:"alert_probe_loss"`
	AlertTLSDays        int    `json:"alert_tls_days"`
	AlertHoldCount      int    `json:"alert_hold_count"`
	NotifyWebhook       string `json:"notify_webhook"`
	NotifyWebhookKind   string `json:"notify_webhook_kind"`
	NotifyTelegramToken string `json:"notify_telegram_token"`
	NotifyTelegramChat  string `json:"notify_telegram_chat"`
}

func alertSettingsFrom(cfg store.SiteSettings) alertSettingsDTO {
	return alertSettingsDTO{
		AlertEnabled:        cfg.AlertEnabled,
		AlertCPU:            cfg.AlertCPU,
		AlertMem:            cfg.AlertMem,
		AlertDisk:           cfg.AlertDisk,
		AlertTemp:           cfg.AlertTemp,
		AlertTraffic:        cfg.AlertTraffic,
		AlertExpireDays:     cfg.AlertExpireDays,
		AlertProbeLoss:      cfg.AlertProbeLoss,
		AlertTLSDays:        cfg.AlertTLSDays,
		AlertHoldCount:      cfg.AlertHoldCount,
		NotifyWebhook:       cfg.NotifyWebhook,
		NotifyWebhookKind:   cfg.NotifyWebhookKind,
		NotifyTelegramToken: cfg.NotifyTelegramToken,
		NotifyTelegramChat:  cfg.NotifyTelegramChat,
	}
}

func (s *Server) handleAdminGetAlertSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, alertSettingsFrom(cfg))
}

func (s *Server) handleAdminUpdateAlertSettings(w http.ResponseWriter, r *http.Request) {
	var req alertSettingsDTO
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	cfg.AlertEnabled = req.AlertEnabled
	cfg.AlertCPU = req.AlertCPU
	cfg.AlertMem = req.AlertMem
	cfg.AlertDisk = req.AlertDisk
	cfg.AlertTemp = req.AlertTemp
	cfg.AlertTraffic = req.AlertTraffic
	cfg.AlertExpireDays = req.AlertExpireDays
	cfg.AlertProbeLoss = req.AlertProbeLoss
	cfg.AlertTLSDays = req.AlertTLSDays
	if req.AlertHoldCount > 0 {
		cfg.AlertHoldCount = req.AlertHoldCount
	}
	cfg.NotifyWebhook = req.NotifyWebhook
	if req.NotifyWebhookKind != "" {
		cfg.NotifyWebhookKind = req.NotifyWebhookKind
	}
	cfg.NotifyTelegramToken = req.NotifyTelegramToken
	cfg.NotifyTelegramChat = req.NotifyTelegramChat
	if err := s.store.UpdateSettings(r.Context(), cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, alertSettingsFrom(updated))
}

func (s *Server) handleAdminListAlerts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	active, err := s.store.ListActiveAlerts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load alerts")
		return
	}
	history, err := s.store.ListAlerts(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": active, "alerts": history})
}

func (s *Server) handleAdminDeleteAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid alert id")
		return
	}
	if err := s.store.DeleteAlert(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "alert not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminClearResolvedAlerts(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.ClearResolvedAlerts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to clear alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": n})
}

func (s *Server) handleAdminTestAlert(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	// Allow testing unsaved channel inputs passed in the request body without mutating saved settings.
	if r.Body != nil && r.ContentLength != 0 {
		var override struct {
			NotifyWebhook       *string `json:"notify_webhook"`
			NotifyWebhookKind   *string `json:"notify_webhook_kind"`
			NotifyTelegramToken *string `json:"notify_telegram_token"`
			NotifyTelegramChat  *string `json:"notify_telegram_chat"`
		}
		if err := decodeJSON(r, &override); err == nil {
			if override.NotifyWebhook != nil {
				wh := strings.TrimSpace(*override.NotifyWebhook)
				if wh != "" {
					u, uerr := url.Parse(wh)
					if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
						writeError(w, http.StatusBadRequest, "通知 Webhook 地址必须是有效的 http(s) URL")
						return
					}
				}
				cfg.NotifyWebhook = wh
			}
			if override.NotifyWebhookKind != nil {
				cfg.NotifyWebhookKind = store.NormalizeWebhookKind(*override.NotifyWebhookKind)
			}
			if override.NotifyTelegramToken != nil {
				cfg.NotifyTelegramToken = strings.TrimSpace(*override.NotifyTelegramToken)
			}
			if override.NotifyTelegramChat != nil {
				cfg.NotifyTelegramChat = strings.TrimSpace(*override.NotifyTelegramChat)
			}
		}
	}
	if !hasNotifyChannel(cfg) {
		writeError(w, http.StatusBadRequest, "请先填写 Webhook 地址或 Telegram Bot 配置")
		return
	}
	payload := notifyPayload{
		Title:     "Pharos 测试通知",
		Message:   fmt.Sprintf("站点「%s」告警通知测试成功，告警引擎工作正常。", cfg.SiteName),
		Level:     "info",
		Event:     "test",
		Timestamp: time.Now().Unix(),
	}
	if !s.deliverNotification(r.Context(), cfg, payload) {
		writeError(w, http.StatusBadGateway, "测试通知发送失败，请检查配置或主控日志")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePublicIncidents(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	list, err := s.store.ListIncidents(r.Context(), false, time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load incidents")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": list})
}

type incidentRequest struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Kind     string `json:"kind"`
	Level    string `json:"level"`
	StartsAt int64  `json:"starts_at"`
	EndsAt   int64  `json:"ends_at"`
	Active   *bool  `json:"active"`
}

func (s *Server) handleAdminListIncidents(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListIncidents(r.Context(), true, time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load incidents")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": list})
}

func (s *Server) handleAdminCreateIncident(w http.ResponseWriter, r *http.Request) {
	var req incidentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	inc, err := s.store.CreateIncident(r.Context(), model.Incident{
		Title: req.Title, Message: req.Message, Kind: req.Kind, Level: req.Level,
		StartsAt: req.StartsAt, EndsAt: req.EndsAt, Active: active,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, inc)
}

func (s *Server) handleAdminUpdateIncident(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req incidentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	inc, err := s.store.UpdateIncident(r.Context(), model.Incident{
		ID: id, Title: req.Title, Message: req.Message, Kind: req.Kind, Level: req.Level,
		StartsAt: req.StartsAt, EndsAt: req.EndsAt, Active: active,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "incident not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inc)
}

func (s *Server) handleAdminDeleteIncident(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteIncident(r.Context(), r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "incident not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete incident")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- Backups ----

const (
	backupKeepCount    = 7
	backupIntervalHour = 24
)

func (s *Server) backupDirPath() string {
	if s.backupDir != "" {
		return s.backupDir
	}
	if s.exeDir != "" {
		return filepath.Join(s.exeDir, "pharos-data", "backups")
	}
	return filepath.Join(os.TempDir(), "pharos-backups")
}

type backupInfo struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Server) listBackups() ([]backupInfo, error) {
	dir := s.backupDirPath()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []backupInfo{}, nil
		}
		return nil, err
	}
	out := make([]backupInfo, 0)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, backupInfo{Name: e.Name(), SizeBytes: info.Size(), CreatedAt: info.ModTime().Unix()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (s *Server) createBackup(ctx context.Context) (backupInfo, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	dir := s.backupDirPath()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return backupInfo{}, err
	}
	name := fmt.Sprintf("pharos-%s.db", time.Now().Format("20060102-150405"))
	dest := filepath.Join(dir, name)
	if _, err := os.Stat(dest); err == nil {
		name = fmt.Sprintf("pharos-%s.db", time.Now().Format("20060102-150405.000"))
		dest = filepath.Join(dir, name)
	}
	if err := s.store.BackupTo(ctx, dest); err != nil {
		return backupInfo{}, err
	}
	info, err := os.Stat(dest)
	if err != nil {
		return backupInfo{}, err
	}
	// Retain only the newest backupKeepCount archives.
	if list, err := s.listBackups(); err == nil && len(list) > backupKeepCount {
		for _, old := range list[backupKeepCount:] {
			_ = os.Remove(filepath.Join(dir, old.Name))
		}
	}
	return backupInfo{Name: name, SizeBytes: info.Size(), CreatedAt: info.ModTime().Unix()}, nil
}

func (s *Server) runBackupLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
	}
	check := func() {
		list, err := s.listBackups()
		if err == nil && len(list) > 0 {
			if latest, ok := s.latestBackupTime(list); ok && time.Since(latest) < backupIntervalHour*time.Hour {
				return
			}
		}
		if info, err := s.createBackup(ctx); err != nil {
			s.logger.Warn("auto backup failed", "err", err)
		} else {
			s.logger.Info("auto backup created", "file", info.Name, "size", info.SizeBytes)
		}
	}
	check()
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func (s *Server) latestBackupTime(list []backupInfo) (time.Time, bool) {
	if len(list) == 0 {
		return time.Time{}, false
	}
	// Names sort chronologically; the first entry is the newest.
	info, err := os.Stat(filepath.Join(s.backupDirPath(), list[0].Name))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

func (s *Server) handleAdminListBackups(w http.ResponseWriter, r *http.Request) {
	list, err := s.listBackups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list backups")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backups":        list,
		"interval_hours": backupIntervalHour,
		"keep_count":     backupKeepCount,
		"directory":      s.backupDirPath(),
	})
}

func (s *Server) handleAdminCreateBackup(w http.ResponseWriter, r *http.Request) {
	info, err := s.createBackup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleAdminDownloadBackup(w http.ResponseWriter, r *http.Request) {
	// Use a 0700 temp directory so VACUUM INTO never creates a world-readable snapshot in /tmp.
	tmpDir, err := os.MkdirTemp("", "pharos-backup-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create backup")
		return
	}
	defer os.RemoveAll(tmpDir)
	tmpPath := filepath.Join(tmpDir, "backup.db")
	if err := s.store.BackupTo(r.Context(), tmpPath); err != nil {
		writeError(w, http.StatusInternalServerError, "backup failed: "+err.Error())
		return
	}
	filename := fmt.Sprintf("pharos-backup-%s.db", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	http.ServeFile(w, r, tmpPath)
}

func (s *Server) handleAdminRestoreBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	// Keep at most 16 MiB in RAM; spill larger uploads to disk and always clean up.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "无法解析上传的数据库文件")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择要恢复的 SQLite 备份文件")
		return
	}
	defer file.Close()
	tmpDir, err := os.MkdirTemp("", "pharos-restore-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prepare restore")
		return
	}
	defer os.RemoveAll(tmpDir)
	tmpPath := filepath.Join(tmpDir, "upload.db")
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prepare restore")
		return
	}
	if _, err := io.Copy(tmp, file); err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if err := tmp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save uploaded file")
		return
	}
	if err := s.store.RestoreFromFile(r.Context(), tmpPath); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hub.ResetRuntime(r.Context())
	s.logger.Info("database restored from uploaded backup", "size", fileHeaderSize(tmpPath))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func fileHeaderSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (s *Server) handleAdminExportCSV(w http.ResponseWriter, r *http.Request) {
	exportType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if exportType == "" {
		exportType = "nodes"
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if exportType == "metrics" {
		nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
		if nodeID == "" {
			writeError(w, http.StatusBadRequest, "node_id is required for metrics export")
			return
		}
		if _, err := s.store.GetNode(r.Context(), nodeID, false); err != nil {
			writeError(w, http.StatusNotFound, "node not found")
			return
		}
		fromUnix, toUnix, _, bucket := resolveTimeRange(r, false)
		points, err := s.store.QueryMetricsBetween(r.Context(), nodeID, fromUnix, toUnix, bucket)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to query metrics")
			return
		}
		_ = cw.Write([]string{
			"timestamp", "time", "cpu_percent", "mem_used", "mem_total", "mem_percent",
			"swap_used", "swap_total", "disk_used", "disk_total", "disk_percent",
			"disk_read_speed", "disk_write_speed", "temperature", "load1", "load5", "load15",
			"net_in_speed", "net_out_speed", "net_in_total", "net_out_total",
			"uptime", "process_count", "tcp_conn_count", "udp_conn_count",
		})
		for _, p := range points {
			_ = cw.Write([]string{
				strconv.FormatInt(p.Timestamp, 10),
				time.Unix(p.Timestamp, 0).Format(time.RFC3339),
				fmt.Sprintf("%.2f", p.CPUPercent),
				strconv.FormatUint(p.MemUsed, 10),
				strconv.FormatUint(p.MemTotal, 10),
				fmt.Sprintf("%.2f", p.MemPercent),
				strconv.FormatUint(p.SwapUsed, 10),
				strconv.FormatUint(p.SwapTotal, 10),
				strconv.FormatUint(p.DiskUsed, 10),
				strconv.FormatUint(p.DiskTotal, 10),
				fmt.Sprintf("%.2f", p.DiskPercent),
				strconv.FormatUint(p.DiskReadSpeed, 10),
				strconv.FormatUint(p.DiskWriteSpeed, 10),
				fmt.Sprintf("%.2f", p.Temperature),
				fmt.Sprintf("%.2f", p.Load1),
				fmt.Sprintf("%.2f", p.Load5),
				fmt.Sprintf("%.2f", p.Load15),
				strconv.FormatUint(p.NetInSpeed, 10),
				strconv.FormatUint(p.NetOutSpeed, 10),
				strconv.FormatUint(p.NetInTotal, 10),
				strconv.FormatUint(p.NetOutTotal, 10),
				strconv.FormatUint(p.Uptime, 10),
				strconv.FormatUint(p.ProcessCount, 10),
				strconv.Itoa(p.TCPConnCount),
				strconv.Itoa(p.UDPConnCount),
			})
		}
		cw.Flush()
		filename := fmt.Sprintf("pharos-metrics-%s.csv", nodeID)
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		_, _ = w.Write(buf.Bytes())
		return
	}

	nodes, err := s.hub.BuildOverviews(r.Context(), true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load nodes")
		return
	}
	_ = cw.Write([]string{
		"id", "name", "group", "region", "tags", "hide_for_guest", "online", "ipv4", "ipv6",
		"cpu_percent", "mem_percent", "disk_percent", "uptime_30d",
		"traffic_used_in", "traffic_used_out", "traffic_used_total", "traffic_limit",
		"traffic_used_percent", "billing_price", "billing_currency", "billing_cycle",
		"billing_auto_renew", "expires_at", "note",
	})
	for _, n := range nodes {
		ipv4, ipv6 := "", ""
		if n.HostInfo != nil {
			ipv4 = n.HostInfo.PublicIPv4
			ipv6 = n.HostInfo.PublicIPv6
		}
		var cpu, mem, disk float64
		if n.Latest != nil {
			cpu, mem, disk = n.Latest.CPUPercent, n.Latest.MemPercent, n.Latest.DiskPercent
		}
		expires := ""
		if n.Billing.ExpiresAt > 0 {
			expires = time.Unix(n.Billing.ExpiresAt, 0).Format(time.RFC3339)
		}
		_ = cw.Write([]string{
			n.ID, n.Name, n.GroupName, n.Region, n.Tags, strconv.FormatBool(n.HideForGuest), strconv.FormatBool(n.Online), ipv4, ipv6,
			fmt.Sprintf("%.2f", cpu), fmt.Sprintf("%.2f", mem), fmt.Sprintf("%.2f", disk),
			fmt.Sprintf("%.2f", n.Uptime30d),
			strconv.FormatUint(n.Traffic.UsedIn, 10),
			strconv.FormatUint(n.Traffic.UsedOut, 10),
			strconv.FormatUint(n.Traffic.UsedTotal, 10),
			strconv.FormatUint(n.Traffic.LimitBytes, 10),
			fmt.Sprintf("%.2f", n.Traffic.UsedPercent),
			fmt.Sprintf("%.2f", n.Billing.Price),
			n.Billing.Currency, n.Billing.Cycle, strconv.FormatBool(n.Billing.AutoRenew), expires, n.Note,
		})
	}
	cw.Flush()
	filename := fmt.Sprintf("pharos-nodes-%s.csv", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	_, _ = w.Write(buf.Bytes())
}

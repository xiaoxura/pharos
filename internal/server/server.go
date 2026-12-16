package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
	"github.com/xiaoxura/pharos/internal/version"
	"github.com/xiaoxura/pharos/scripts"
)

const (
	sessionCookieName = "pharos_session"
	sessionTTL        = 7 * 24 * time.Hour
)

type Server struct {
	store     *store.Store
	hub       *Hub
	logger    *slog.Logger
	staticFS  fs.FS
	agentsDir string
	exeDir    string
	mux       *http.ServeMux
}

func New(st *store.Store, logger *slog.Logger, staticFS fs.FS) *Server {
	s := &Server{
		store:    st,
		hub:      NewHub(st, logger),
		logger:   logger,
		staticFS: staticFS,
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) SetAgentAssetDirs(agentsDir, exeDir string) {
	s.agentsDir = agentsDir
	s.exeDir = exeDir
}

func (s *Server) StartBackground(ctx context.Context) {
	go s.hub.StartJanitor(ctx)
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	// Bootstrap & first-run install mode
	s.mux.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	s.mux.HandleFunc("POST /api/setup", s.handleSetup)

	// Auth
	s.mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleLogout)

	// Dashboard read endpoints
	s.mux.HandleFunc("GET /api/nodes", s.handleListNodes)
	s.mux.HandleFunc("GET /api/nodes/{id}", s.handleGetNode)
	s.mux.HandleFunc("GET /api/nodes/{id}/metrics", s.handleNodeMetrics)
	s.mux.HandleFunc("GET /api/stream", s.handleStream)

	// Admin endpoints
	s.mux.HandleFunc("GET /api/admin/nodes", s.requireAdmin(s.handleAdminListNodes))
	s.mux.HandleFunc("POST /api/admin/nodes", s.requireAdmin(s.handleAdminCreateNode))
	s.mux.HandleFunc("PUT /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminUpdateNode))
	s.mux.HandleFunc("POST /api/admin/nodes/{id}/rotate-token", s.requireAdmin(s.handleAdminRotateToken))
	s.mux.HandleFunc("DELETE /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminDeleteNode))
	s.mux.HandleFunc("GET /api/admin/settings", s.requireAdmin(s.handleAdminGetSettings))
	s.mux.HandleFunc("PUT /api/admin/settings", s.requireAdmin(s.handleAdminUpdateSettings))

	// Agent WebSocket
	s.mux.HandleFunc("GET /api/agent/ws", s.handleAgentWS)

	// Self-hosted one-click install script & agent binaries
	s.mux.HandleFunc("GET /install-agent.sh", s.handleInstallScript)
	s.mux.HandleFunc("GET /downloads/{name}", s.handleDownloadAgent)

	// Health check
	s.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version.Version})
	})

	// Frontend SPA
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) currentSession(r *http.Request) (int64, string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return 0, "", false
	}
	uid, username, ok, err := s.store.ValidateSession(r.Context(), c.Value)
	if err != nil || !ok {
		return 0, "", false
	}
	return uid, username, true
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		init, err := s.store.IsInitialized(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		if !init {
			writeError(w, http.StatusConflict, "system not initialized")
			return
		}
		if _, _, ok := s.currentSession(r); !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	}
}

func (s *Server) canViewDashboard(r *http.Request) (bool, int, string) {
	init, err := s.store.IsInitialized(r.Context())
	if err != nil {
		return false, http.StatusInternalServerError, "database error"
	}
	if !init {
		return false, http.StatusConflict, "system not initialized"
	}
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		return false, http.StatusInternalServerError, "database error"
	}
	if cfg.PublicView {
		return true, 0, ""
	}
	if _, _, ok := s.currentSession(r); ok {
		return true, 0, ""
	}
	return false, http.StatusUnauthorized, "authentication required"
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	init, err := s.store.IsInitialized(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read initialization state")
		return
	}
	cfg, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read settings")
		return
	}
	_, username, authed := s.currentSession(r)

	writeJSON(w, http.StatusOK, model.BootstrapStatus{
		Initialized:   init,
		SiteName:      cfg.SiteName,
		PublicView:    cfg.PublicView,
		RetentionDays: cfg.RetentionDays,
		Authenticated: authed,
		Username:      username,
		Version:       version.Version,
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		SiteName string `json:"site_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	userID, err := s.store.SetupAdmin(r.Context(), req.Username, req.Password, req.SiteName)
	if errors.Is(err, store.ErrAlreadyInitialized) {
		writeError(w, http.StatusConflict, "Pharos is already initialized")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	tok, expires, err := s.store.CreateSession(r.Context(), userID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	setSessionCookie(w, r, tok, expires)

	cfg, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, model.BootstrapStatus{
		Initialized:   true,
		SiteName:      cfg.SiteName,
		PublicView:    cfg.PublicView,
		RetentionDays: cfg.RetentionDays,
		Authenticated: true,
		Username:      strings.TrimSpace(req.Username),
		Version:       version.Version,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	init, err := s.store.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if !init {
		writeError(w, http.StatusConflict, "system not initialized")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	userID, username, err := s.store.Authenticate(r.Context(), req.Username, req.Password)
	if errors.Is(err, store.ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "authentication failed")
		return
	}

	tok, expires, err := s.store.CreateSession(r.Context(), userID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	setSessionCookie(w, r, tok, expires)

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      username,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	nodes, err := s.hub.BuildOverviews(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load nodes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	id := r.PathValue("id")
	ov, err := s.hub.BuildNodeOverview(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load node")
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleNodeMetrics(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	id := r.PathValue("id")
	if _, err := s.store.GetNode(r.Context(), id, false); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	rng := r.URL.Query().Get("range")
	var duration time.Duration
	var bucketSec int64
	switch rng {
	case "6h":
		duration = 6 * time.Hour
		bucketSec = 60
	case "24h":
		duration = 24 * time.Hour
		bucketSec = 240
	case "7d":
		duration = 7 * 24 * time.Hour
		bucketSec = 1800
	default:
		rng = "1h"
		duration = 1 * time.Hour
		bucketSec = 10
	}

	fromUnix := time.Now().Add(-duration).Unix()
	points, err := s.store.QueryMetrics(r.Context(), id, fromUnix, bucketSec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query metrics")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id": id,
		"range":   rng,
		"points":  points,
	})
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	send := func() bool {
		nodes, err := s.hub.BuildOverviews(r.Context())
		if err != nil {
			return false
		}
		payload, err := json.Marshal(map[string]any{"nodes": nodes, "ts": time.Now().Unix()})
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: nodes\ndata: %s\n\n", payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send() {
		return
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !send() {
				return
			}
		}
	}
}

func (s *Server) handleAdminListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes(r.Context(), true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list nodes")
		return
	}
	type adminNode struct {
		model.Node
		Online bool `json:"online"`
	}
	out := make([]adminNode, 0, len(nodes))
	for _, n := range nodes {
		if live, ok := s.hub.LiveTraffic(n.ID); ok {
			n.Traffic = live
		}
		out = append(out, adminNode{
			Node:   n,
			Online: s.hub.IsOnline(n.ID),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": out})
}

func (s *Server) handleAdminCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name               string  `json:"name"`
		GroupName          string  `json:"group_name"`
		Region             string  `json:"region"`
		Note               string  `json:"note"`
		TrafficLimitBytes  uint64  `json:"traffic_limit_bytes"`
		TrafficMode        string  `json:"traffic_mode"`
		TrafficResetDay    int     `json:"traffic_reset_day"`
		CalibrateUsedBytes *uint64 `json:"calibrate_used_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	node, err := s.store.CreateNode(r.Context(), store.NodeUpsertInput{
		Name:      req.Name,
		GroupName: req.GroupName,
		Region:    req.Region,
		Note:      req.Note,
		Traffic: model.TrafficConfig{
			LimitBytes: req.TrafficLimitBytes,
			Mode:       req.TrafficMode,
			ResetDay:   req.TrafficResetDay,
		},
		CalibrateUsedBytes: req.CalibrateUsedBytes,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, node)
}

func (s *Server) handleAdminUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name               string  `json:"name"`
		GroupName          string  `json:"group_name"`
		Region             string  `json:"region"`
		Note               string  `json:"note"`
		SortOrder          int     `json:"sort_order"`
		TrafficLimitBytes  uint64  `json:"traffic_limit_bytes"`
		TrafficMode        string  `json:"traffic_mode"`
		TrafficResetDay    int     `json:"traffic_reset_day"`
		CalibrateUsedBytes *uint64 `json:"calibrate_used_bytes"`
		ResetCycleUsage    bool    `json:"reset_cycle_usage"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	node, err := s.store.UpdateNode(r.Context(), id, store.NodeUpsertInput{
		Name:      req.Name,
		GroupName: req.GroupName,
		Region:    req.Region,
		Note:      req.Note,
		SortOrder: req.SortOrder,
		Traffic: model.TrafficConfig{
			LimitBytes: req.TrafficLimitBytes,
			Mode:       req.TrafficMode,
			ResetDay:   req.TrafficResetDay,
		},
		CalibrateUsedBytes: req.CalibrateUsedBytes,
		ResetCycleUsage:    req.ResetCycleUsage,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hub.ReloadTraffic(r.Context(), id)
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleAdminRotateToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	token, err := s.store.RotateNodeToken(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to rotate token")
		return
	}
	s.hub.DisconnectNode(id)
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "token": token})
}

func (s *Server) handleAdminDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteNode(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete node")
		return
	}
	s.hub.DisconnectNode(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req store.SiteSettings
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	if err := s.store.UpdateSettings(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update settings")
		return
	}
	cfg, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	agentID := r.Header.Get("X-Agent-ID")
	token := r.Header.Get("X-Agent-Token")
	if agentID == "" {
		agentID = r.URL.Query().Get("id")
	}
	if token == "" {
		token = r.URL.Query().Get("token")
	}

	ok, err := s.store.VerifyAgent(r.Context(), agentID, token)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "auth check failed")
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid agent credentials")
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		s.logger.Warn("websocket accept failed", "node_id", agentID, "err", err)
		return
	}

	s.hub.HandleAgent(r.Context(), agentID, conn)
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(scripts.InstallAgentScript)
}

func (s *Server) handleDownloadAgent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	allowed := map[string]string{
		"pharos-agent-linux-amd64": "amd64",
		"pharos-agent-linux-arm64": "arm64",
	}
	reqArch, ok := allowed[name]
	if !ok {
		http.NotFound(w, r)
		return
	}

	var candidates []string
	if s.agentsDir != "" {
		candidates = append(candidates, filepath.Join(s.agentsDir, name))
	}
	if s.exeDir != "" {
		candidates = append(candidates, filepath.Join(s.exeDir, name))
		if runtime.GOOS == "linux" && reqArch == runtime.GOARCH {
			candidates = append(candidates, filepath.Join(s.exeDir, "pharos-agent"))
		}
	}

	for _, p := range candidates {
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
			http.ServeFile(w, r, p)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if s.staticFS == nil {
		http.Error(w, "frontend assets not embedded", http.StatusNotFound)
		return
	}

	cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if cleanPath == "" || cleanPath == "." {
		cleanPath = "index.html"
	}

	// Serve exact asset if it exists and is not a directory.
	if f, err := s.staticFS.Open(cleanPath); err == nil {
		stat, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && !stat.IsDir() {
			if strings.HasPrefix(cleanPath, "assets/") || strings.HasPrefix(cleanPath, "fonts/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.FileServer(http.FS(s.staticFS)).ServeHTTP(w, r)
			return
		}
	}

	// Fallback to index.html for client-side SPA routes.
	indexBytes, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		http.Error(w, "frontend not built (run make build)", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

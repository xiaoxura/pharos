package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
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
	store          *store.Store
	hub            *Hub
	logger         *slog.Logger
	staticFS       fs.FS
	agentsDir      string
	exeDir         string
	backupDir      string
	trustedProxies []netip.Prefix
	clientIPHeader string
	setupToken     string
	backupMu       sync.Mutex
	alertMu        sync.Mutex
	alertStreaks   map[string]int
	notifyRetry    map[int64]*notifyRetryState
	startedAt      time.Time
	authLimit      *authRateLimiter
	selfRestart    func()
	agentMetaMu    sync.Mutex
	agentMetaCache map[string]cachedAgentMeta
	mux            *http.ServeMux
}

func New(st *store.Store, logger *slog.Logger, staticFS fs.FS) *Server {
	s := &Server{
		store:        st,
		hub:          NewHub(st, logger),
		logger:       logger,
		staticFS:     staticFS,
		alertStreaks: make(map[string]int),
		startedAt:    time.Now(),
		authLimit: newAuthRateLimiter(10, 5*time.Minute),
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) SetAgentAssetDirs(agentsDir, exeDir string) {
	s.agentsDir = agentsDir
	s.exeDir = exeDir
}

func (s *Server) SetBackupDir(dir string) {
	s.backupDir = dir
}

// SetTrustedProxies configures proxy IP/CIDR entries whose forwarding headers
// (X-Forwarded-For, X-Real-IP, CF-Connecting-IP, X-Forwarded-Host, X-Forwarded-Proto) are trusted.
func (s *Server) SetTrustedProxies(entries []string) {
	var prefixes []netip.Prefix
	for _, raw := range entries {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if p, err := netip.ParsePrefix(v); err == nil {
			p = p.Masked()
			if p.Bits() == 0 && s.logger != nil {
				s.logger.Warn("trusted_proxies entry trusts every address; forwarded client IP headers can be spoofed by anyone", "entry", v)
			}
			prefixes = append(prefixes, p)
			continue
		}
		if addr, err := netip.ParseAddr(v); err == nil {
			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		} else if s.logger != nil {
			s.logger.Warn("ignoring invalid trusted_proxies entry", "entry", v)
		}
	}
	s.trustedProxies = prefixes
}

// SetClientIPHeader optionally names a single-value header (e.g. "CF-Connecting-IP"
// or "X-Real-IP") that trusted proxies always overwrite with the real client IP.
// When empty (the default) only X-Forwarded-For is used, walked right-to-left.
func (s *Server) SetClientIPHeader(name string) {
	s.clientIPHeader = http.CanonicalHeaderKey(strings.TrimSpace(name))
}

// SetSetupToken configures a one-time bootstrap token required for POST /api/setup.
func (s *Server) SetSetupToken(token string) {
	s.setupToken = strings.TrimSpace(token)
}

func (s *Server) isTrustedProxy(remoteAddr string) bool {
	addr, ok := parseHostIP(remoteAddr)
	return ok && s.isTrustedAddr(addr)
}

func (s *Server) isTrustedAddr(addr netip.Addr) bool {
	if len(s.trustedProxies) == 0 {
		return false
	}
	addr = addr.Unmap()
	for _, p := range s.trustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// parseHostIP parses an IP that may carry a port and/or IPv6 brackets
// ("1.2.3.4", "1.2.3.4:80", "[::1]:80", "[::1]", "::1").
func parseHostIP(raw string) (netip.Addr, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return netip.Addr{}, false
	}
	if addr, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
		return addr.Unmap(), true
	}
	if host, _, err := net.SplitHostPort(v); err == nil {
		if addr, err := netip.ParseAddr(host); err == nil {
			return addr.Unmap(), true
		}
	}
	return netip.Addr{}, false
}

func (s *Server) StartBackground(ctx context.Context) {
	go s.hub.StartJanitor(ctx)
	go s.runAlertLoop(ctx)
	go s.runBackupLoop(ctx)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

		if strings.HasPrefix(r.URL.Path, "/api/admin/") ||
			strings.HasPrefix(r.URL.Path, "/api/auth/") ||
			r.URL.Path == "/mcp" {
			w.Header().Set("Cache-Control", "no-store")
		}
		s.mux.ServeHTTP(w, r)
	})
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
	s.mux.HandleFunc("GET /api/nodes/{id}/probes", s.handleNodeProbes)
	s.mux.HandleFunc("GET /api/stream", s.handleStream)
	s.mux.HandleFunc("GET /api/incidents", s.handlePublicIncidents)

	// Prometheus exposition (requires public_view, admin session or MCP token)
	s.mux.HandleFunc("GET /metrics", s.handlePrometheus)

	// Admin endpoints
	s.mux.HandleFunc("GET /api/admin/nodes", s.requireAdmin(s.handleAdminListNodes))
	s.mux.HandleFunc("POST /api/admin/nodes", s.requireAdmin(s.handleAdminCreateNode))
	s.mux.HandleFunc("PUT /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminUpdateNode))
	s.mux.HandleFunc("POST /api/admin/nodes/batch-group", s.requireAdmin(s.handleAdminBatchAssignGroup))
	s.mux.HandleFunc("POST /api/admin/nodes/update-all", s.requireAdmin(s.handleAdminTriggerUpdateAll))
	s.mux.HandleFunc("POST /api/admin/nodes/{id}/update", s.requireAdmin(s.handleAdminTriggerNodeUpdate))
	s.mux.HandleFunc("POST /api/admin/nodes/{id}/rotate-token", s.requireAdmin(s.handleAdminRotateToken))
	s.mux.HandleFunc("DELETE /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminDeleteNode))
	s.mux.HandleFunc("GET /api/admin/node-groups", s.requireAdmin(s.handleAdminListNodeGroups))
	s.mux.HandleFunc("POST /api/admin/node-groups", s.requireAdmin(s.handleAdminCreateNodeGroup))
	s.mux.HandleFunc("PUT /api/admin/node-groups/{id}", s.requireAdmin(s.handleAdminUpdateNodeGroup))
	s.mux.HandleFunc("DELETE /api/admin/node-groups/{id}", s.requireAdmin(s.handleAdminDeleteNodeGroup))
	s.mux.HandleFunc("GET /api/admin/probes", s.requireAdmin(s.handleAdminListProbes))
	s.mux.HandleFunc("POST /api/admin/probes", s.requireAdmin(s.handleAdminCreateProbe))
	s.mux.HandleFunc("PUT /api/admin/probes/{id}", s.requireAdmin(s.handleAdminUpdateProbe))
	s.mux.HandleFunc("DELETE /api/admin/probes/{id}", s.requireAdmin(s.handleAdminDeleteProbe))
	s.mux.HandleFunc("GET /api/admin/settings", s.requireAdmin(s.handleAdminGetSettings))
	s.mux.HandleFunc("PUT /api/admin/settings", s.requireAdmin(s.handleAdminUpdateSettings))
	s.mux.HandleFunc("PUT /api/admin/account", s.requireAdmin(s.handleAdminUpdateAccount))
	s.mux.HandleFunc("POST /api/admin/sessions/revoke-others", s.requireAdmin(s.handleAdminRevokeOtherSessions))
	s.mux.HandleFunc("GET /api/admin/system/stats", s.requireAdmin(s.handleAdminSystemStats))
	s.mux.HandleFunc("POST /api/admin/system/prune", s.requireAdmin(s.handleAdminSystemPrune))
	s.mux.HandleFunc("GET /api/admin/system/export", s.requireAdmin(s.handleAdminSystemExport))
	s.mux.HandleFunc("GET /api/admin/system/export/csv", s.requireAdmin(s.handleAdminExportCSV))
	s.mux.HandleFunc("GET /api/admin/system/backups", s.requireAdmin(s.handleAdminListBackups))
	s.mux.HandleFunc("POST /api/admin/system/backup", s.requireAdmin(s.handleAdminCreateBackup))
	s.mux.HandleFunc("GET /api/admin/system/backup", s.requireAdmin(s.handleAdminDownloadBackup))
	s.mux.HandleFunc("POST /api/admin/system/restore", s.requireAdmin(s.handleAdminRestoreBackup))
	s.mux.HandleFunc("GET /api/admin/system/update/info", s.requireAdmin(s.handleAdminUpdateInfo))
	s.mux.HandleFunc("POST /api/admin/system/update/check", s.requireAdmin(s.handleAdminUpdateCheck))
	s.mux.HandleFunc("POST /api/admin/system/update/github", s.requireAdmin(s.handleAdminUpdateFromGitHub))
	s.mux.HandleFunc("POST /api/admin/system/update/upload", s.requireAdmin(s.handleAdminUpdateUpload))
	s.mux.HandleFunc("POST /api/admin/system/agents/upload", s.requireAdmin(s.handleAdminUploadAgentBinary))
	s.mux.HandleFunc("POST /api/admin/system/agents/sync", s.requireAdmin(s.handleAdminSyncAgents))
	s.mux.HandleFunc("DELETE /api/admin/system/agents/{name}", s.requireAdmin(s.handleAdminDeleteAgentBinary))
	s.mux.HandleFunc("GET /api/admin/alerts/settings", s.requireAdmin(s.handleAdminGetAlertSettings))
	s.mux.HandleFunc("PUT /api/admin/alerts/settings", s.requireAdmin(s.handleAdminUpdateAlertSettings))
	s.mux.HandleFunc("GET /api/admin/alerts", s.requireAdmin(s.handleAdminListAlerts))
	s.mux.HandleFunc("DELETE /api/admin/alerts/{id}", s.requireAdmin(s.handleAdminDeleteAlert))
	s.mux.HandleFunc("POST /api/admin/alerts/test", s.requireAdmin(s.handleAdminTestAlert))
	s.mux.HandleFunc("POST /api/admin/alerts/clear-resolved", s.requireAdmin(s.handleAdminClearResolvedAlerts))
	s.mux.HandleFunc("GET /api/admin/incidents", s.requireAdmin(s.handleAdminListIncidents))
	s.mux.HandleFunc("POST /api/admin/incidents", s.requireAdmin(s.handleAdminCreateIncident))
	s.mux.HandleFunc("PUT /api/admin/incidents/{id}", s.requireAdmin(s.handleAdminUpdateIncident))
	s.mux.HandleFunc("DELETE /api/admin/incidents/{id}", s.requireAdmin(s.handleAdminDeleteIncident))
	s.mux.HandleFunc("GET /api/admin/mcp/tokens", s.requireAdmin(s.handleAdminListMCPTokens))
	s.mux.HandleFunc("POST /api/admin/mcp/tokens", s.requireAdmin(s.handleAdminCreateMCPToken))
	s.mux.HandleFunc("DELETE /api/admin/mcp/tokens/{id}", s.requireAdmin(s.handleAdminDeleteMCPToken))
	s.mux.HandleFunc("PUT /api/admin/mcp/enabled", s.requireAdmin(s.handleAdminSetMCPEnabled))

	// MCP Streamable HTTP endpoint (authenticated via Bearer MCP token)
	s.mux.HandleFunc("/mcp", s.handleMCP)

	// Agent WebSocket & auto-update metadata
	s.mux.HandleFunc("GET /api/agent/ws", s.handleAgentWS)
	s.mux.HandleFunc("GET /api/agent/latest", s.handleAgentLatest)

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

// verifySameOrigin rejects cross-site state-changing browser requests as defense-in-depth alongside SameSite=Lax.
func (s *Server) verifySameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	if secSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); secSite == "cross-site" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	reqHost := strings.TrimSpace(r.Host)
	if s.isTrustedProxy(r.RemoteAddr) {
		if xfHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfHost != "" {
			if first, _, _ := strings.Cut(xfHost, ","); strings.TrimSpace(first) != "" {
				reqHost = strings.TrimSpace(first)
			}
		}
	}
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	// Also allow the explicitly configured public_url origin when behind a reverse proxy.
	if cfg, err := s.store.GetSettings(r.Context()); err == nil && cfg.PublicURL != "" {
		if pu, err := url.Parse(cfg.PublicURL); err == nil && pu.Host != "" && strings.EqualFold(u.Host, pu.Host) {
			return true
		}
	}
	return false
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.verifySameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-site request blocked")
			return
		}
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
	pubURL := ""
	ghMirror := ""
	if authed {
		pubURL = cfg.PublicURL
		ghMirror = cfg.GitHubMirror
	}

	writeJSON(w, http.StatusOK, model.BootstrapStatus{
		Initialized:         init,
		SetupTokenRequired:  !init && s.setupToken != "",
		SiteName:            cfg.SiteName,
		SiteSubtitle:        cfg.SiteSubtitle,
		PublicURL:           pubURL,
		GitHubMirror:        ghMirror,
		PublicView:          cfg.PublicView,
		DefaultViewMode:     cfg.DefaultViewMode,
		OfflineThresholdSec: cfg.OfflineThresholdSec,
		RetentionDays:       cfg.RetentionDays,
		MCPEnabled:          cfg.MCPEnabled,
		Authenticated:       authed,
		Username:            username,
		Version:             version.Version,
		AgentVersion:        version.AgentVersion,
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !s.verifySameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-site request blocked")
		return
	}
	clientIP := s.extractClientIP(r)
	allowed, retryAfter, release := s.authLimit.TryAcquire("setup:" + clientIP)
	if !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
		writeError(w, http.StatusTooManyRequests, "初始化尝试过于频繁，请稍后再试")
		return
	}
	failed := false
	defer func() { release(failed) }()

	var req struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		SiteName   string `json:"site_name"`
		PublicURL  string `json:"public_url"`
		SetupToken string `json:"setup_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	if s.setupToken != "" {
		provided := strings.TrimSpace(req.SetupToken)
		if provided == "" {
			provided = strings.TrimSpace(r.Header.Get("X-Setup-Token"))
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.setupToken)) != 1 {
			failed = true
			writeError(w, http.StatusForbidden, "初始化口令不正确，请查看服务端启动日志")
			return
		}
	}

	userID, err := s.store.SetupAdmin(r.Context(), req.Username, req.Password, req.SiteName, req.PublicURL)
	if errors.Is(err, store.ErrAlreadyInitialized) {
		writeError(w, http.StatusConflict, "Pharos is already initialized")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.authLimit.Reset("setup:" + clientIP)

	tok, expires, err := s.store.CreateSession(r.Context(), userID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	s.setSessionCookie(w, r, tok, expires)

	cfg, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, model.BootstrapStatus{
		Initialized:         true,
		SiteName:            cfg.SiteName,
		SiteSubtitle:        cfg.SiteSubtitle,
		PublicURL:           cfg.PublicURL,
		PublicView:          cfg.PublicView,
		DefaultViewMode:     cfg.DefaultViewMode,
		OfflineThresholdSec: cfg.OfflineThresholdSec,
		RetentionDays:       cfg.RetentionDays,
		MCPEnabled:          cfg.MCPEnabled,
		Authenticated:       true,
		Username:            strings.TrimSpace(req.Username),
		Version:             version.Version,
		AgentVersion:        version.AgentVersion,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.verifySameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-site request blocked")
		return
	}
	init, err := s.store.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if !init {
		writeError(w, http.StatusConflict, "system not initialized")
		return
	}

	clientIP := s.extractClientIP(r)
	allowed, retryAfter, release := s.authLimit.TryAcquire(clientIP)
	if !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
		writeError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}
	failed := false
	defer func() { release(failed) }()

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
		failed = true
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "authentication failed")
		return
	}
	release(false)
	s.authLimit.Reset(clientIP)

	tok, expires, err := s.store.CreateSession(r.Context(), userID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	s.setSessionCookie(w, r, tok, expires)

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      username,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.verifySameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-site request blocked")
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	secure := s.isSecureRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	_, _, authed := s.currentSession(r)
	nodes, err := s.hub.BuildOverviews(r.Context(), authed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load nodes")
		return
	}
	groups, _ := s.store.ListOrderedGroupNames(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "groups": groups})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	id := r.PathValue("id")
	_, _, authed := s.currentSession(r)
	ov, err := s.hub.BuildNodeOverview(r.Context(), id, authed)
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
	_, _, authed := s.currentSession(r)
	node, err := s.store.GetNode(r.Context(), id, false)
	if errors.Is(err, store.ErrNotFound) || (!authed && err == nil && node.HideForGuest) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	fromUnix, toUnix, rng, bucketSec := resolveTimeRange(r, false)
	points, err := s.store.QueryMetricsBetween(r.Context(), id, fromUnix, toUnix, bucketSec)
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

func (s *Server) handleNodeProbes(w http.ResponseWriter, r *http.Request) {
	if ok, code, msg := s.canViewDashboard(r); !ok {
		writeError(w, code, msg)
		return
	}
	id := r.PathValue("id")
	_, _, authed := s.currentSession(r)
	node, err := s.store.GetNode(r.Context(), id, false)
	if errors.Is(err, store.ErrNotFound) || (!authed && err == nil && node.HideForGuest) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	fromUnix, toUnix, rng, bucketSec := resolveTimeRange(r, true)
	series, err := s.store.QueryNodeProbesRange(r.Context(), id, fromUnix, toUnix, bucketSec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query probe results")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id": id,
		"range":   rng,
		"series":  series,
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
		if ok, _, _ := s.canViewDashboard(r); !ok {
			return false
		}
		_, _, authed := s.currentSession(r)
		nodes, err := s.hub.BuildOverviews(r.Context(), authed)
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
		if hi, ok := s.hub.LiveHostInfo(n.ID); ok {
			n.HostInfo = hi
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
		Tags               string  `json:"tags"`
		Note               string  `json:"note"`
		HideForGuest       bool    `json:"hide_for_guest"`
		BandwidthInMbps    int     `json:"bandwidth_in_mbps"`
		BandwidthOutMbps   int     `json:"bandwidth_out_mbps"`
		SortOrder          int     `json:"sort_order"`
		TrafficLimitBytes      uint64  `json:"traffic_limit_bytes"`
		TrafficMode            string  `json:"traffic_mode"`
		TrafficResetDay        *int    `json:"traffic_reset_day"`
		TrafficMonthlyAddBytes uint64  `json:"traffic_monthly_add_bytes"`
		CalibrateUsedBytes     *uint64 `json:"calibrate_used_bytes"`
		BillingPrice       float64   `json:"billing_price"`
		BillingCurrency    string    `json:"billing_currency"`
		BillingCycle       string    `json:"billing_cycle"`
		ExpiresAt          int64     `json:"expires_at"`
		BillingAutoRenew   bool      `json:"billing_auto_renew"`
		ProbeIDs           *[]string `json:"probe_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	resetDay := 1
	if req.TrafficResetDay != nil {
		resetDay = *req.TrafficResetDay
	}
	node, err := s.store.CreateNode(r.Context(), store.NodeUpsertInput{
		Name:         req.Name,
		GroupName:    req.GroupName,
		Region:       req.Region,
		Tags:             req.Tags,
		Note:             req.Note,
		HideForGuest:     req.HideForGuest,
		BandwidthInMbps:  req.BandwidthInMbps,
		BandwidthOutMbps: req.BandwidthOutMbps,
		SortOrder:        req.SortOrder,
		Traffic: model.TrafficConfig{
			LimitBytes:      req.TrafficLimitBytes,
			Mode:            req.TrafficMode,
			ResetDay:        resetDay,
			MonthlyAddBytes: req.TrafficMonthlyAddBytes,
		},
		Billing: model.BillingInfo{
			Price:     req.BillingPrice,
			Currency:  req.BillingCurrency,
			Cycle:     req.BillingCycle,
			ExpiresAt: req.ExpiresAt,
			AutoRenew: req.BillingAutoRenew,
		},
		CalibrateUsedBytes: req.CalibrateUsedBytes,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ProbeIDs != nil {
		if err := s.store.SetNodeProbes(r.Context(), node.ID, *req.ProbeIDs); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to assign probes")
			return
		}
		s.hub.BroadcastProbes(r.Context())
	}
	writeJSON(w, http.StatusCreated, node)
}

func (s *Server) handleAdminUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name               string  `json:"name"`
		GroupName          string  `json:"group_name"`
		Region             string  `json:"region"`
		Tags               string  `json:"tags"`
		Note               string  `json:"note"`
		HideForGuest       bool    `json:"hide_for_guest"`
		BandwidthInMbps    int     `json:"bandwidth_in_mbps"`
		BandwidthOutMbps   int     `json:"bandwidth_out_mbps"`
		SortOrder          int     `json:"sort_order"`
		TrafficLimitBytes      uint64  `json:"traffic_limit_bytes"`
		TrafficMode            string  `json:"traffic_mode"`
		TrafficResetDay        *int    `json:"traffic_reset_day"`
		TrafficMonthlyAddBytes uint64  `json:"traffic_monthly_add_bytes"`
		CalibrateUsedBytes     *uint64 `json:"calibrate_used_bytes"`
		ResetCycleUsage    bool    `json:"reset_cycle_usage"`
		BillingPrice       float64   `json:"billing_price"`
		BillingCurrency    string    `json:"billing_currency"`
		BillingCycle       string    `json:"billing_cycle"`
		ExpiresAt          int64     `json:"expires_at"`
		BillingAutoRenew   bool      `json:"billing_auto_renew"`
		ProbeIDs           *[]string `json:"probe_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	resetDay := 1
	if req.TrafficResetDay != nil {
		resetDay = *req.TrafficResetDay
	}
	node, err := s.store.UpdateNode(r.Context(), id, store.NodeUpsertInput{
		Name:         req.Name,
		GroupName:    req.GroupName,
		Region:       req.Region,
		Tags:             req.Tags,
		Note:             req.Note,
		HideForGuest:     req.HideForGuest,
		BandwidthInMbps:  req.BandwidthInMbps,
		BandwidthOutMbps: req.BandwidthOutMbps,
		SortOrder:        req.SortOrder,
		Traffic: model.TrafficConfig{
			LimitBytes:      req.TrafficLimitBytes,
			Mode:            req.TrafficMode,
			ResetDay:        resetDay,
			MonthlyAddBytes: req.TrafficMonthlyAddBytes,
		},
		Billing: model.BillingInfo{
			Price:     req.BillingPrice,
			Currency:  req.BillingCurrency,
			Cycle:     req.BillingCycle,
			ExpiresAt: req.ExpiresAt,
			AutoRenew: req.BillingAutoRenew,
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
	if req.ProbeIDs != nil {
		if err := s.store.SetNodeProbes(r.Context(), id, *req.ProbeIDs); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to update probe assignments")
			return
		}
		s.hub.BroadcastProbes(r.Context())
	}
	writeJSON(w, http.StatusOK, node)
}

func parseOptionalUpdateSource(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "auto", "controller", "github":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("无效的更新源 %q（仅支持 auto、controller 或 github）", raw)
	}
}

func (s *Server) handleAdminTriggerNodeUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Source string `json:"source"`
	}
	_ = decodeJSON(r, &req)
	source, err := parseOptionalUpdateSource(req.Source)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.GetNode(r.Context(), id, false); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if !s.hub.TriggerNodeUpdate(id, source) {
		writeError(w, http.StatusConflict, "节点当前离线，无法下发更新指令")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"node_id":        id,
		"source":         source,
		"target_version": version.AgentVersion,
	})
}

func (s *Server) handleAdminTriggerUpdateAll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force  bool   `json:"force"`
		Source string `json:"source"`
	}
	_ = decodeJSON(r, &req)
	source, err := parseOptionalUpdateSource(req.Source)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sent, skipped := s.hub.TriggerUpdateAll(!req.Force, version.AgentVersion, source)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"sent_count":     len(sent),
		"node_ids":       sent,
		"skipped_count":  skipped,
		"source":         source,
		"target_version": version.AgentVersion,
	})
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

func (s *Server) handleAdminListProbes(w http.ResponseWriter, r *http.Request) {
	probes, err := s.store.ListProbeTargets(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list probes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"probes": probes})
}

func (s *Server) handleAdminCreateProbe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string   `json:"name"`
		Type         string   `json:"type"`
		Target       string   `json:"target"`
		IntervalSec  int      `json:"interval_sec"`
		Enabled      *bool    `json:"enabled"`
		AllNodes     *bool    `json:"all_nodes"`
		NodeIDs      []string `json:"node_ids"`
		ExpectStatus int      `json:"expect_status"`
		Keyword      string   `json:"keyword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	allNodes := true
	if req.AllNodes != nil {
		allNodes = *req.AllNodes
	} else if len(req.NodeIDs) > 0 {
		allNodes = false
	}
	p, err := s.store.CreateProbeTargetScoped(r.Context(), req.Name, req.Type, req.Target, req.IntervalSec, enabled, req.ExpectStatus, req.Keyword, allNodes, req.NodeIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hub.BroadcastProbes(r.Context())
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleAdminUpdateProbe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name         string   `json:"name"`
		Type         string   `json:"type"`
		Target       string   `json:"target"`
		IntervalSec  int      `json:"interval_sec"`
		Enabled      bool     `json:"enabled"`
		AllNodes     *bool    `json:"all_nodes"`
		NodeIDs      []string `json:"node_ids"`
		ExpectStatus int      `json:"expect_status"`
		Keyword      string   `json:"keyword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	allNodes := true
	if req.AllNodes != nil {
		allNodes = *req.AllNodes
	} else if len(req.NodeIDs) > 0 {
		allNodes = false
	}
	p, err := s.store.UpdateProbeTargetScoped(r.Context(), id, req.Name, req.Type, req.Target, req.IntervalSec, req.Enabled, req.ExpectStatus, req.Keyword, allNodes, req.NodeIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "probe not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hub.BroadcastProbes(r.Context())
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleAdminDeleteProbe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteProbeTarget(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "probe not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete probe")
		return
	}
	s.hub.BroadcastProbes(r.Context())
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
	var req struct {
		SiteName            *string `json:"site_name"`
		SiteSubtitle        *string `json:"site_subtitle"`
		PublicURL           *string `json:"public_url"`
		GitHubMirror        *string `json:"github_mirror"`
		PublicView          *bool   `json:"public_view"`
		DefaultViewMode     *string `json:"default_view_mode"`
		OfflineThresholdSec *int    `json:"offline_threshold_sec"`
		RetentionDays       *int    `json:"retention_days"`
		MCPEnabled          *bool   `json:"mcp_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	if req.RetentionDays != nil {
		if err := validateRetentionDays(*req.RetentionDays); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	current, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	next := store.SiteSettings{
		SiteName:            current.SiteName,
		SiteSubtitle:        current.SiteSubtitle,
		PublicURL:           current.PublicURL,
		GitHubMirror:        current.GitHubMirror,
		PublicView:          current.PublicView,
		DefaultViewMode:     current.DefaultViewMode,
		OfflineThresholdSec: current.OfflineThresholdSec,
		RetentionDays:       current.RetentionDays,
		MCPEnabled:          current.MCPEnabled,
		AlertEnabled:        current.AlertEnabled,
		AlertCPU:            current.AlertCPU,
		AlertMem:            current.AlertMem,
		AlertDisk:           current.AlertDisk,
		AlertTemp:           current.AlertTemp,
		AlertTraffic:        current.AlertTraffic,
		AlertExpireDays:     current.AlertExpireDays,
		AlertProbeLoss:      current.AlertProbeLoss,
		AlertTLSDays:        current.AlertTLSDays,
		AlertHoldCount:      current.AlertHoldCount,
		NotifyWebhook:       current.NotifyWebhook,
		NotifyWebhookKind:   current.NotifyWebhookKind,
		NotifyTelegramToken: current.NotifyTelegramToken,
		NotifyTelegramChat:  current.NotifyTelegramChat,
	}
	if req.SiteName != nil {
		next.SiteName = *req.SiteName
	}
	if req.SiteSubtitle != nil {
		next.SiteSubtitle = *req.SiteSubtitle
	}
	if req.PublicURL != nil {
		next.PublicURL = *req.PublicURL
	}
	if req.GitHubMirror != nil {
		next.GitHubMirror = *req.GitHubMirror
	}
	if req.PublicView != nil {
		next.PublicView = *req.PublicView
	}
	if req.RetentionDays != nil {
		next.RetentionDays = *req.RetentionDays
	}
	if req.DefaultViewMode != nil {
		next.DefaultViewMode = *req.DefaultViewMode
	}
	if req.OfflineThresholdSec != nil {
		next.OfflineThresholdSec = *req.OfflineThresholdSec
	}
	if req.MCPEnabled != nil {
		next.MCPEnabled = *req.MCPEnabled
	}
	if err := s.store.UpdateSettings(r.Context(), next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, _ := s.store.GetSettings(r.Context())
	s.hub.SetOfflineThreshold(cfg.OfflineThresholdSec)
	writeJSON(w, http.StatusOK, cfg.SanitizedCopy())
}

// validateRetentionDays rejects out-of-range retention values instead of letting
// the store silently clamp them (a missing/zero value would otherwise become 1 day
// and the hourly janitor would delete almost all history).
func validateRetentionDays(days int) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("retention_days must be between 1 and 365, got %d", days)
	}
	return nil
}

func (s *Server) currentSessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) handleAdminUpdateAccount(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.currentSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	clientIP := s.extractClientIP(r)
	allowed, retryAfter, release := s.authLimit.TryAcquire("acct:" + clientIP)
	if !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
		writeError(w, http.StatusTooManyRequests, "密码校验失败次数过多，请稍后再试")
		return
	}
	failed := false
	defer func() { release(failed) }()

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewUsername     string `json:"new_username"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	username, revoked, err := s.store.UpdateAdminAccount(
		r.Context(),
		uid,
		req.CurrentPassword,
		req.NewUsername,
		req.NewPassword,
		s.currentSessionToken(r),
	)
	if errors.Is(err, store.ErrInvalidCredentials) {
		failed = true
		writeError(w, http.StatusUnauthorized, "当前密码不正确")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	release(false)
	s.authLimit.Reset("acct:" + clientIP)
	writeJSON(w, http.StatusOK, map[string]any{
		"username":         username,
		"revoked_sessions": revoked,
	})
}

func (s *Server) handleAdminRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.currentSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	revoked, err := s.store.RevokeOtherSessions(r.Context(), uid, s.currentSessionToken(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to revoke sessions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked_sessions": revoked,
	})
}

func (s *Server) handleAdminSystemStats(w http.ResponseWriter, r *http.Request) {
	uid, _, _ := s.currentSession(r)
	stats, err := s.store.GetSystemStats(r.Context(), uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load system stats")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":      stats,
		"version":    version.Version,
		"commit":     version.Commit,
		"uptime_sec": int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleAdminSystemPrune(w http.ResponseWriter, r *http.Request) {
	uid, _, _ := s.currentSession(r)
	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	rep, err := s.store.PruneExpiredData(r.Context(), cfg.RetentionDays)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prune expired data")
		return
	}
	stats, _ := s.store.GetSystemStats(r.Context(), uid)
	writeJSON(w, http.StatusOK, map[string]any{
		"report": rep,
		"stats":  stats,
	})
}

func (s *Server) handleAdminSystemExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	// Never include agent secret tokens in exported config backup.
	nodes, err := s.store.ListNodes(ctx, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load nodes")
		return
	}
	probes, err := s.store.ListProbeTargets(ctx, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load probes")
		return
	}

	payload := map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"version":     version.Version,
		"settings":    cfg.SanitizedCopy(),
		"nodes":       nodes,
		"probes":      probes,
	}
	filename := fmt.Sprintf("pharos-backup-%s.json", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func (s *Server) handleAdminListMCPTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.store.ListMCPTokens(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list MCP tokens")
		return
	}
	cfg, _ := s.store.GetSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"mcp_enabled": cfg.MCPEnabled,
		"tokens":      tokens,
	})
}

func (s *Server) handleAdminCreateMCPToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	created, err := s.store.CreateMCPToken(r.Context(), req.Name, req.Scope)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleAdminDeleteMCPToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteMCPToken(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "token not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete MCP token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminSetMCPEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	if err := s.store.SetMCPEnabled(r.Context(), req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update MCP state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"mcp_enabled": req.Enabled})
}

func (s *Server) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	// Require credentials via HTTP headers only (avoid query-string tokens leaking into proxy logs).
	agentID := strings.TrimSpace(r.Header.Get("X-Agent-ID"))
	token := strings.TrimSpace(r.Header.Get("X-Agent-Token"))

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

	s.hub.HandleAgent(r.Context(), agentID, conn, s.extractClientIP(r))
}

// extractClientIP returns the IP used for rate limiting and the agent peer-IP
// fallback. Forwarding headers are only consulted when the TCP peer is a
// configured trusted proxy, and even then client-supplied values are never
// trusted: X-Forwarded-For is walked from the right (the hop our proxy appended)
// skipping trusted proxies, and the first untrusted address wins. The leftmost
// entries are attacker-controlled because proxies append rather than replace.
func (s *Server) extractClientIP(r *http.Request) string {
	remoteHost := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteHost = host
	}
	remote, ok := parseHostIP(r.RemoteAddr)
	if !ok {
		return remoteHost
	}
	if !s.isTrustedAddr(remote) {
		return remote.String()
	}

	// Explicitly configured single-value header (proxy must overwrite it).
	if s.clientIPHeader != "" {
		if addr, ok := parseHostIP(r.Header.Get(s.clientIPHeader)); ok {
			return addr.String()
		}
	}

	var hops []string
	for _, line := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(line, ",")...)
	}
	client := remote
	for i := len(hops) - 1; i >= 0; i-- {
		addr, ok := parseHostIP(hops[i])
		if !ok {
			// Anything left of a malformed entry cannot be trusted.
			break
		}
		client = addr
		if !s.isTrustedAddr(addr) {
			break
		}
	}
	return client.String()
}

func (s *Server) isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return s.isTrustedProxy(r.RemoteAddr) && strings.EqualFold(forwardedProto(r), "https")
}

// forwardedProto returns the first (client-facing) X-Forwarded-Proto value.
// Callers must check isTrustedProxy first.
func forwardedProto(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.ToLower(strings.TrimSpace(first))
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(scripts.InstallAgentScript)
}

func (s *Server) resolveAgentBinary(name string) (string, bool) {
	type targetPlatform struct {
		goos string
		arch string
	}
	allowed := map[string]targetPlatform{
		"pharos-agent-linux-amd64":       {goos: "linux", arch: "amd64"},
		"pharos-agent-linux-arm64":       {goos: "linux", arch: "arm64"},
		"pharos-agent-darwin-amd64":      {goos: "darwin", arch: "amd64"},
		"pharos-agent-darwin-arm64":      {goos: "darwin", arch: "arm64"},
		"pharos-agent-windows-amd64.exe": {goos: "windows", arch: "amd64"},
	}
	reqTarget, ok := allowed[name]
	if !ok {
		return "", false
	}

	var candidates []string
	if s.agentsDir != "" {
		candidates = append(candidates, filepath.Join(s.agentsDir, name))
	}
	if s.exeDir != "" {
		candidates = append(candidates, filepath.Join(s.exeDir, name))
		if reqTarget.goos == runtime.GOOS && reqTarget.arch == runtime.GOARCH {
			localBin := "pharos-agent"
			if runtime.GOOS == "windows" {
				localBin += ".exe"
			}
			candidates = append(candidates, filepath.Join(s.exeDir, localBin))
		}
	}

	for _, p := range candidates {
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			return p, true
		}
	}
	return "", false
}

func (s *Server) handleAgentLatest(w http.ResponseWriter, r *http.Request) {
	goos := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("os")))
	arch := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("arch")))
	if goos == "" {
		goos = "linux"
	}
	if arch == "" {
		arch = "amd64"
	}

	name := fmt.Sprintf("pharos-agent-%s-%s", goos, arch)
	if goos == "windows" {
		name += ".exe"
	}
	p, ok := s.resolveAgentBinary(name)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"version":   version.AgentVersion,
			"available": false,
		})
		return
	}

	sum, agentVer, err := s.inspectHostedAgent(p, name)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"version":   version.AgentVersion,
			"available": false,
		})
		return
	}
	if agentVer == "" {
		agentVer = version.AgentVersion
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":       agentVer,
		"download_path": "/downloads/" + name,
		"sha256":        sum,
		"available":     true,
	})
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Server) handleDownloadAgent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, ok := s.resolveAgentBinary(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	http.ServeFile(w, r, p)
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
			} else if cleanPath == "index.html" || cleanPath == "sw.js" || cleanPath == "manifest.webmanifest" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.FileServer(http.FS(s.staticFS)).ServeHTTP(w, r)
			return
		}
	}

	// Missing build assets must 404 instead of falling back to index.html. After
	// an update, an open tab asks for chunks of the previous build; answering
	// those with HTML + 200 made the lazy import fail with a MIME error and let
	// the service worker cache that HTML under the JS URL.
	if strings.HasPrefix(cleanPath, "assets/") || strings.HasPrefix(cleanPath, "fonts/") {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}

	// Fallback to index.html for client-side SPA routes.
	indexBytes, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		http.Error(w, "frontend not built (run make build)", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	secure := s.isSecureRequest(r)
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

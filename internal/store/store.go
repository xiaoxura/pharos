package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"

	"github.com/xiaoxura/pharos/internal/model"
)

var (
	ErrAlreadyInitialized = errors.New("system already initialized")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrNotFound           = errors.New("not found")
	ErrStaleTrafficState  = errors.New("stale traffic state")

	safeURLHostRegexp = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)
	safeURLPathRegexp = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)
)

func isForeignKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "FOREIGN KEY CONSTRAINT FAILED") || strings.Contains(msg, "SQLITE_CONSTRAINT_FOREIGNKEY")
}

type Store struct {
	dbMu   sync.RWMutex
	db     *sql.DB
	dbPath string
}

type SiteSettings struct {
	SiteName            string `json:"site_name"`
	SiteSubtitle        string `json:"site_subtitle"`
	PublicURL           string `json:"public_url"`
	GitHubMirror        string `json:"github_mirror"`
	PublicView          bool   `json:"public_view"`
	DefaultViewMode     string `json:"default_view_mode"`
	OfflineThresholdSec int    `json:"offline_threshold_sec"`
	RetentionDays       int    `json:"retention_days"`
	MCPEnabled          bool   `json:"mcp_enabled"`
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

// SanitizedCopy returns a copy of SiteSettings with notification secrets cleared
// so config exports and non-secret APIs never leak webhook keys or bot tokens.
func (c SiteSettings) SanitizedCopy() SiteSettings {
	c.NotifyWebhook = ""
	c.NotifyTelegramToken = ""
	return c
}

// NormalizePublicURL cleans a user-provided domain/IP/URL into a canonical
// origin (e.g. "probe.example.com" -> "https://probe.example.com",
// "1.2.3.4:28080" -> "http://1.2.3.4:28080"). Empty input returns "".
func NormalizePublicURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if !strings.Contains(s, "://") {
		// Bare IP, localhost, or explicit non-443 port defaults to http://;
		// bare domain names default to https://.
		hostPart := s
		if idx := strings.IndexByte(hostPart, '/'); idx >= 0 {
			hostPart = hostPart[:idx]
		}
		h, p, splitErr := net.SplitHostPort(hostPart)
		scheme := "https"
		if splitErr == nil {
			if p != "443" {
				scheme = "http"
			}
			hostPart = h
		} else {
			cleanH := strings.Trim(hostPart, "[]")
			if cleanH == "localhost" || net.ParseIP(cleanH) != nil {
				scheme = "http"
			}
		}
		s = scheme + "://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid public_url %q", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("public_url must not contain credentials, query, or fragment")
	}
	hostName := strings.Trim(u.Hostname(), "[]")
	if hostName == "" || !safeURLHostRegexp.MatchString(hostName) {
		return "", fmt.Errorf("invalid public_url host %q", u.Hostname())
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath != "" && !safeURLPathRegexp.MatchString(cleanPath) {
		return "", fmt.Errorf("public_url path contains disallowed characters")
	}
	out := u.Scheme + "://" + u.Host
	if cleanPath != "" {
		out += cleanPath
	}
	return out, nil
}

// NormalizeGitHubMirror validates and normalizes an optional HTTPS GitHub mirror
// prefix (e.g. "https://gh-proxy.org" -> "https://gh-proxy.org/"). Empty returns "".
func NormalizeGitHubMirror(raw string) (string, error) {
	m := strings.TrimSpace(raw)
	if m == "" {
		return "", nil
	}
	u, err := url.Parse(m)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("镜像前缀必须是有效的 https:// 地址（不能包含参数或凭证）")
	}
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return "", errors.New("镜像地址不能指向本机")
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return "", errors.New("镜像地址不能指向本机")
	}
	return strings.TrimRight(m, "/") + "/", nil
}

func sqliteDSN(dbPath string) string {
	const pragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	if dbPath == ":memory:" {
		return "file::memory:?" + pragmas
	}
	if strings.HasPrefix(dbPath, "file:") {
		if strings.Contains(dbPath, "?") {
			return dbPath + "&" + pragmas
		}
		return dbPath + "?" + pragmas
	}
	slashed := filepath.ToSlash(dbPath)
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(slashed)
	return "file:" + escaped + "?" + pragmas
}

func openSQLite(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// Single writer connection prevents SQLITE_BUSY under concurrent agent updates.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %s: %w", dbPath, err)
	}
	return db, nil
}

func Open(dbPath string) (*Store, error) {
	db, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, dbPath: dbPath}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Refresh planner statistics (cheap, bounded analysis). Without them SQLite
	// full-scans probe_results for the 30s alert window queries instead of
	// using a range/skip-scan.
	_, _ = db.Exec(`PRAGMA optimize=0x10002`)
	return s, nil
}

// Optimize lets SQLite refresh query-planner statistics where they are stale.
// Recommended to run periodically on long-lived connections.
func (s *Store) Optimize(ctx context.Context) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `PRAGMA optimize`)
	return err
}

func (s *Store) Close() error {
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_groups (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	group_name TEXT NOT NULL DEFAULT '',
	region TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	token TEXT NOT NULL,
	sort_order INTEGER NOT NULL DEFAULT 0,
	host_info_json TEXT NOT NULL DEFAULT '',
	last_seen_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS metrics (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	ts INTEGER NOT NULL,
	cpu_percent REAL NOT NULL,
	mem_used INTEGER NOT NULL,
	mem_total INTEGER NOT NULL,
	mem_percent REAL NOT NULL,
	swap_used INTEGER NOT NULL,
	swap_total INTEGER NOT NULL,
	disk_used INTEGER NOT NULL,
	disk_total INTEGER NOT NULL,
	disk_percent REAL NOT NULL,
	load1 REAL NOT NULL,
	load5 REAL NOT NULL,
	load15 REAL NOT NULL,
	net_in_speed INTEGER NOT NULL,
	net_out_speed INTEGER NOT NULL,
	net_in_total INTEGER NOT NULL,
	net_out_total INTEGER NOT NULL,
	uptime INTEGER NOT NULL,
	process_count INTEGER NOT NULL,
	tcp_conn_count INTEGER NOT NULL,
	udp_conn_count INTEGER NOT NULL,
	PRIMARY KEY (node_id, ts)
);

-- Retention pruning and time-window scans filter on ts alone, which the
-- (node_id, ts) primary key cannot serve.
CREATE INDEX IF NOT EXISTS idx_metrics_ts ON metrics(ts);

CREATE TABLE IF NOT EXISTS probe_targets (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	target TEXT NOT NULL,
	interval_sec INTEGER NOT NULL DEFAULT 60,
	enabled INTEGER NOT NULL DEFAULT 1,
	all_nodes INTEGER NOT NULL DEFAULT 1,
	expect_status INTEGER NOT NULL DEFAULT 0,
	keyword TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS probe_target_nodes (
	target_id TEXT NOT NULL REFERENCES probe_targets(id) ON DELETE CASCADE,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	PRIMARY KEY (target_id, node_id)
);

CREATE INDEX IF NOT EXISTS idx_probe_target_nodes_node ON probe_target_nodes(node_id);

CREATE TABLE IF NOT EXISTS probe_results (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	target_id TEXT NOT NULL REFERENCES probe_targets(id) ON DELETE CASCADE,
	ts INTEGER NOT NULL,
	latency_ms REAL NOT NULL,
	success INTEGER NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	extra REAL NOT NULL DEFAULT 0,
	PRIMARY KEY (node_id, target_id, ts)
);

-- ts: retention pruning and the 30s alert scans (RecentProbeStats/RecentTLSProbeStatus).
-- (target_id, ts): per-target lookups and the ON DELETE CASCADE from probe_targets.
CREATE INDEX IF NOT EXISTS idx_probe_results_ts ON probe_results(ts);
CREATE INDEX IF NOT EXISTS idx_probe_results_target_ts ON probe_results(target_id, ts);

CREATE TABLE IF NOT EXISTS mcp_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	prefix TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'read',
	last_used_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS alerts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	node_name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	severity TEXT NOT NULL DEFAULT 'warning',
	status TEXT NOT NULL DEFAULT 'firing',
	title TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	value REAL NOT NULL DEFAULT 0,
	threshold REAL NOT NULL DEFAULT 0,
	started_at INTEGER NOT NULL,
	resolved_at INTEGER NOT NULL DEFAULT 0,
	notified_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_alerts_node_kind ON alerts(node_id, kind, status);
CREATE INDEX IF NOT EXISTS idx_alerts_started ON alerts(started_at DESC);

CREATE TABLE IF NOT EXISTS incidents (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'notice',
	level TEXT NOT NULL DEFAULT 'info',
	starts_at INTEGER NOT NULL,
	ends_at INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS availability (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	day INTEGER NOT NULL,
	online_sec INTEGER NOT NULL DEFAULT 0,
	total_sec INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (node_id, day)
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}

	defaults := map[string]string{
		"site_name":             "Pharos",
		"site_subtitle":         "",
		"public_url":            "",
		"public_view":           "true",
		"default_view_mode":     "card",
		"offline_threshold_sec": "45",
		"retention_days":        "7",
		"mcp_enabled":           "true",
		"alert_enabled":         "true",
		"alert_cpu":             "90",
		"alert_mem":             "90",
		"alert_disk":            "90",
		"alert_temp":            "85",
		"alert_traffic":         "90",
		"alert_expire_days":     "7",
		"alert_probe_loss":      "50",
		"alert_tls_days":        "14",
		"alert_hold_count":      "2",
		"notify_webhook":        "",
		"notify_webhook_kind":   "generic",
		"notify_telegram_token": "",
		"notify_telegram_chat":  "",
	}
	for k, v := range defaults {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return fmt.Errorf("seed setting %s: %w", k, err)
		}
	}
	if err := s.ensureNodeColumns(); err != nil {
		return err
	}
	if err := s.ensureMetricColumns(); err != nil {
		return err
	}
	if err := s.ensureProbeColumns(); err != nil {
		return err
	}
	return s.seedNodeGroups()
}

func (s *Store) ensureMetricColumns() error {
	rows, err := s.db.Query(`PRAGMA table_info(metrics)`)
	if err != nil {
		return fmt.Errorf("inspect metrics table: %w", err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	rows.Close()

	migrations := []struct {
		col string
		ddl string
	}{
		{"disk_read_speed", "ALTER TABLE metrics ADD COLUMN disk_read_speed INTEGER NOT NULL DEFAULT 0"},
		{"disk_write_speed", "ALTER TABLE metrics ADD COLUMN disk_write_speed INTEGER NOT NULL DEFAULT 0"},
		{"temperature", "ALTER TABLE metrics ADD COLUMN temperature REAL NOT NULL DEFAULT 0"},
		{"extra_json", "ALTER TABLE metrics ADD COLUMN extra_json TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range migrations {
		if !existing[m.col] {
			if _, err := s.db.Exec(m.ddl); err != nil {
				return fmt.Errorf("add metric column %s: %w", m.col, err)
			}
		}
	}
	return nil
}

func (s *Store) ensureProbeColumns() error {
	rows, err := s.db.Query(`PRAGMA table_info(probe_targets)`)
	if err != nil {
		return fmt.Errorf("inspect probe_targets table: %w", err)
	}
	targetCols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		targetCols[name] = true
	}
	rows.Close()
	for _, m := range []struct{ col, ddl string }{
		{"all_nodes", "ALTER TABLE probe_targets ADD COLUMN all_nodes INTEGER NOT NULL DEFAULT 1"},
		{"expect_status", "ALTER TABLE probe_targets ADD COLUMN expect_status INTEGER NOT NULL DEFAULT 0"},
		{"keyword", "ALTER TABLE probe_targets ADD COLUMN keyword TEXT NOT NULL DEFAULT ''"},
	} {
		if !targetCols[m.col] {
			if _, err := s.db.Exec(m.ddl); err != nil {
				return fmt.Errorf("add probe_targets column %s: %w", m.col, err)
			}
		}
	}

	rows, err = s.db.Query(`PRAGMA table_info(probe_results)`)
	if err != nil {
		return fmt.Errorf("inspect probe_results table: %w", err)
	}
	resultCols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		resultCols[name] = true
	}
	rows.Close()
	for _, m := range []struct{ col, ddl string }{
		{"detail", "ALTER TABLE probe_results ADD COLUMN detail TEXT NOT NULL DEFAULT ''"},
		{"extra", "ALTER TABLE probe_results ADD COLUMN extra REAL NOT NULL DEFAULT 0"},
	} {
		if !resultCols[m.col] {
			if _, err := s.db.Exec(m.ddl); err != nil {
				return fmt.Errorf("add probe_results column %s: %w", m.col, err)
			}
		}
	}
	return nil
}

func (s *Store) ensureNodeColumns() error {
	rows, err := s.db.Query(`PRAGMA table_info(nodes)`)
	if err != nil {
		return fmt.Errorf("inspect nodes table: %w", err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	rows.Close()

	migrations := []struct {
		col string
		ddl string
	}{
		{"traffic_limit", "ALTER TABLE nodes ADD COLUMN traffic_limit INTEGER NOT NULL DEFAULT 0"},
		{"traffic_mode", "ALTER TABLE nodes ADD COLUMN traffic_mode TEXT NOT NULL DEFAULT 'both'"},
		{"traffic_reset_day", "ALTER TABLE nodes ADD COLUMN traffic_reset_day INTEGER NOT NULL DEFAULT 1"},
		{"traffic_monthly_add", "ALTER TABLE nodes ADD COLUMN traffic_monthly_add INTEGER NOT NULL DEFAULT 0"},
		{"traffic_cycle_start", "ALTER TABLE nodes ADD COLUMN traffic_cycle_start INTEGER NOT NULL DEFAULT 0"},
		{"traffic_used_in", "ALTER TABLE nodes ADD COLUMN traffic_used_in INTEGER NOT NULL DEFAULT 0"},
		{"traffic_used_out", "ALTER TABLE nodes ADD COLUMN traffic_used_out INTEGER NOT NULL DEFAULT 0"},
		{"traffic_offset", "ALTER TABLE nodes ADD COLUMN traffic_offset INTEGER NOT NULL DEFAULT 0"},
		{"last_raw_net_in", "ALTER TABLE nodes ADD COLUMN last_raw_net_in INTEGER NOT NULL DEFAULT 0"},
		{"last_raw_net_out", "ALTER TABLE nodes ADD COLUMN last_raw_net_out INTEGER NOT NULL DEFAULT 0"},
		{"billing_price", "ALTER TABLE nodes ADD COLUMN billing_price REAL NOT NULL DEFAULT 0"},
		{"billing_currency", "ALTER TABLE nodes ADD COLUMN billing_currency TEXT NOT NULL DEFAULT 'CNY'"},
		{"billing_cycle", "ALTER TABLE nodes ADD COLUMN billing_cycle TEXT NOT NULL DEFAULT ''"},
		{"expires_at", "ALTER TABLE nodes ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0"},
		{"billing_auto_renew", "ALTER TABLE nodes ADD COLUMN billing_auto_renew INTEGER NOT NULL DEFAULT 0"},
		{"tags", "ALTER TABLE nodes ADD COLUMN tags TEXT NOT NULL DEFAULT ''"},
		{"hide_for_guest", "ALTER TABLE nodes ADD COLUMN hide_for_guest INTEGER NOT NULL DEFAULT 0"},
		{"bandwidth_in_mbps", "ALTER TABLE nodes ADD COLUMN bandwidth_in_mbps INTEGER NOT NULL DEFAULT 0"},
		{"bandwidth_out_mbps", "ALTER TABLE nodes ADD COLUMN bandwidth_out_mbps INTEGER NOT NULL DEFAULT 0"},
		{"latest_detail_json", "ALTER TABLE nodes ADD COLUMN latest_detail_json TEXT NOT NULL DEFAULT ''"},
		{"traffic_version", "ALTER TABLE nodes ADD COLUMN traffic_version INTEGER NOT NULL DEFAULT 0"},
	}

	for _, m := range migrations {
		if !existing[m.col] {
			if _, err := s.db.Exec(m.ddl); err != nil {
				return fmt.Errorf("add column %s: %w", m.col, err)
			}
		}
	}
	return nil
}

// IsInitialized returns true once at least one admin user exists.
func (s *Store) IsInitialized(ctx context.Context) (bool, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// SetupAdmin creates the very first administrator account atomically.
func (s *Store) SetupAdmin(ctx context.Context, username, password, siteName, publicURL string) (int64, error) {
	username = strings.TrimSpace(username)
	if len(username) < 2 || len(username) > 64 {
		return 0, errors.New("username must be 2 to 64 characters")
	}
	if len(password) < 6 {
		return 0, errors.New("password must be at least 6 characters")
	}
	normURL, err := NormalizePublicURL(publicURL)
	if err != nil {
		return 0, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, fmt.Errorf("hash password: %w", err)
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return 0, err
	}
	if count > 0 {
		return 0, ErrAlreadyInitialized
	}

	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx, `INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)`, username, string(hash), now)
	if err != nil {
		return 0, err
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if name := strings.TrimSpace(siteName); name != "" {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES ('site_name', ?)`, name); err != nil {
			return 0, err
		}
	}
	if normURL != "" {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES ('public_url', ?)`, normURL); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return userID, nil
}

func (s *Store) Authenticate(ctx context.Context, username, password string) (int64, string, error) {
	s.dbMu.RLock()
	var id int64
	var name, hash string
	err := s.db.QueryRowContext(ctx, `SELECT id, username, password_hash FROM users WHERE username = ?`, strings.TrimSpace(username)).Scan(&id, &name, &hash)
	s.dbMu.RUnlock()
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrInvalidCredentials
	}
	if err != nil {
		return 0, "", err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return 0, "", ErrInvalidCredentials
	}
	return id, name, nil
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration) (string, time.Time, error) {
	token, err := randomHex(32)
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	expires := now.Add(ttl)
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err = s.db.ExecContext(ctx, `INSERT INTO sessions (token, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`, hashSessionToken(token), userID, expires.Unix(), now.Unix())
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (s *Store) ValidateSession(ctx context.Context, token string) (int64, string, bool, error) {
	if token == "" {
		return 0, "", false, nil
	}
	hashed := hashSessionToken(token)
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var userID int64
	var username string
	var expiresAt int64
	err := s.db.QueryRowContext(ctx, `
SELECT s.user_id, u.username, s.expires_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token = ?`, hashed).Scan(&userID, &username, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	if time.Now().Unix() > expiresAt {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, hashed)
		return 0, "", false, nil
	}
	return userID, username, true, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, hashSessionToken(token))
	return err
}

func (s *Store) PruneExpiredSessions(ctx context.Context) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().Unix())
	return err
}

func (s *Store) GetSettings(ctx context.Context) (SiteSettings, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	cfg := SiteSettings{
		SiteName:            "Pharos",
		SiteSubtitle:        "",
		PublicView:          true,
		DefaultViewMode:     "card",
		OfflineThresholdSec: 45,
		RetentionDays:       7,
		MCPEnabled:          true,
		AlertEnabled:        true,
		AlertCPU:            90,
		AlertMem:            90,
		AlertDisk:           90,
		AlertTemp:           85,
		AlertTraffic:        90,
		AlertExpireDays:     7,
		AlertProbeLoss:      50,
		AlertTLSDays:        14,
		AlertHoldCount:      2,
		NotifyWebhookKind:   "generic",
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return cfg, err
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return cfg, err
		}
		switch k {
		case "site_name":
			if v != "" {
				cfg.SiteName = v
			}
		case "site_subtitle":
			cfg.SiteSubtitle = v
		case "public_url":
			cfg.PublicURL = v
		case "github_mirror":
			cfg.GitHubMirror = v
		case "public_view":
			cfg.PublicView = v == "true"
		case "default_view_mode":
			if v == "table" || v == "card" {
				cfg.DefaultViewMode = v
			}
		case "offline_threshold_sec":
			if n, err := strconv.Atoi(v); err == nil && n >= 10 && n <= 300 {
				cfg.OfflineThresholdSec = n
			}
		case "retention_days":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.RetentionDays = n
			}
		case "mcp_enabled":
			cfg.MCPEnabled = v == "true"
		case "alert_enabled":
			cfg.AlertEnabled = v == "true"
		case "alert_cpu":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.AlertCPU = n
			}
		case "alert_mem":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.AlertMem = n
			}
		case "alert_disk":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.AlertDisk = n
			}
		case "alert_temp":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 150 {
				cfg.AlertTemp = n
			}
		case "alert_traffic":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.AlertTraffic = n
			}
		case "alert_expire_days":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 365 {
				cfg.AlertExpireDays = n
			}
		case "alert_probe_loss":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				cfg.AlertProbeLoss = n
			}
		case "alert_tls_days":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 90 {
				cfg.AlertTLSDays = n
			}
		case "alert_hold_count":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 10 {
				cfg.AlertHoldCount = n
			}
		case "notify_webhook":
			cfg.NotifyWebhook = v
		case "notify_webhook_kind":
			cfg.NotifyWebhookKind = NormalizeWebhookKind(v)
		case "notify_telegram_token":
			cfg.NotifyTelegramToken = v
		case "notify_telegram_chat":
			cfg.NotifyTelegramChat = v
		}
	}
	return cfg, rows.Err()
}

func (s *Store) UpdateSettings(ctx context.Context, cfg SiteSettings) error {
	if strings.TrimSpace(cfg.SiteName) == "" {
		cfg.SiteName = "Pharos"
	}
	subtitle := strings.TrimSpace(cfg.SiteSubtitle)
	if len([]rune(subtitle)) > 200 {
		subtitle = string([]rune(subtitle)[:200])
	}
	normURL, err := NormalizePublicURL(cfg.PublicURL)
	if err != nil {
		return err
	}
	normMirror, err := NormalizeGitHubMirror(cfg.GitHubMirror)
	if err != nil {
		return err
	}
	if cfg.DefaultViewMode != "table" {
		cfg.DefaultViewMode = "card"
	}
	if cfg.OfflineThresholdSec == 0 {
		cfg.OfflineThresholdSec = 45
	}
	if cfg.OfflineThresholdSec < 10 {
		cfg.OfflineThresholdSec = 10
	}
	if cfg.OfflineThresholdSec > 300 {
		cfg.OfflineThresholdSec = 300
	}
	if cfg.RetentionDays < 1 {
		cfg.RetentionDays = 1
	}
	if cfg.RetentionDays > 365 {
		cfg.RetentionDays = 365
	}
	if cfg.AlertCPU < 0 {
		cfg.AlertCPU = 0
	} else if cfg.AlertCPU > 100 {
		cfg.AlertCPU = 100
	}
	if cfg.AlertMem < 0 {
		cfg.AlertMem = 0
	} else if cfg.AlertMem > 100 {
		cfg.AlertMem = 100
	}
	if cfg.AlertDisk < 0 {
		cfg.AlertDisk = 0
	} else if cfg.AlertDisk > 100 {
		cfg.AlertDisk = 100
	}
	if cfg.AlertTemp < 0 {
		cfg.AlertTemp = 0
	} else if cfg.AlertTemp > 150 {
		cfg.AlertTemp = 150
	}
	if cfg.AlertTraffic < 0 {
		cfg.AlertTraffic = 0
	} else if cfg.AlertTraffic > 100 {
		cfg.AlertTraffic = 100
	}
	if cfg.AlertExpireDays < 0 {
		cfg.AlertExpireDays = 0
	} else if cfg.AlertExpireDays > 365 {
		cfg.AlertExpireDays = 365
	}
	if cfg.AlertProbeLoss < 0 {
		cfg.AlertProbeLoss = 0
	} else if cfg.AlertProbeLoss > 100 {
		cfg.AlertProbeLoss = 100
	}
	if cfg.AlertTLSDays < 0 {
		cfg.AlertTLSDays = 0
	} else if cfg.AlertTLSDays > 90 {
		cfg.AlertTLSDays = 90
	}
	if cfg.AlertHoldCount < 1 {
		cfg.AlertHoldCount = 1
	} else if cfg.AlertHoldCount > 10 {
		cfg.AlertHoldCount = 10
	}
	cfg.NotifyWebhook = strings.TrimSpace(cfg.NotifyWebhook)
	cfg.NotifyWebhookKind = NormalizeWebhookKind(cfg.NotifyWebhookKind)
	if len(cfg.NotifyWebhook) > 500 {
		cfg.NotifyWebhook = cfg.NotifyWebhook[:500]
	}
	if cfg.NotifyWebhook != "" {
		if err := validateHTTPURL(cfg.NotifyWebhook); err != nil {
			return errors.New("通知 Webhook 地址必须是有效的 http(s) URL")
		}
	}
	cfg.NotifyTelegramToken = strings.TrimSpace(cfg.NotifyTelegramToken)
	cfg.NotifyTelegramChat = strings.TrimSpace(cfg.NotifyTelegramChat)
	if len(cfg.NotifyTelegramToken) > 200 || len(cfg.NotifyTelegramChat) > 100 {
		return errors.New("Telegram 配置过长")
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	pairs := map[string]string{
		"site_name":             strings.TrimSpace(cfg.SiteName),
		"site_subtitle":         subtitle,
		"public_url":            normURL,
		"github_mirror":         normMirror,
		"public_view":           strconv.FormatBool(cfg.PublicView),
		"default_view_mode":     cfg.DefaultViewMode,
		"offline_threshold_sec": strconv.Itoa(cfg.OfflineThresholdSec),
		"retention_days":        strconv.Itoa(cfg.RetentionDays),
		"mcp_enabled":           strconv.FormatBool(cfg.MCPEnabled),
		"alert_enabled":         strconv.FormatBool(cfg.AlertEnabled),
		"alert_cpu":             strconv.Itoa(cfg.AlertCPU),
		"alert_mem":             strconv.Itoa(cfg.AlertMem),
		"alert_disk":            strconv.Itoa(cfg.AlertDisk),
		"alert_temp":            strconv.Itoa(cfg.AlertTemp),
		"alert_traffic":         strconv.Itoa(cfg.AlertTraffic),
		"alert_expire_days":     strconv.Itoa(cfg.AlertExpireDays),
		"alert_probe_loss":      strconv.Itoa(cfg.AlertProbeLoss),
		"alert_tls_days":        strconv.Itoa(cfg.AlertTLSDays),
		"alert_hold_count":      strconv.Itoa(cfg.AlertHoldCount),
		"notify_webhook":        cfg.NotifyWebhook,
		"notify_webhook_kind":   cfg.NotifyWebhookKind,
		"notify_telegram_token": cfg.NotifyTelegramToken,
		"notify_telegram_chat":  cfg.NotifyTelegramChat,
	}
	for k, v := range pairs {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func NormalizeWebhookKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "feishu", "dingtalk", "wecom", "bark", "discord":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "generic"
	}
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("invalid http url")
	}
	return nil
}

func (s *Store) SetMCPEnabled(ctx context.Context, enabled bool) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO settings (key, value) VALUES ('mcp_enabled', ?)`,
		strconv.FormatBool(enabled),
	)
	return err
}

type NodeUpsertInput struct {
	Name               string
	GroupName          string
	Region             string
	Tags               string
	Note               string
	HideForGuest       bool
	BandwidthInMbps    int
	BandwidthOutMbps   int
	SortOrder          int
	Traffic            model.TrafficConfig
	Billing            model.BillingInfo
	CalibrateUsedBytes *uint64
	ResetCycleUsage    bool
}

func normalizeTags(raw string) string {
	s := strings.TrimSpace(raw)
	runes := []rune(s)
	if len(runes) > 200 {
		s = string(runes[:200])
	}
	return s
}

func normalizeBilling(b model.BillingInfo) model.BillingInfo {
	if b.Price < 0 {
		b.Price = 0
	}
	b.Currency = strings.ToUpper(strings.TrimSpace(b.Currency))
	if b.Currency == "" {
		b.Currency = "CNY"
	}
	switch b.Cycle {
	case "monthly", "quarterly", "semiannual", "annual", "onetime":
	default:
		b.Cycle = ""
	}
	if b.ExpiresAt < 0 {
		b.ExpiresAt = 0
	}
	if b.Cycle == "" || b.Cycle == "onetime" {
		b.AutoRenew = false
	}
	return b
}

func billingCycleMonths(cycle string) int {
	switch cycle {
	case "monthly":
		return 1
	case "quarterly":
		return 3
	case "semiannual":
		return 6
	case "annual":
		return 12
	default:
		return 0
	}
}

// AdvanceBillingExpiry rolls an expired auto-renewing subscription forward by its recurring cycle
// until it is strictly after now. Returns (newExpiresAt, changed).
func AdvanceBillingExpiry(b model.BillingInfo, now time.Time) (int64, bool) {
	if !b.AutoRenew || b.ExpiresAt <= 0 {
		return b.ExpiresAt, false
	}
	months := billingCycleMonths(b.Cycle)
	if months <= 0 {
		return b.ExpiresAt, false
	}
	nowUnix := now.Unix()
	if b.ExpiresAt > nowUnix {
		return b.ExpiresAt, false
	}

	cur := time.Unix(b.ExpiresAt, 0).In(now.Location())
	y, m, origDay := cur.Date()
	hh, mm, ss := cur.Clock()

	for step := 1; step <= 1200; step++ {
		ny, nm := addMonths(y, m, months*step)
		day := origDay
		if maxD := daysInMonth(ny, nm, now.Location()); day > maxD {
			day = maxD
		}
		cand := time.Date(ny, nm, day, hh, mm, ss, 0, now.Location())
		if cand.Unix() > nowUnix {
			return cand.Unix(), true
		}
	}
	return b.ExpiresAt, false
}

// AdvanceAutoRenewNodes persists rolled-forward expiration dates for auto-renewing nodes whose
// current expiration timestamp has passed.
func (s *Store) AdvanceAutoRenewNodes(ctx context.Context, now time.Time) (int, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	nowUnix := now.Unix()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, billing_cycle, expires_at
FROM nodes
WHERE billing_auto_renew = 1 AND expires_at > 0 AND expires_at <= ?`, nowUnix)
	if err != nil {
		return 0, err
	}
	type pending struct {
		id    string
		cycle string
		exp   int64
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.cycle, &p.exp); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	updated := 0
	for _, p := range list {
		nextExp, changed := AdvanceBillingExpiry(model.BillingInfo{
			Cycle:     p.cycle,
			ExpiresAt: p.exp,
			AutoRenew: true,
		}, now)
		if !changed {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE nodes SET expires_at = ?, updated_at = ? WHERE id = ?`, nextExp, nowUnix, p.id); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

func (s *Store) CreateNode(ctx context.Context, in NodeUpsertInput) (model.Node, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return model.Node{}, errors.New("node name is required")
	}
	id, err := randomHex(6)
	if err != nil {
		return model.Node{}, err
	}
	token, err := randomHex(24)
	if err != nil {
		return model.Node{}, err
	}
	now := time.Now()
	ts := now.Unix()
	mode := NormalizeTrafficMode(in.Traffic.Mode)
	resetDay := NormalizeResetDay(in.Traffic.ResetDay)
	monthlyAdd := in.Traffic.MonthlyAddBytes
	if resetDay == 0 {
		monthlyAdd = 0
	}
	cycleStartUnix := ts
	if resetDay > 0 {
		cycleStart, _ := CycleBounds(now, resetDay)
		cycleStartUnix = cycleStart.Unix()
	}
	billing := normalizeBilling(in.Billing)

	var offset int64
	if in.CalibrateUsedBytes != nil {
		offset = int64(*in.CalibrateUsedBytes)
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	hideInt := 0
	if in.HideForGuest {
		hideInt = 1
	}
	bwIn := max(0, in.BandwidthInMbps)
	bwOut := max(0, in.BandwidthOutMbps)
	autoRenewInt := 0
	if billing.AutoRenew {
		autoRenewInt = 1
	}

	_, err = s.db.ExecContext(ctx, `
INSERT INTO nodes (
	id, name, group_name, region, tags, note, hide_for_guest, bandwidth_in_mbps, bandwidth_out_mbps, token, sort_order,
	host_info_json, last_seen_at, created_at, updated_at,
	traffic_limit, traffic_mode, traffic_reset_day, traffic_monthly_add, traffic_cycle_start,
	traffic_used_in, traffic_used_out, traffic_offset, last_raw_net_in, last_raw_net_out,
	billing_price, billing_currency, billing_cycle, expires_at, billing_auto_renew
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 0, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, 0, 0, ?, ?, ?, ?, ?)`,
		id, name, strings.TrimSpace(in.GroupName), strings.TrimSpace(in.Region), normalizeTags(in.Tags),
		strings.TrimSpace(in.Note), hideInt, bwIn, bwOut,
		token, in.SortOrder, ts, ts,
		in.Traffic.LimitBytes, mode, resetDay, monthlyAdd, cycleStartUnix, offset,
		billing.Price, billing.Currency, billing.Cycle, billing.ExpiresAt, autoRenewInt,
	)
	if err != nil {
		return model.Node{}, err
	}
	if gn := strings.TrimSpace(in.GroupName); gn != "" {
		_ = s.ensureNodeGroupExec(ctx, s.db, gn, ts)
	}
	return s.getNodeLocked(ctx, id, true)
}

func (s *Store) UpdateNode(ctx context.Context, id string, in NodeUpsertInput) (model.Node, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return model.Node{}, errors.New("node name is required")
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Node{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var cur TrafficState
	err = tx.QueryRowContext(ctx, `
SELECT traffic_limit, traffic_mode, traffic_reset_day, traffic_monthly_add, traffic_cycle_start,
	traffic_used_in, traffic_used_out, traffic_offset, last_raw_net_in, last_raw_net_out, traffic_version
FROM nodes WHERE id = ?`, id).Scan(
		&cur.LimitBytes, &cur.Mode, &cur.ResetDay, &cur.MonthlyAddBytes, &cur.CycleStart,
		&cur.UsedIn, &cur.UsedOut, &cur.OffsetBytes, &cur.LastRawIn, &cur.LastRawOut, &cur.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Node{}, ErrNotFound
	}
	if err != nil {
		return model.Node{}, err
	}

	now := time.Now()
	prevMode := NormalizeTrafficMode(cur.Mode)
	mode := NormalizeTrafficMode(in.Traffic.Mode)
	resetDay := NormalizeResetDay(in.Traffic.ResetDay)
	monthlyAdd := in.Traffic.MonthlyAddBytes
	if resetDay == 0 {
		monthlyAdd = 0
	}
	billing := normalizeBilling(in.Billing)

	cur.LimitBytes = in.Traffic.LimitBytes
	cur.Mode = mode
	cur.ResetDay = resetDay
	cur.MonthlyAddBytes = monthlyAdd
	if resetDay == 0 {
		if cur.CycleStart == 0 {
			cur.CycleStart = now.Unix()
		}
	} else {
		cycleStart, _ := CycleBounds(now, resetDay)
		if monthlyAdd > 0 {
			// Rollover monthly-add mode: preserve existing usage and anchor cycleStart to current cycle.
			cur.CycleStart = cycleStart.Unix()
		} else if cur.CycleStart == 0 || cur.CycleStart < cycleStart.Unix() {
			cur.CycleStart = cycleStart.Unix()
			cur.UsedIn = 0
			cur.UsedOut = 0
			cur.OffsetBytes = 0
		}
	}
	if prevMode != mode && in.CalibrateUsedBytes == nil {
		// Old calibration offset was computed relative to the previous billing mode;
		// drop it when switching modes unless an explicit new calibration target is provided.
		cur.OffsetBytes = 0
	}
	if in.ResetCycleUsage {
		if resetDay == 0 {
			cur.CycleStart = now.Unix()
		} else {
			cycleStart, _ := CycleBounds(now, resetDay)
			cur.CycleStart = cycleStart.Unix()
		}
		cur.UsedIn = 0
		cur.UsedOut = 0
		cur.OffsetBytes = 0
	}
	if in.CalibrateUsedBytes != nil {
		raw := int64(RawUsedForMode(mode, cur.UsedIn, cur.UsedOut))
		cur.OffsetBytes = int64(*in.CalibrateUsedBytes) - raw
	}

	hideInt := 0
	if in.HideForGuest {
		hideInt = 1
	}
	bwIn := max(0, in.BandwidthInMbps)
	bwOut := max(0, in.BandwidthOutMbps)
	autoRenewInt := 0
	if billing.AutoRenew {
		autoRenewInt = 1
	}

	res, err := tx.ExecContext(ctx, `
UPDATE nodes
SET name = ?, group_name = ?, region = ?, tags = ?, note = ?, hide_for_guest = ?, bandwidth_in_mbps = ?, bandwidth_out_mbps = ?, sort_order = ?, updated_at = ?,
	traffic_limit = ?, traffic_mode = ?, traffic_reset_day = ?, traffic_monthly_add = ?, traffic_cycle_start = ?,
	traffic_used_in = ?, traffic_used_out = ?, traffic_offset = ?, traffic_version = traffic_version + 1,
	billing_price = ?, billing_currency = ?, billing_cycle = ?, expires_at = ?, billing_auto_renew = ?
WHERE id = ?`,
		name, strings.TrimSpace(in.GroupName), strings.TrimSpace(in.Region), normalizeTags(in.Tags),
		strings.TrimSpace(in.Note), hideInt, bwIn, bwOut,
		in.SortOrder, now.Unix(),
		cur.LimitBytes, cur.Mode, cur.ResetDay, cur.MonthlyAddBytes, cur.CycleStart,
		cur.UsedIn, cur.UsedOut, cur.OffsetBytes,
		billing.Price, billing.Currency, billing.Cycle, billing.ExpiresAt, autoRenewInt, id,
	)
	if err != nil {
		return model.Node{}, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return model.Node{}, ErrNotFound
	}
	if gn := strings.TrimSpace(in.GroupName); gn != "" {
		_ = s.ensureNodeGroupExec(ctx, tx, gn, now.Unix())
	}
	if err := tx.Commit(); err != nil {
		return model.Node{}, err
	}
	return s.getNodeLocked(ctx, id, true)
}

func (s *Store) GetTrafficState(ctx context.Context, id string) (TrafficState, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.getTrafficStateLocked(ctx, id)
}

func (s *Store) getTrafficStateLocked(ctx context.Context, id string) (TrafficState, error) {
	var ts TrafficState
	err := s.db.QueryRowContext(ctx, `
SELECT traffic_limit, traffic_mode, traffic_reset_day, traffic_monthly_add, traffic_cycle_start,
	traffic_used_in, traffic_used_out, traffic_offset, last_raw_net_in, last_raw_net_out, traffic_version
FROM nodes WHERE id = ?`, id).Scan(
		&ts.LimitBytes, &ts.Mode, &ts.ResetDay, &ts.MonthlyAddBytes, &ts.CycleStart,
		&ts.UsedIn, &ts.UsedOut, &ts.OffsetBytes, &ts.LastRawIn, &ts.LastRawOut, &ts.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return TrafficState{}, ErrNotFound
	}
	return ts, err
}

func (s *Store) SaveTrafficState(ctx context.Context, id string, ts TrafficState) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `
UPDATE nodes
SET traffic_limit = ?, traffic_cycle_start = ?, traffic_used_in = ?, traffic_used_out = ?,
	traffic_offset = ?, last_raw_net_in = ?, last_raw_net_out = ?
WHERE id = ? AND traffic_version = ?`,
		ts.LimitBytes, ts.CycleStart, ts.UsedIn, ts.UsedOut, ts.OffsetBytes, ts.LastRawIn, ts.LastRawOut, id, ts.Version,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrStaleTrafficState
	}
	return nil
}

func (s *Store) RotateNodeToken(ctx context.Context, id string) (string, error) {
	token, err := randomHex(24)
	if err != nil {
		return "", err
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `UPDATE nodes SET token = ?, updated_at = ? WHERE id = ?`, token, time.Now().Unix(), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

func (s *Store) DeleteNode(ctx context.Context, id string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Clean up alerts and probe assignments explicitly in case an existing DB predates FK constraints.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM alerts WHERE node_id = ?`, id)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM probe_target_nodes WHERE node_id = ?`, id)
	return nil
}

func (s *Store) GetNode(ctx context.Context, id string, includeToken bool) (model.Node, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.getNodeLocked(ctx, id, includeToken)
}

func (s *Store) getNodeLocked(ctx context.Context, id string, includeToken bool) (model.Node, error) {
	var n model.Node
	var hostJSON string
	var lastSeen, createdAt, updatedAt int64
	var hideInt, autoRenewInt int
	var ts TrafficState
	err := s.db.QueryRowContext(ctx, `
SELECT id, name, group_name, region, tags, note, hide_for_guest, bandwidth_in_mbps, bandwidth_out_mbps, token, sort_order, host_info_json, last_seen_at, created_at, updated_at,
	traffic_limit, traffic_mode, traffic_reset_day, traffic_monthly_add, traffic_cycle_start,
	traffic_used_in, traffic_used_out, traffic_offset, last_raw_net_in, last_raw_net_out,
	billing_price, billing_currency, billing_cycle, expires_at, billing_auto_renew
FROM nodes WHERE id = ?`, id).Scan(
		&n.ID, &n.Name, &n.GroupName, &n.Region, &n.Tags, &n.Note, &hideInt, &n.BandwidthInMbps, &n.BandwidthOutMbps, &n.Token, &n.SortOrder,
		&hostJSON, &lastSeen, &createdAt, &updatedAt,
		&ts.LimitBytes, &ts.Mode, &ts.ResetDay, &ts.MonthlyAddBytes, &ts.CycleStart,
		&ts.UsedIn, &ts.UsedOut, &ts.OffsetBytes, &ts.LastRawIn, &ts.LastRawOut,
		&n.Billing.Price, &n.Billing.Currency, &n.Billing.Cycle, &n.Billing.ExpiresAt, &autoRenewInt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Node{}, ErrNotFound
	}
	if err != nil {
		return model.Node{}, err
	}
	n.HideForGuest = hideInt != 0
	n.Billing.AutoRenew = autoRenewInt != 0
	now := time.Now()
	if nextExp, changed := AdvanceBillingExpiry(n.Billing, now); changed {
		n.Billing.ExpiresAt = nextExp
	}
	if !includeToken {
		n.Token = ""
	}
	if hostJSON != "" {
		var hi model.HostInfo
		if err := json.Unmarshal([]byte(hostJSON), &hi); err == nil {
			n.HostInfo = &hi
		}
	}
	if lastSeen > 0 {
		t := time.Unix(lastSeen, 0).UTC()
		n.LastSeenAt = &t
	}
	n.Traffic = ts.ToStats(now)
	n.CreatedAt = time.Unix(createdAt, 0).UTC()
	n.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return n, nil
}

func (s *Store) ListNodes(ctx context.Context, includeToken bool) ([]model.Node, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, group_name, region, tags, note, hide_for_guest, bandwidth_in_mbps, bandwidth_out_mbps, token, sort_order, host_info_json, last_seen_at, created_at, updated_at,
	traffic_limit, traffic_mode, traffic_reset_day, traffic_monthly_add, traffic_cycle_start,
	traffic_used_in, traffic_used_out, traffic_offset, last_raw_net_in, last_raw_net_out,
	billing_price, billing_currency, billing_cycle, expires_at, billing_auto_renew
FROM nodes
ORDER BY sort_order ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now()
	var list []model.Node
	for rows.Next() {
		var n model.Node
		var hostJSON string
		var lastSeen, createdAt, updatedAt int64
		var hideInt, autoRenewInt int
		var ts TrafficState
		if err := rows.Scan(
			&n.ID, &n.Name, &n.GroupName, &n.Region, &n.Tags, &n.Note, &hideInt, &n.BandwidthInMbps, &n.BandwidthOutMbps, &n.Token, &n.SortOrder,
			&hostJSON, &lastSeen, &createdAt, &updatedAt,
			&ts.LimitBytes, &ts.Mode, &ts.ResetDay, &ts.MonthlyAddBytes, &ts.CycleStart,
			&ts.UsedIn, &ts.UsedOut, &ts.OffsetBytes, &ts.LastRawIn, &ts.LastRawOut,
			&n.Billing.Price, &n.Billing.Currency, &n.Billing.Cycle, &n.Billing.ExpiresAt, &autoRenewInt,
		); err != nil {
			return nil, err
		}
		n.HideForGuest = hideInt != 0
		n.Billing.AutoRenew = autoRenewInt != 0
		if nextExp, changed := AdvanceBillingExpiry(n.Billing, now); changed {
			n.Billing.ExpiresAt = nextExp
		}
		if !includeToken {
			n.Token = ""
		}
		if hostJSON != "" {
			var hi model.HostInfo
			if err := json.Unmarshal([]byte(hostJSON), &hi); err == nil {
				n.HostInfo = &hi
			}
		}
		if lastSeen > 0 {
			t := time.Unix(lastSeen, 0).UTC()
			n.LastSeenAt = &t
		}
		n.Traffic = ts.ToStats(now)
		n.CreatedAt = time.Unix(createdAt, 0).UTC()
		n.UpdatedAt = time.Unix(updatedAt, 0).UTC()
		list = append(list, n)
	}
	return list, rows.Err()
}

func (s *Store) VerifyAgent(ctx context.Context, id, token string) (bool, error) {
	if id == "" || token == "" {
		return false, nil
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var stored string
	err := s.db.QueryRowContext(ctx, `SELECT token FROM nodes WHERE id = ?`, id).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(token)) == 1, nil
}

func (s *Store) UpdateNodeHostInfo(ctx context.Context, id string, info model.HostInfo) error {
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err = s.db.ExecContext(ctx, `UPDATE nodes SET host_info_json = ?, last_seen_at = ?, updated_at = ? WHERE id = ?`, string(raw), now, now, id)
	return err
}

func (s *Store) TouchNodeLastSeen(ctx context.Context, id string, ts int64) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `UPDATE nodes SET last_seen_at = ? WHERE id = ?`, ts, id)
	return err
}

func (s *Store) InsertMetric(ctx context.Context, nodeID string, m model.MetricSnapshot) error {
	var detailJSON string
	if m.Detail != nil {
		if b, err := json.Marshal(m.Detail); err == nil {
			detailJSON = string(b)
		}
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	// Keep metrics rows compact: store fine-grained Detail once per node in nodes.latest_detail_json
	// instead of duplicating several KB into every 10-second historical row.
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO metrics (
	node_id, ts, cpu_percent, mem_used, mem_total, mem_percent,
	swap_used, swap_total, disk_used, disk_total, disk_percent,
	disk_read_speed, disk_write_speed, temperature,
	load1, load5, load15, net_in_speed, net_out_speed,
	net_in_total, net_out_total, uptime, process_count, tcp_conn_count, udp_conn_count, extra_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')`,
		nodeID, m.Timestamp, m.CPUPercent, m.MemUsed, m.MemTotal, m.MemPercent,
		m.SwapUsed, m.SwapTotal, m.DiskUsed, m.DiskTotal, m.DiskPercent,
		m.DiskReadSpeed, m.DiskWriteSpeed, m.Temperature,
		m.Load1, m.Load5, m.Load15, m.NetInSpeed, m.NetOutSpeed,
		m.NetInTotal, m.NetOutTotal, m.Uptime, m.ProcessCount, m.TCPConnCount, m.UDPConnCount,
	)
	if err != nil {
		return err
	}
	if detailJSON != "" {
		_, _ = s.db.ExecContext(ctx, `UPDATE nodes SET latest_detail_json = ? WHERE id = ?`, detailJSON, nodeID)
	}
	return nil
}

func (s *Store) LatestMetric(ctx context.Context, nodeID string) (*model.MetricSnapshot, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var m model.MetricSnapshot
	var extraJSON string
	err := s.db.QueryRowContext(ctx, `
SELECT ts, cpu_percent, mem_used, mem_total, mem_percent,
	swap_used, swap_total, disk_used, disk_total, disk_percent,
	disk_read_speed, disk_write_speed, temperature,
	load1, load5, load15, net_in_speed, net_out_speed,
	net_in_total, net_out_total, uptime, process_count, tcp_conn_count, udp_conn_count, extra_json
FROM metrics
WHERE node_id = ?
ORDER BY ts DESC
LIMIT 1`, nodeID).Scan(
		&m.Timestamp, &m.CPUPercent, &m.MemUsed, &m.MemTotal, &m.MemPercent,
		&m.SwapUsed, &m.SwapTotal, &m.DiskUsed, &m.DiskTotal, &m.DiskPercent,
		&m.DiskReadSpeed, &m.DiskWriteSpeed, &m.Temperature,
		&m.Load1, &m.Load5, &m.Load15, &m.NetInSpeed, &m.NetOutSpeed,
		&m.NetInTotal, &m.NetOutTotal, &m.Uptime, &m.ProcessCount, &m.TCPConnCount, &m.UDPConnCount,
		&extraJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var nodeDetailJSON string
	_ = s.db.QueryRowContext(ctx, `SELECT latest_detail_json FROM nodes WHERE id = ?`, nodeID).Scan(&nodeDetailJSON)
	if nodeDetailJSON != "" {
		extraJSON = nodeDetailJSON
	}
	if extraJSON != "" {
		var d model.MetricDetail
		if json.Unmarshal([]byte(extraJSON), &d) == nil {
			m.Detail = &d
		}
	}
	return &m, nil
}

// QueryMetrics returns historical metrics for a node since fromUnix, automatically
// downsampling into buckets of bucketSec seconds when bucketSec > 1.
func (s *Store) QueryMetrics(ctx context.Context, nodeID string, fromUnix int64, bucketSec int64) ([]model.MetricSnapshot, error) {
	return s.QueryMetricsBetween(ctx, nodeID, fromUnix, 0, bucketSec)
}

// QueryMetricsBetween is like QueryMetrics but also bounds results to ts <= toUnix
// (when toUnix > 0).
func (s *Store) QueryMetricsBetween(ctx context.Context, nodeID string, fromUnix, toUnix int64, bucketSec int64) ([]model.MetricSnapshot, error) {
	if toUnix <= 0 {
		toUnix = math.MaxInt64
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var rows *sql.Rows
	var err error

	if bucketSec <= 1 {
		rows, err = s.db.QueryContext(ctx, `
SELECT ts, cpu_percent, mem_used, mem_total, mem_percent,
	swap_used, swap_total, disk_used, disk_total, disk_percent,
	disk_read_speed, disk_write_speed, temperature,
	load1, load5, load15, net_in_speed, net_out_speed,
	net_in_total, net_out_total, uptime, process_count, tcp_conn_count, udp_conn_count
FROM metrics
WHERE node_id = ? AND ts >= ? AND ts <= ?
ORDER BY ts ASC`, nodeID, fromUnix, toUnix)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT
	(ts / ?) * ? AS bucket_ts,
	AVG(cpu_percent),
	CAST(AVG(mem_used) AS INTEGER),
	MAX(mem_total),
	AVG(mem_percent),
	CAST(AVG(swap_used) AS INTEGER),
	MAX(swap_total),
	CAST(AVG(disk_used) AS INTEGER),
	MAX(disk_total),
	AVG(disk_percent),
	CAST(AVG(disk_read_speed) AS INTEGER),
	CAST(AVG(disk_write_speed) AS INTEGER),
	AVG(temperature),
	AVG(load1),
	AVG(load5),
	AVG(load15),
	CAST(AVG(net_in_speed) AS INTEGER),
	CAST(AVG(net_out_speed) AS INTEGER),
	MAX(net_in_total),
	MAX(net_out_total),
	MAX(uptime),
	CAST(AVG(process_count) AS INTEGER),
	CAST(AVG(tcp_conn_count) AS INTEGER),
	CAST(AVG(udp_conn_count) AS INTEGER)
FROM metrics
WHERE node_id = ? AND ts >= ? AND ts <= ?
GROUP BY bucket_ts
ORDER BY bucket_ts ASC`, bucketSec, bucketSec, nodeID, fromUnix, toUnix)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]model.MetricSnapshot, 0, 128)
	for rows.Next() {
		var m model.MetricSnapshot
		if err := rows.Scan(
			&m.Timestamp, &m.CPUPercent, &m.MemUsed, &m.MemTotal, &m.MemPercent,
			&m.SwapUsed, &m.SwapTotal, &m.DiskUsed, &m.DiskTotal, &m.DiskPercent,
			&m.DiskReadSpeed, &m.DiskWriteSpeed, &m.Temperature,
			&m.Load1, &m.Load5, &m.Load15, &m.NetInSpeed, &m.NetOutSpeed,
			&m.NetInTotal, &m.NetOutTotal, &m.Uptime, &m.ProcessCount, &m.TCPConnCount, &m.UDPConnCount,
		); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (s *Store) PruneOldMetrics(ctx context.Context, cutoffUnix int64) (int64, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.pruneOldMetricsLocked(ctx, cutoffUnix)
}

func (s *Store) pruneOldMetricsLocked(ctx context.Context, cutoffUnix int64) (int64, error) {
	return s.deleteInBatches(ctx,
		`DELETE FROM metrics WHERE rowid IN (SELECT rowid FROM metrics WHERE ts < ? LIMIT ?)`, cutoffUnix)
}

// pruneBatchSize bounds how many rows one DELETE removes. The store runs on a
// single connection, so one huge DELETE would block every agent write and
// dashboard query (and balloon the WAL) until it finished.
const pruneBatchSize = 5000

// deleteInBatches repeatedly runs query (whose last placeholder is the LIMIT)
// until a batch removes fewer than pruneBatchSize rows, releasing the
// connection between batches so other work can interleave.
func (s *Store) deleteInBatches(ctx context.Context, query string, args ...any) (int64, error) {
	args = append(args, pruneBatchSize)
	var total int64
	for {
		res, err := s.db.ExecContext(ctx, query, args...)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < pruneBatchSize {
			return total, nil
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

package store

import (
	"context"
	"errors"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func normalizeProbeType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case model.ProbeTypeHTTP:
		return model.ProbeTypeHTTP
	case model.ProbeTypeICMP:
		return model.ProbeTypeICMP
	case model.ProbeTypeDNS:
		return model.ProbeTypeDNS
	case model.ProbeTypeTLS:
		return model.ProbeTypeTLS
	}
	return model.ProbeTypeTCP
}

var validHostOrIPPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

func validateProbeInput(name, ptype, target string) error {
	if name == "" || len([]rune(name)) > 80 {
		return errors.New("probe name must be 1 to 80 characters")
	}
	if target == "" || len(target) > 255 {
		return errors.New("probe target must be 1 to 255 characters")
	}
	if strings.ContainsAny(target, " \t\r\n") {
		return errors.New("probe target must not contain whitespace")
	}
	if ptype == model.ProbeTypeHTTP {
		raw := target
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return errors.New("HTTP probe target must be a valid http:// or https:// URL")
		}
		return nil
	}
	if ptype == model.ProbeTypeICMP {
		if strings.Contains(target, "://") || strings.HasPrefix(target, "-") || !validHostOrIPPattern.MatchString(target) {
			return errors.New("ICMP probe target must be a valid hostname or IP address")
		}
		return nil
	}
	if ptype == model.ProbeTypeDNS {
		if strings.Contains(target, "://") {
			return errors.New("DNS probe target must be a hostname (optionally host@dns-server)")
		}
		host := target
		if h, server, ok := strings.Cut(target, "@"); ok {
			host = h
			if strings.TrimSpace(server) == "" {
				return errors.New("DNS probe server after @ must not be empty")
			}
		}
		if strings.TrimSpace(host) == "" {
			return errors.New("DNS probe target host is required")
		}
		return nil
	}
	if ptype == model.ProbeTypeTLS {
		host := target
		if h, p, err := net.SplitHostPort(target); err == nil {
			host = h
			portNum, err := strconv.Atoi(p)
			if err != nil || portNum < 1 || portNum > 65535 {
				return errors.New("TLS probe port must be between 1 and 65535")
			}
		} else if strings.Contains(target, ":") && !strings.Contains(target, "]") && net.ParseIP(target) == nil {
			return errors.New("TLS probe target must be host:port or host")
		}
		if strings.TrimSpace(host) == "" {
			return errors.New("TLS probe target host is required")
		}
		return nil
	}
	if strings.Contains(target, ":") {
		h, p, err := net.SplitHostPort(target)
		if err != nil || strings.TrimSpace(h) == "" {
			return errors.New("TCP probe target must be host:port or host")
		}
		portNum, err := strconv.Atoi(p)
		if err != nil || portNum < 1 || portNum > 65535 {
			return errors.New("TCP probe port must be between 1 and 65535")
		}
	}
	return nil
}

func normalizeNodeIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Store) CreateProbeTarget(ctx context.Context, name, ptype, target string, intervalSec int, enabled bool, expectStatus int, keyword string) (model.ProbeTarget, error) {
	return s.CreateProbeTargetScoped(ctx, name, ptype, target, intervalSec, enabled, expectStatus, keyword, true, nil)
}

func (s *Store) CreateProbeTargetScoped(ctx context.Context, name, ptype, target string, intervalSec int, enabled bool, expectStatus int, keyword string, allNodes bool, nodeIDs []string) (model.ProbeTarget, error) {
	name = strings.TrimSpace(name)
	target = strings.TrimSpace(target)
	keyword = strings.TrimSpace(keyword)
	ptype = normalizeProbeType(ptype)
	if err := validateProbeInput(name, ptype, target); err != nil {
		return model.ProbeTarget{}, err
	}
	if len([]rune(keyword)) > 200 {
		return model.ProbeTarget{}, errors.New("probe keyword must be at most 200 characters")
	}
	if expectStatus != 0 && (expectStatus < 100 || expectStatus > 599) {
		return model.ProbeTarget{}, errors.New("expected HTTP status must be between 100 and 599")
	}
	if intervalSec < 10 {
		intervalSec = 60
	}
	if intervalSec > 3600 {
		intervalSec = 3600
	}
	id, err := randomHex(6)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	now := time.Now().UTC()
	en := 0
	if enabled {
		en = 1
	}
	allInt := 0
	if allNodes {
		allInt = 1
		nodeIDs = nil
	} else {
		nodeIDs = normalizeNodeIDs(nodeIDs)
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `
INSERT INTO probe_targets (id, name, type, target, interval_sec, enabled, all_nodes, expect_status, keyword, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, ptype, target, intervalSec, en, allInt, expectStatus, keyword, now.Unix(),
	)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	var assigned []string
	if !allNodes && len(nodeIDs) > 0 {
		for _, nid := range nodeIDs {
			res, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO probe_target_nodes (target_id, node_id)
SELECT ?, id FROM nodes WHERE id = ?`, id, nid)
			if err != nil {
				return model.ProbeTarget{}, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				assigned = append(assigned, nid)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return model.ProbeTarget{}, err
	}
	return model.ProbeTarget{
		ID:           id,
		Name:         name,
		Type:         ptype,
		Target:       target,
		IntervalSec:  intervalSec,
		Enabled:      enabled,
		AllNodes:     allNodes,
		NodeIDs:      assigned,
		ExpectStatus: expectStatus,
		Keyword:      keyword,
		CreatedAt:    now,
	}, nil
}

func (s *Store) UpdateProbeTarget(ctx context.Context, id, name, ptype, target string, intervalSec int, enabled bool, expectStatus int, keyword string) (model.ProbeTarget, error) {
	existing, err := s.GetProbeTarget(ctx, id)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	return s.UpdateProbeTargetScoped(ctx, id, name, ptype, target, intervalSec, enabled, expectStatus, keyword, existing.AllNodes, existing.NodeIDs)
}

func (s *Store) UpdateProbeTargetScoped(ctx context.Context, id, name, ptype, target string, intervalSec int, enabled bool, expectStatus int, keyword string, allNodes bool, nodeIDs []string) (model.ProbeTarget, error) {
	name = strings.TrimSpace(name)
	target = strings.TrimSpace(target)
	keyword = strings.TrimSpace(keyword)
	ptype = normalizeProbeType(ptype)
	if err := validateProbeInput(name, ptype, target); err != nil {
		return model.ProbeTarget{}, err
	}
	if len([]rune(keyword)) > 200 {
		return model.ProbeTarget{}, errors.New("probe keyword must be at most 200 characters")
	}
	if expectStatus != 0 && (expectStatus < 100 || expectStatus > 599) {
		return model.ProbeTarget{}, errors.New("expected HTTP status must be between 100 and 599")
	}
	if intervalSec < 10 {
		intervalSec = 60
	}
	if intervalSec > 3600 {
		intervalSec = 3600
	}
	en := 0
	if enabled {
		en = 1
	}
	allInt := 0
	if allNodes {
		allInt = 1
		nodeIDs = nil
	} else {
		nodeIDs = normalizeNodeIDs(nodeIDs)
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
UPDATE probe_targets SET name = ?, type = ?, target = ?, interval_sec = ?, enabled = ?, all_nodes = ?, expect_status = ?, keyword = ? WHERE id = ?`,
		name, ptype, target, intervalSec, en, allInt, expectStatus, keyword, id,
	)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ProbeTarget{}, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM probe_target_nodes WHERE target_id = ?`, id); err != nil {
		return model.ProbeTarget{}, err
	}
	if !allNodes && len(nodeIDs) > 0 {
		for _, nid := range nodeIDs {
			if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO probe_target_nodes (target_id, node_id)
SELECT ?, id FROM nodes WHERE id = ?`, id, nid); err != nil {
				return model.ProbeTarget{}, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return model.ProbeTarget{}, err
	}
	return s.getProbeTargetLocked(ctx, id)
}

// SetNodeProbes updates probe-to-node assignments so that nodeID runs exactly the specified probeIDs.
// If a currently global (all_nodes=1) probe is unchecked for nodeID, it transitions to scoped mode
// containing all other existing nodes so other nodes are unaffected.
func (s *Store) SetNodeProbes(ctx context.Context, nodeID string, probeIDs []string) error {
	selected := make(map[string]bool, len(probeIDs))
	for _, pid := range normalizeNodeIDs(probeIDs) {
		selected[pid] = true
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ?`, nodeID).Scan(&exists); err != nil {
		return ErrNotFound
	}

	type targetRow struct {
		id       string
		allNodes bool
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, all_nodes FROM probe_targets`)
	if err != nil {
		return err
	}
	var targets []targetRow
	for rows.Next() {
		var id string
		var allInt int
		if err := rows.Scan(&id, &allInt); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, targetRow{id: id, allNodes: allInt == 1})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, t := range targets {
		want := selected[t.id]
		if want {
			if t.allNodes {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO probe_target_nodes (target_id, node_id) VALUES (?, ?)`, t.id, nodeID); err != nil {
				return err
			}
		} else {
			if t.allNodes {
				if _, err := tx.ExecContext(ctx, `UPDATE probe_targets SET all_nodes = 0 WHERE id = ?`, t.id); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `DELETE FROM probe_target_nodes WHERE target_id = ?`, t.id); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO probe_target_nodes (target_id, node_id)
SELECT ?, id FROM nodes WHERE id != ?`, t.id, nodeID); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `DELETE FROM probe_target_nodes WHERE target_id = ? AND node_id = ?`, t.id, nodeID); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteProbeTarget(ctx context.Context, id string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM probe_targets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetProbeTarget(ctx context.Context, id string) (model.ProbeTarget, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.getProbeTargetLocked(ctx, id)
}

func (s *Store) getProbeTargetLocked(ctx context.Context, id string) (model.ProbeTarget, error) {
	var p model.ProbeTarget
	var en, allInt int
	var created int64
	err := s.db.QueryRowContext(ctx, `
SELECT id, name, type, target, interval_sec, enabled, all_nodes, expect_status, keyword, created_at
FROM probe_targets WHERE id = ?`, id).Scan(&p.ID, &p.Name, &p.Type, &p.Target, &p.IntervalSec, &en, &allInt, &p.ExpectStatus, &p.Keyword, &created)
	if err != nil {
		return model.ProbeTarget{}, ErrNotFound
	}
	p.Enabled = en == 1
	p.AllNodes = allInt == 1
	p.CreatedAt = time.Unix(created, 0).UTC()
	if !p.AllNodes {
		rows, err := s.db.QueryContext(ctx, `SELECT node_id FROM probe_target_nodes WHERE target_id = ? ORDER BY node_id ASC`, id)
		if err != nil {
			return model.ProbeTarget{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var nid string
			if err := rows.Scan(&nid); err != nil {
				return model.ProbeTarget{}, err
			}
			p.NodeIDs = append(p.NodeIDs, nid)
		}
		if err := rows.Err(); err != nil {
			return model.ProbeTarget{}, err
		}
	}
	return p, nil
}

func (s *Store) ListProbeTargets(ctx context.Context, onlyEnabled bool) ([]model.ProbeTarget, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.listProbeTargetsLocked(ctx, onlyEnabled)
}

func (s *Store) ListProbeTargetsForNode(ctx context.Context, nodeID string, onlyEnabled bool) ([]model.ProbeTarget, error) {
	all, err := s.ListProbeTargets(ctx, onlyEnabled)
	if err != nil {
		return nil, err
	}
	out := make([]model.ProbeTarget, 0, len(all))
	for _, p := range all {
		if p.AppliesToNode(nodeID) {
			p.NodeIDs = nil
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *Store) listProbeTargetsLocked(ctx context.Context, onlyEnabled bool) ([]model.ProbeTarget, error) {
	q := `SELECT id, name, type, target, interval_sec, enabled, all_nodes, expect_status, keyword, created_at FROM probe_targets`
	if onlyEnabled {
		q += ` WHERE enabled = 1`
	}
	q += ` ORDER BY created_at ASC`

	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.ProbeTarget, 0)
	byID := make(map[string]int)
	for rows.Next() {
		var p model.ProbeTarget
		var en, allInt int
		var created int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.Target, &p.IntervalSec, &en, &allInt, &p.ExpectStatus, &p.Keyword, &created); err != nil {
			return nil, err
		}
		p.Enabled = en == 1
		p.AllNodes = allInt == 1
		p.CreatedAt = time.Unix(created, 0).UTC()
		byID[p.ID] = len(list)
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}

	mrows, err := s.db.QueryContext(ctx, `SELECT target_id, node_id FROM probe_target_nodes ORDER BY target_id ASC, node_id ASC`)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var tid, nid string
		if err := mrows.Scan(&tid, &nid); err != nil {
			return nil, err
		}
		if idx, ok := byID[tid]; ok && !list[idx].AllNodes {
			list[idx].NodeIDs = append(list[idx].NodeIDs, nid)
		}
	}
	return list, mrows.Err()
}

func (s *Store) InsertProbeResults(ctx context.Context, nodeID string, results []model.ProbeResult) error {
	if len(results) == 0 {
		return nil
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT OR REPLACE INTO probe_results (node_id, target_id, ts, latency_ms, success, detail, extra)
VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range results {
		ok := 0
		if r.Success {
			ok = 1
		}
		if _, err := stmt.ExecContext(ctx, nodeID, r.TargetID, r.Timestamp, r.LatencyMs, ok, r.Detail, r.Extra); err != nil {
			// Skip only orphaned target_id / node_id FK errors if concurrently deleted.
			if isForeignKeyError(err) {
				continue
			}
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) QueryNodeProbes(ctx context.Context, nodeID string, fromUnix int64, bucketSec int64) ([]model.ProbeSeries, error) {
	return s.QueryNodeProbesRange(ctx, nodeID, fromUnix, 0, bucketSec)
}

// QueryNodeProbesRange bounds results to fromUnix <= ts <= toUnix (toUnix <= 0 means unbounded).
func (s *Store) QueryNodeProbesRange(ctx context.Context, nodeID string, fromUnix, toUnix int64, bucketSec int64) ([]model.ProbeSeries, error) {
	if toUnix <= 0 {
		toUnix = math.MaxInt64
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	targets, err := s.listProbeTargetsLocked(ctx, false)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return []model.ProbeSeries{}, nil
	}

	out := make([]model.ProbeSeries, 0, len(targets))
	for _, t := range targets {
		var rowsErr error
		pts := make([]model.ProbeResult, 0, 64)

		if bucketSec <= 1 {
			rows, err := s.db.QueryContext(ctx, `
SELECT ts, latency_ms, success, detail, extra
FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ? AND ts <= ?
ORDER BY ts ASC`, nodeID, t.ID, fromUnix, toUnix)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var r model.ProbeResult
				var ok int
				if err := rows.Scan(&r.Timestamp, &r.LatencyMs, &ok, &r.Detail, &r.Extra); err != nil {
					rows.Close()
					return nil, err
				}
				r.TargetID = t.ID
				r.Success = ok == 1
				pts = append(pts, r)
			}
			rowsErr = rows.Err()
			rows.Close()
		} else {
			rows, err := s.db.QueryContext(ctx, `
SELECT
	(ts / ?) * ? AS bucket_ts,
	COALESCE(AVG(CASE WHEN success = 1 THEN latency_ms END), -1),
	MAX(success),
	COALESCE(AVG(extra), 0)
FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ? AND ts <= ?
GROUP BY bucket_ts
ORDER BY bucket_ts ASC`, bucketSec, bucketSec, nodeID, t.ID, fromUnix, toUnix)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var r model.ProbeResult
				var ok int
				if err := rows.Scan(&r.Timestamp, &r.LatencyMs, &ok, &r.Extra); err != nil {
					rows.Close()
					return nil, err
				}
				r.TargetID = t.ID
				r.Success = ok == 1
				r.LatencyMs = math.Round(r.LatencyMs*100) / 100
				pts = append(pts, r)
			}
			rowsErr = rows.Err()
			rows.Close()
		}
		if rowsErr != nil {
			return nil, rowsErr
		}

		// Compute true average latency and loss percent over raw records in this window.
		var totalCnt, failCnt int
		var avgLat float64
		_ = s.db.QueryRowContext(ctx, `
SELECT
	COUNT(*),
	COALESCE(SUM(CASE WHEN success = 0 THEN 1 ELSE 0 END), 0),
	COALESCE(AVG(CASE WHEN success = 1 THEN latency_ms END), 0)
FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ? AND ts <= ?`, nodeID, t.ID, fromUnix, toUnix).Scan(&totalCnt, &failCnt, &avgLat)

		if (!t.Enabled || !t.AppliesToNode(nodeID)) && totalCnt == 0 {
			continue
		}

		var lossPct float64
		if totalCnt > 0 {
			lossPct = math.Round(float64(failCnt)/float64(totalCnt)*10000) / 100
		}
		var latestDetail string
		var latestExtra float64
		_ = s.db.QueryRowContext(ctx, `
SELECT detail, extra FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ? AND ts <= ?
ORDER BY ts DESC LIMIT 1`, nodeID, t.ID, fromUnix, toUnix).Scan(&latestDetail, &latestExtra)

		out = append(out, model.ProbeSeries{
			TargetID:     t.ID,
			TargetName:   t.Name,
			Type:         t.Type,
			Target:       t.Target,
			AvgLatency:   math.Round(avgLat*100) / 100,
			LossPercent:  lossPct,
			LatestDetail: latestDetail,
			LatestExtra:  latestExtra,
			Points:       pts,
		})
	}
	return out, nil
}

// ProbeStat summarizes raw probe results in a recent window for alert evaluation.
type ProbeStat struct {
	NodeID     string
	TargetID   string
	TargetName string
	Total      int
	Fail       int
}

func (s *Store) RecentProbeStats(ctx context.Context, sinceUnix int64) ([]ProbeStat, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT pr.node_id, pr.target_id, pt.name, COUNT(*), COALESCE(SUM(CASE WHEN pr.success = 0 THEN 1 ELSE 0 END), 0)
FROM probe_results pr
JOIN probe_targets pt ON pt.id = pr.target_id
WHERE pr.ts >= ? AND pt.enabled = 1
	AND (pt.all_nodes = 1 OR EXISTS (SELECT 1 FROM probe_target_nodes ptn WHERE ptn.target_id = pt.id AND ptn.node_id = pr.node_id))
GROUP BY pr.node_id, pr.target_id, pt.name`, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProbeStat
	for rows.Next() {
		var st ProbeStat
		if err := rows.Scan(&st.NodeID, &st.TargetID, &st.TargetName, &st.Total, &st.Fail); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// TLSProbeStatus holds the latest TLS probe reading for a node/target pair.
// When HasCert is true, DaysLeft reflects the inspected certificate expiry (may be <= 0 when expired).
type TLSProbeStatus struct {
	NodeID     string
	TargetID   string
	TargetName string
	Target     string
	DaysLeft   float64
	HasCert    bool
}

func (s *Store) RecentTLSProbeStatus(ctx context.Context, sinceUnix int64) ([]TLSProbeStatus, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT pr.node_id, pr.target_id, pt.name, pt.target, pr.extra, pr.success, pr.detail
FROM probe_results pr
JOIN probe_targets pt ON pt.id = pr.target_id
JOIN (
	SELECT node_id, target_id, MAX(ts) AS max_ts
	FROM probe_results
	WHERE ts >= ?
	GROUP BY node_id, target_id
) latest ON latest.node_id = pr.node_id AND latest.target_id = pr.target_id AND latest.max_ts = pr.ts
WHERE pt.enabled = 1 AND pt.type = 'tls'
	AND (pt.all_nodes = 1 OR EXISTS (SELECT 1 FROM probe_target_nodes ptn WHERE ptn.target_id = pt.id AND ptn.node_id = pr.node_id))
ORDER BY pr.target_id ASC, pr.node_id ASC`, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TLSProbeStatus
	for rows.Next() {
		var st TLSProbeStatus
		var success int
		var detail string
		if err := rows.Scan(&st.NodeID, &st.TargetID, &st.TargetName, &st.Target, &st.DaysLeft, &success, &detail); err != nil {
			return nil, err
		}
		st.HasCert = success == 1 || strings.TrimSpace(detail) != ""
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) PruneOldProbeResults(ctx context.Context, cutoffUnix int64) (int64, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.pruneOldProbeResultsLocked(ctx, cutoffUnix)
}

func (s *Store) pruneOldProbeResultsLocked(ctx context.Context, cutoffUnix int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM probe_results WHERE ts < ?`, cutoffUnix)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

package store

import (
	"context"
	"errors"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func normalizeProbeType(t string) string {
	if strings.EqualFold(strings.TrimSpace(t), model.ProbeTypeHTTP) {
		return model.ProbeTypeHTTP
	}
	return model.ProbeTypeTCP
}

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

func (s *Store) CreateProbeTarget(ctx context.Context, name, ptype, target string, intervalSec int, enabled bool) (model.ProbeTarget, error) {
	name = strings.TrimSpace(name)
	target = strings.TrimSpace(target)
	ptype = normalizeProbeType(ptype)
	if err := validateProbeInput(name, ptype, target); err != nil {
		return model.ProbeTarget{}, err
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
	ptype = normalizeProbeType(ptype)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO probe_targets (id, name, type, target, interval_sec, enabled, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, name, ptype, target, intervalSec, en, now.Unix(),
	)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	return model.ProbeTarget{
		ID:          id,
		Name:        name,
		Type:        ptype,
		Target:      target,
		IntervalSec: intervalSec,
		Enabled:     enabled,
		CreatedAt:   now,
	}, nil
}

func (s *Store) UpdateProbeTarget(ctx context.Context, id, name, ptype, target string, intervalSec int, enabled bool) (model.ProbeTarget, error) {
	name = strings.TrimSpace(name)
	target = strings.TrimSpace(target)
	ptype = normalizeProbeType(ptype)
	if err := validateProbeInput(name, ptype, target); err != nil {
		return model.ProbeTarget{}, err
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
	ptype = normalizeProbeType(ptype)
	res, err := s.db.ExecContext(ctx, `
UPDATE probe_targets SET name = ?, type = ?, target = ?, interval_sec = ?, enabled = ? WHERE id = ?`,
		name, ptype, target, intervalSec, en, id,
	)
	if err != nil {
		return model.ProbeTarget{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ProbeTarget{}, ErrNotFound
	}
	return s.GetProbeTarget(ctx, id)
}

func (s *Store) DeleteProbeTarget(ctx context.Context, id string) error {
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
	var p model.ProbeTarget
	var en int
	var created int64
	err := s.db.QueryRowContext(ctx, `
SELECT id, name, type, target, interval_sec, enabled, created_at
FROM probe_targets WHERE id = ?`, id).Scan(&p.ID, &p.Name, &p.Type, &p.Target, &p.IntervalSec, &en, &created)
	if err != nil {
		return model.ProbeTarget{}, ErrNotFound
	}
	p.Enabled = en == 1
	p.CreatedAt = time.Unix(created, 0).UTC()
	return p, nil
}

func (s *Store) ListProbeTargets(ctx context.Context, onlyEnabled bool) ([]model.ProbeTarget, error) {
	q := `SELECT id, name, type, target, interval_sec, enabled, created_at FROM probe_targets`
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
	for rows.Next() {
		var p model.ProbeTarget
		var en int
		var created int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.Target, &p.IntervalSec, &en, &created); err != nil {
			return nil, err
		}
		p.Enabled = en == 1
		p.CreatedAt = time.Unix(created, 0).UTC()
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s *Store) InsertProbeResults(ctx context.Context, nodeID string, results []model.ProbeResult) error {
	if len(results) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT OR REPLACE INTO probe_results (node_id, target_id, ts, latency_ms, success)
VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range results {
		ok := 0
		if r.Success {
			ok = 1
		}
		if _, err := stmt.ExecContext(ctx, nodeID, r.TargetID, r.Timestamp, r.LatencyMs, ok); err != nil {
			// Skip orphaned target_id if probe was just deleted.
			continue
		}
	}
	return tx.Commit()
}

func (s *Store) QueryNodeProbes(ctx context.Context, nodeID string, fromUnix int64, bucketSec int64) ([]model.ProbeSeries, error) {
	targets, err := s.ListProbeTargets(ctx, false)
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
SELECT ts, latency_ms, success
FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ?
ORDER BY ts ASC`, nodeID, t.ID, fromUnix)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var r model.ProbeResult
				var ok int
				if err := rows.Scan(&r.Timestamp, &r.LatencyMs, &ok); err != nil {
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
	MAX(success)
FROM probe_results
WHERE node_id = ? AND target_id = ? AND ts >= ?
GROUP BY bucket_ts
ORDER BY bucket_ts ASC`, bucketSec, bucketSec, nodeID, t.ID, fromUnix)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var r model.ProbeResult
				var ok int
				if err := rows.Scan(&r.Timestamp, &r.LatencyMs, &ok); err != nil {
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
WHERE node_id = ? AND target_id = ? AND ts >= ?`, nodeID, t.ID, fromUnix).Scan(&totalCnt, &failCnt, &avgLat)

		if !t.Enabled && totalCnt == 0 {
			continue
		}

		var lossPct float64
		if totalCnt > 0 {
			lossPct = math.Round(float64(failCnt)/float64(totalCnt)*10000) / 100
		}

		out = append(out, model.ProbeSeries{
			TargetID:    t.ID,
			TargetName:  t.Name,
			Type:        t.Type,
			Target:      t.Target,
			AvgLatency:  math.Round(avgLat*100) / 100,
			LossPercent: lossPct,
			Points:      pts,
		})
	}
	return out, nil
}

func (s *Store) PruneOldProbeResults(ctx context.Context, cutoffUnix int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM probe_results WHERE ts < ?`, cutoffUnix)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

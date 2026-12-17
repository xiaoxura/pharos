package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

const (
	AlertStatusFiring   = "firing"
	AlertStatusResolved = "resolved"

	IncidentKindMaintenance = "maintenance"
	IncidentKindIncident    = "incident"
	IncidentKindNotice      = "notice"
)

func scanAlert(scan func(dest ...any) error) (model.AlertEvent, error) {
	var a model.AlertEvent
	err := scan(&a.ID, &a.NodeID, &a.NodeName, &a.Kind, &a.Severity, &a.Status,
		&a.Title, &a.Message, &a.Value, &a.Threshold, &a.StartedAt, &a.ResolvedAt, &a.NotifiedAt)
	return a, err
}

func (s *Store) ListActiveAlerts(ctx context.Context) ([]model.AlertEvent, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, node_name, kind, severity, status, title, message, value, threshold, started_at, resolved_at, notified_at
FROM alerts WHERE status = 'firing' ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AlertEvent, 0)
	for rows.Next() {
		a, err := scanAlert(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListAlerts(ctx context.Context, limit int) ([]model.AlertEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, node_name, kind, severity, status, title, message, value, threshold, started_at, resolved_at, notified_at
FROM alerts ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AlertEvent, 0)
	for rows.Next() {
		a, err := scanAlert(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) FindActiveAlert(ctx context.Context, nodeID, kind string) (*model.AlertEvent, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT id, node_id, node_name, kind, severity, status, title, message, value, threshold, started_at, resolved_at, notified_at
FROM alerts WHERE node_id = ? AND kind = ? AND status = 'firing' LIMIT 1`, nodeID, kind)
	a, err := scanAlert(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) CreateAlert(ctx context.Context, a model.AlertEvent) (model.AlertEvent, error) {
	a.Status = AlertStatusFiring
	if a.StartedAt == 0 {
		a.StartedAt = time.Now().Unix()
	}
	if a.Severity == "" {
		a.Severity = "warning"
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO alerts (node_id, node_name, kind, severity, status, title, message, value, threshold, started_at, resolved_at, notified_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0)`,
		a.NodeID, a.NodeName, a.Kind, a.Severity, a.Status, a.Title, a.Message, a.Value, a.Threshold, a.StartedAt)
	if err != nil {
		return a, err
	}
	a.ID, _ = res.LastInsertId()
	return a, nil
}

func (s *Store) MarkAlertNotified(ctx context.Context, id, ts int64) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `UPDATE alerts SET notified_at = ? WHERE id = ?`, ts, id)
	return err
}

func (s *Store) UpdateAlertDetails(ctx context.Context, id int64, severity, title, message string, value, threshold float64) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `
UPDATE alerts SET severity = ?, title = ?, message = ?, value = ?, threshold = ?
WHERE id = ? AND status = 'firing'`, severity, title, message, value, threshold, id)
	return err
}

func (s *Store) ResolveAlert(ctx context.Context, id, ts int64) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err := s.db.ExecContext(ctx, `UPDATE alerts SET status = 'resolved', resolved_at = ? WHERE id = ? AND status = 'firing'`, ts, id)
	return err
}

func (s *Store) DeleteAlert(ctx context.Context, id int64) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM alerts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ClearResolvedAlerts(ctx context.Context) (int64, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM alerts WHERE status = 'resolved'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PruneResolvedAlerts deletes resolved alerts that were resolved before cutoffUnix,
// so alert history follows the same retention window as metrics instead of
// growing forever. Active (firing) alerts are never touched.
func (s *Store) PruneResolvedAlerts(ctx context.Context, cutoffUnix int64) (int64, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.deleteInBatches(ctx,
		`DELETE FROM alerts WHERE id IN (SELECT id FROM alerts WHERE status = 'resolved' AND resolved_at > 0 AND resolved_at < ? LIMIT ?)`, cutoffUnix)
}

func normalizeIncidentKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case IncidentKindMaintenance:
		return IncidentKindMaintenance
	case IncidentKindIncident:
		return IncidentKindIncident
	default:
		return IncidentKindNotice
	}
}

func normalizeIncidentLevel(l string) string {
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "warning":
		return "warning"
	case "critical":
		return "critical"
	default:
		return "info"
	}
}

func validateIncident(in *model.Incident) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Message = strings.TrimSpace(in.Message)
	if in.Title == "" || len([]rune(in.Title)) > 120 {
		return errors.New("事件标题需为 1 到 120 个字符")
	}
	if len([]rune(in.Message)) > 2000 {
		return errors.New("事件内容过长")
	}
	in.Kind = normalizeIncidentKind(in.Kind)
	in.Level = normalizeIncidentLevel(in.Level)
	if in.EndsAt > 0 && in.StartsAt > 0 && in.EndsAt < in.StartsAt {
		return errors.New("结束时间不能早于开始时间")
	}
	return nil
}

func scanIncident(scan func(dest ...any) error) (model.Incident, error) {
	var in model.Incident
	var active int
	err := scan(&in.ID, &in.Title, &in.Message, &in.Kind, &in.Level, &in.StartsAt, &in.EndsAt, &active, &in.CreatedAt)
	in.Active = active == 1
	return in, err
}

func (s *Store) ListIncidents(ctx context.Context, includeInactive bool, now int64) ([]model.Incident, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	q := `SELECT id, title, message, kind, level, starts_at, ends_at, active, created_at FROM incidents`
	if !includeInactive {
		q += ` WHERE active = 1 AND starts_at <= ? AND (ends_at = 0 OR ends_at >= ?)`
	}
	q += ` ORDER BY starts_at DESC, created_at DESC`
	var rows *sql.Rows
	var err error
	if includeInactive {
		rows, err = s.db.QueryContext(ctx, q)
	} else {
		rows, err = s.db.QueryContext(ctx, q, now, now)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Incident, 0)
	for rows.Next() {
		in, err := scanIncident(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

func (s *Store) GetIncident(ctx context.Context, id string) (model.Incident, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.getIncidentLocked(ctx, id)
}

func (s *Store) getIncidentLocked(ctx context.Context, id string) (model.Incident, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, title, message, kind, level, starts_at, ends_at, active, created_at FROM incidents WHERE id = ?`, id)
	in, err := scanIncident(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Incident{}, ErrNotFound
	}
	return in, err
}

func (s *Store) CreateIncident(ctx context.Context, in model.Incident) (model.Incident, error) {
	if err := validateIncident(&in); err != nil {
		return model.Incident{}, err
	}
	id, err := randomHex(6)
	if err != nil {
		return model.Incident{}, err
	}
	now := time.Now().Unix()
	if in.StartsAt <= 0 {
		in.StartsAt = now
	}
	in.ID = id
	in.CreatedAt = now
	active := 0
	if in.Active {
		active = 1
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO incidents (id, title, message, kind, level, starts_at, ends_at, active, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.Title, in.Message, in.Kind, in.Level, in.StartsAt, in.EndsAt, active, in.CreatedAt)
	if err != nil {
		return model.Incident{}, err
	}
	return in, nil
}

func (s *Store) UpdateIncident(ctx context.Context, in model.Incident) (model.Incident, error) {
	if err := validateIncident(&in); err != nil {
		return model.Incident{}, err
	}
	if in.StartsAt <= 0 {
		in.StartsAt = time.Now().Unix()
	}
	active := 0
	if in.Active {
		active = 1
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `
UPDATE incidents SET title = ?, message = ?, kind = ?, level = ?, starts_at = ?, ends_at = ?, active = ? WHERE id = ?`,
		in.Title, in.Message, in.Kind, in.Level, in.StartsAt, in.EndsAt, active, in.ID)
	if err != nil {
		return model.Incident{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.Incident{}, ErrNotFound
	}
	return s.getIncidentLocked(ctx, in.ID)
}

func (s *Store) DeleteIncident(ctx context.Context, id string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM incidents WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveMaintenanceAt reports whether any active maintenance window covers ts.
func (s *Store) ActiveMaintenanceAt(ctx context.Context, ts int64) (bool, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var cnt int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM incidents
WHERE active = 1 AND kind = 'maintenance' AND starts_at <= ? AND (ends_at = 0 OR ends_at >= ?)`, ts, ts).Scan(&cnt)
	return cnt > 0, err
}

// AddAvailability accumulates per-day online seconds for each node. tickSec is the
// sampling interval length being credited to each node.
func (s *Store) AddAvailability(ctx context.Context, ts int64, online map[string]bool, tickSec int) error {
	if tickSec <= 0 {
		return nil
	}
	day := ts / 86400
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO availability (node_id, day, online_sec, total_sec) VALUES (?, ?, ?, ?)
ON CONFLICT(node_id, day) DO UPDATE SET
	online_sec = online_sec + excluded.online_sec,
	total_sec = total_sec + excluded.total_sec`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for nodeID, up := range online {
		on := 0
		if up {
			on = tickSec
		}
		if _, err := stmt.ExecContext(ctx, nodeID, day, on, tickSec); err != nil {
			// Skip only if node was deleted concurrently (foreign key violation).
			if isForeignKeyError(err) {
				continue
			}
			return err
		}
	}
	return tx.Commit()
}

// GetUptime30d returns the online percentage over the past 30 days, or 0 when there is
// not enough recorded time yet.
func (s *Store) GetUptime30d(ctx context.Context, nodeID string) float64 {
	cutoffDay := (time.Now().Unix() - 30*86400) / 86400
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var online, total int64
	if err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(online_sec), 0), COALESCE(SUM(total_sec), 0)
FROM availability WHERE node_id = ? AND day >= ?`, nodeID, cutoffDay).Scan(&online, &total); err != nil {
		return 0
	}
	if total < 60 {
		return 0
	}
	pct := float64(online) / float64(total) * 100
	return float64(int(pct*100+0.5)) / 100
}

// GetUptime30dMap returns 30-day online percentages for all nodes in a single query.
func (s *Store) GetUptime30dMap(ctx context.Context) (map[string]float64, error) {
	cutoffDay := (time.Now().Unix() - 30*86400) / 86400
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT node_id, COALESCE(SUM(online_sec), 0), COALESCE(SUM(total_sec), 0)
FROM availability WHERE day >= ? GROUP BY node_id`, cutoffDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]float64)
	for rows.Next() {
		var id string
		var online, total int64
		if err := rows.Scan(&id, &online, &total); err != nil {
			return nil, err
		}
		if total >= 60 {
			pct := float64(online) / float64(total) * 100
			out[id] = float64(int(pct*100+0.5)) / 100
		}
	}
	return out, rows.Err()
}

func (s *Store) PruneOldAvailability(ctx context.Context, cutoffDay int64) (int64, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM availability WHERE day < ?`, cutoffDay)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

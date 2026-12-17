package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

// ErrConflict is returned when creating or renaming a resource collides with an existing unique name.
var ErrConflict = errors.New("already exists")

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Store) ensureNodeGroupExec(ctx context.Context, execer sqlExecer, name string, ts int64) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	id, err := randomHex(6)
	if err != nil {
		return err
	}
	_, err = execer.ExecContext(ctx, `
INSERT OR IGNORE INTO node_groups (id, name, sort_order, created_at)
VALUES (?, ?, 0, ?)`, id, name, ts)
	return err
}

// seedNodeGroups backfills node_groups from any distinct non-empty nodes.group_name values.
func (s *Store) seedNodeGroups() error {
	rows, err := s.db.Query(`SELECT DISTINCT TRIM(group_name) FROM nodes WHERE TRIM(group_name) != '' ORDER BY group_name ASC`)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if name != "" {
			names = append(names, name)
		}
	}
	rows.Close()

	now := time.Now().Unix()
	for i, name := range names {
		id, err := randomHex(6)
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(`
INSERT OR IGNORE INTO node_groups (id, name, sort_order, created_at)
VALUES (?, ?, ?, ?)`, id, name, i, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListNodeGroups(ctx context.Context) ([]model.NodeGroup, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `
SELECT g.id, g.name, g.sort_order, g.created_at, COUNT(n.id) AS node_count
FROM node_groups g
LEFT JOIN nodes n ON n.group_name = g.name
GROUP BY g.id, g.name, g.sort_order, g.created_at
ORDER BY g.sort_order ASC, g.name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.NodeGroup, 0)
	for rows.Next() {
		var g model.NodeGroup
		var createdUnix int64
		if err := rows.Scan(&g.ID, &g.Name, &g.SortOrder, &createdUnix, &g.NodeCount); err != nil {
			return nil, err
		}
		g.CreatedAt = time.Unix(createdUnix, 0).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) ListOrderedGroupNames(ctx context.Context) ([]string, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `
SELECT name FROM node_groups ORDER BY sort_order ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (s *Store) CreateNodeGroup(ctx context.Context, name string, sortOrder int, nodeIDs []string) (model.NodeGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.NodeGroup{}, errors.New("group name is required")
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.NodeGroup{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM node_groups WHERE name = ?`, name).Scan(&exists); err != nil {
		return model.NodeGroup{}, err
	}
	if exists > 0 {
		return model.NodeGroup{}, ErrConflict
	}

	id, err := randomHex(6)
	if err != nil {
		return model.NodeGroup{}, err
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO node_groups (id, name, sort_order, created_at)
VALUES (?, ?, ?, ?)`, id, name, sortOrder, now); err != nil {
		return model.NodeGroup{}, err
	}

	for _, nid := range nodeIDs {
		nid = strings.TrimSpace(nid)
		if nid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = ?, updated_at = ? WHERE id = ?`, name, now, nid); err != nil {
			return model.NodeGroup{}, err
		}
	}

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE group_name = ?`, name).Scan(&count); err != nil {
		return model.NodeGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.NodeGroup{}, err
	}
	return model.NodeGroup{
		ID:        id,
		Name:      name,
		SortOrder: sortOrder,
		NodeCount: count,
		CreatedAt: time.Unix(now, 0).UTC(),
	}, nil
}

func (s *Store) UpdateNodeGroup(ctx context.Context, id, name string, sortOrder int, nodeIDs *[]string) (model.NodeGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.NodeGroup{}, errors.New("group name is required")
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.NodeGroup{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var oldName string
	var createdUnix int64
	err = tx.QueryRowContext(ctx, `SELECT name, created_at FROM node_groups WHERE id = ?`, id).Scan(&oldName, &createdUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return model.NodeGroup{}, ErrNotFound
	}
	if err != nil {
		return model.NodeGroup{}, err
	}

	if oldName != name {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM node_groups WHERE name = ? AND id != ?`, name, id).Scan(&exists); err != nil {
			return model.NodeGroup{}, err
		}
		if exists > 0 {
			return model.NodeGroup{}, ErrConflict
		}
	}

	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE node_groups SET name = ?, sort_order = ? WHERE id = ?`, name, sortOrder, id); err != nil {
		return model.NodeGroup{}, err
	}

	if oldName != name {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = ?, updated_at = ? WHERE group_name = ?`, name, now, oldName); err != nil {
			return model.NodeGroup{}, err
		}
	}

	if nodeIDs != nil {
		// Clear nodes previously in this group that are no longer selected, then assign selected nodes.
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = '', updated_at = ? WHERE group_name = ?`, now, name); err != nil {
			return model.NodeGroup{}, err
		}
		for _, nid := range *nodeIDs {
			nid = strings.TrimSpace(nid)
			if nid == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = ?, updated_at = ? WHERE id = ?`, name, now, nid); err != nil {
				return model.NodeGroup{}, err
			}
		}
	}

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE group_name = ?`, name).Scan(&count); err != nil {
		return model.NodeGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.NodeGroup{}, err
	}
	return model.NodeGroup{
		ID:        id,
		Name:      name,
		SortOrder: sortOrder,
		NodeCount: count,
		CreatedAt: time.Unix(createdUnix, 0).UTC(),
	}, nil
}

func (s *Store) DeleteNodeGroup(ctx context.Context, id string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var name string
	err = tx.QueryRowContext(ctx, `SELECT name FROM node_groups WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = '', updated_at = ? WHERE group_name = ?`, now, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_groups WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) BatchAssignNodeGroup(ctx context.Context, nodeIDs []string, groupName string) (int64, error) {
	groupName = strings.TrimSpace(groupName)

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	if groupName != "" {
		if err := s.ensureNodeGroupExec(ctx, tx, groupName, now); err != nil {
			return 0, err
		}
	}

	var updated int64
	for _, nid := range nodeIDs {
		nid = strings.TrimSpace(nid)
		if nid == "" {
			continue
		}
		res, err := tx.ExecContext(ctx, `UPDATE nodes SET group_name = ?, updated_at = ? WHERE id = ?`, groupName, now, nid)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		updated += n
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

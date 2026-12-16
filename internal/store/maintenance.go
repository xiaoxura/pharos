package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type SystemStats struct {
	DBSizeBytes      int64 `json:"db_size_bytes"`
	NodeCount        int   `json:"node_count"`
	MetricCount      int64 `json:"metric_count"`
	ProbeTargetCount int   `json:"probe_target_count"`
	ProbeResultCount int64 `json:"probe_result_count"`
	MCPTokenCount    int   `json:"mcp_token_count"`
	ActiveSessions   int   `json:"active_sessions"`
}

type PruneReport struct {
	MetricsDeleted  int64 `json:"metrics_deleted"`
	ProbesDeleted   int64 `json:"probes_deleted"`
	SessionsDeleted int64 `json:"sessions_deleted"`
}

// UpdateAdminAccount verifies currentPassword and updates username and/or password.
// When the password is changed, all sessions other than keepSessionToken are invalidated.
func (s *Store) UpdateAdminAccount(ctx context.Context, userID int64, currentPassword, newUsername, newPassword, keepSessionToken string) (string, int64, error) {
	if currentPassword == "" {
		return "", 0, errors.New("请输入当前密码")
	}
	newUsername = strings.TrimSpace(newUsername)
	if newUsername == "" && newPassword == "" {
		return "", 0, errors.New("请填写新的用户名或新密码")
	}
	if newUsername != "" && (len(newUsername) < 2 || len(newUsername) > 64) {
		return "", 0, errors.New("用户名长度需在 2 到 64 个字符之间")
	}
	if newPassword != "" && len(newPassword) < 6 {
		return "", 0, errors.New("新密码至少需要 6 位")
	}

	s.dbMu.RLock()
	var curUsername, curHash string
	err := s.db.QueryRowContext(ctx, `SELECT username, password_hash FROM users WHERE id = ?`, userID).Scan(&curUsername, &curHash)
	s.dbMu.RUnlock()
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	if err != nil {
		return "", 0, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(curHash), []byte(currentPassword)); err != nil {
		return "", 0, ErrInvalidCredentials
	}

	finalUsername := curUsername
	if newUsername != "" {
		finalUsername = newUsername
	}
	finalHash := curHash
	if newPassword != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			return "", 0, fmt.Errorf("hash password: %w", err)
		}
		finalHash = string(h)
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `UPDATE users SET username = ?, password_hash = ? WHERE id = ? AND password_hash = ?`, finalUsername, finalHash, userID, curHash)
	if err != nil {
		return "", 0, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return "", 0, ErrInvalidCredentials
	}

	var revoked int64
	if newPassword != "" {
		keepHash := ""
		if keepSessionToken != "" {
			keepHash = hashSessionToken(keepSessionToken)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token != ?`, userID, keepHash)
		if err != nil {
			return "", 0, err
		}
		revoked, _ = res.RowsAffected()
	}

	if err := tx.Commit(); err != nil {
		return "", 0, err
	}
	return finalUsername, revoked, nil
}

// RevokeOtherSessions deletes every login session for userID except keepSessionToken.
func (s *Store) RevokeOtherSessions(ctx context.Context, userID int64, keepSessionToken string) (int64, error) {
	keepHash := ""
	if keepSessionToken != "" {
		keepHash = hashSessionToken(keepSessionToken)
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token != ?`, userID, keepHash)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) GetSystemStats(ctx context.Context, userID int64) (SystemStats, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var st SystemStats
	var pageCount, pageSize int64
	_ = s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pageCount)
	_ = s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize)
	st.DBSizeBytes = pageCount * pageSize

	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes`).Scan(&st.NodeCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM metrics`).Scan(&st.MetricCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM probe_targets`).Scan(&st.ProbeTargetCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM probe_results`).Scan(&st.ProbeResultCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mcp_tokens`).Scan(&st.MCPTokenCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = ? AND expires_at >= ?`, userID, time.Now().Unix()).Scan(&st.ActiveSessions)
	return st, nil
}

func (s *Store) PruneExpiredData(ctx context.Context, retentionDays int) (PruneReport, error) {
	if retentionDays < 1 {
		retentionDays = 1
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays).Unix()
	var rep PruneReport

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	mDel, err := s.pruneOldMetricsLocked(ctx, cutoff)
	if err != nil {
		return rep, err
	}
	rep.MetricsDeleted = mDel

	pDel, err := s.pruneOldProbeResultsLocked(ctx, cutoff)
	if err != nil {
		return rep, err
	}
	rep.ProbesDeleted = pDel

	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().Unix())
	if err != nil {
		return rep, err
	}
	rep.SessionsDeleted, _ = res.RowsAffected()

	_, _ = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return rep, nil
}

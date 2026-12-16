package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func hashMCPToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func normalizeMCPScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case model.MCPScopeAdmin, "write", "readwrite", "full":
		return model.MCPScopeAdmin
	default:
		return model.MCPScopeRead
	}
}

func (s *Store) CreateMCPToken(ctx context.Context, name, scope string) (model.MCPTokenCreated, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return model.MCPTokenCreated{}, errors.New("token name must be 1 to 80 characters")
	}
	scope = normalizeMCPScope(scope)

	id, err := randomHex(6)
	if err != nil {
		return model.MCPTokenCreated{}, err
	}
	secret, err := randomHex(24)
	if err != nil {
		return model.MCPTokenCreated{}, err
	}
	rawToken := "phm_" + secret
	prefix := rawToken[:12] + "..."
	hash := hashMCPToken(rawToken)
	now := time.Now().Unix()

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO mcp_tokens (id, name, token_hash, prefix, scope, last_used_at, created_at)
VALUES (?, ?, ?, ?, ?, 0, ?)`,
		id, name, hash, prefix, scope, now,
	)
	if err != nil {
		return model.MCPTokenCreated{}, err
	}

	return model.MCPTokenCreated{
		MCPToken: model.MCPToken{
			ID:        id,
			Name:      name,
			Prefix:    prefix,
			Scope:     scope,
			CreatedAt: time.Unix(now, 0),
		},
		Token: rawToken,
	}, nil
}

func (s *Store) ListMCPTokens(ctx context.Context) ([]model.MCPToken, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, prefix, scope, last_used_at, created_at
FROM mcp_tokens
ORDER BY created_at DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.MCPToken, 0)
	for rows.Next() {
		var t model.MCPToken
		var lastUsed, created int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &lastUsed, &created); err != nil {
			return nil, err
		}
		if lastUsed > 0 {
			ts := time.Unix(lastUsed, 0)
			t.LastUsedAt = &ts
		}
		t.CreatedAt = time.Unix(created, 0)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMCPToken(ctx context.Context, id string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM mcp_tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) VerifyMCPToken(ctx context.Context, rawToken string) (model.MCPToken, bool, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return model.MCPToken{}, false, nil
	}
	hash := hashMCPToken(rawToken)

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	var t model.MCPToken
	var lastUsed, created int64
	err := s.db.QueryRowContext(ctx, `
SELECT id, name, prefix, scope, last_used_at, created_at
FROM mcp_tokens
WHERE token_hash = ?`, hash).Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &lastUsed, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return model.MCPToken{}, false, nil
	}
	if err != nil {
		return model.MCPToken{}, false, err
	}

	now := time.Now().Unix()
	_, _ = s.db.ExecContext(ctx, `UPDATE mcp_tokens SET last_used_at = ? WHERE id = ?`, now, t.ID)
	nowT := time.Unix(now, 0)
	t.LastUsedAt = &nowT
	t.CreatedAt = time.Unix(created, 0)
	return t, true, nil
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const sqliteMagic = "SQLite format 3\x00"

// BackupTo writes a consistent SQLite snapshot to destPath using VACUUM INTO.
func (s *Store) BackupTo(ctx context.Context, destPath string) error {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.backupToLocked(ctx, destPath)
}

func (s *Store) backupToLocked(ctx context.Context, destPath string) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	suffix, err := randomHex(6)
	if err != nil {
		return fmt.Errorf("generate temp backup name: %w", err)
	}
	tmpPath := destPath + ".tmp-" + suffix
	defer func() {
		_ = os.Remove(tmpPath)
		_ = os.Remove(tmpPath + "-wal")
		_ = os.Remove(tmpPath + "-shm")
	}()

	escaped := strings.ReplaceAll(tmpPath, "'", "''")
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return fmt.Errorf("vacuum into %s: %w", destPath, err)
	}
	if err := syncFile(tmpPath); err != nil {
		return fmt.Errorf("fsync backup %s: %w", destPath, err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return fmt.Errorf("chmod backup %s: %w", destPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("replace backup %s: %w", destPath, err)
	}
	_ = os.Remove(destPath + "-wal")
	_ = os.Remove(destPath + "-shm")
	return nil
}

func syncFile(p string) error {
	f, err := os.OpenFile(p, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func checkRequiredColumns(ctx context.Context, db *sql.DB, table string, required []string) error {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, req := range required {
		if !cols[req] {
			return fmt.Errorf("table %s missing required column %s", table, req)
		}
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".restoring"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// RestoreFromFile validates a SQLite database file and atomically replaces the live
// database, reopening the store in place. Existing data is kept as <db>.pre-restore.
func (s *Store) RestoreFromFile(ctx context.Context, srcPath string) error {
	if s.dbPath == "" {
		return errors.New("store has no database path")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	header := make([]byte, 16)
	_, err = io.ReadFull(f, header)
	_ = f.Close()
	if err != nil || string(header) != sqliteMagic {
		return errors.New("上传的文件不是有效的 SQLite 数据库")
	}

	// Open read-only + immutable so validation cannot mutate srcPath or leave -wal/-shm sidecars.
	roURI := "file:" + filepath.ToSlash(srcPath) + "?mode=ro&immutable=1"
	checkDB, err := sql.Open("sqlite", roURI)
	if err != nil {
		return errors.New("无法打开上传的数据库")
	}
	var check string
	if err := checkDB.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&check); err != nil || strings.ToLower(check) != "ok" {
		_ = checkDB.Close()
		return errors.New("数据库完整性校验失败")
	}
	for table, cols := range map[string][]string{
		"users":    {"id", "username", "password_hash"},
		"settings": {"key", "value"},
		"nodes":    {"id", "name", "token"},
	} {
		var exists int
		_ = checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&exists)
		if exists == 0 {
			_ = checkDB.Close()
			return errors.New("上传的数据库缺少 Pharos 必需的数据表")
		}
		if err := checkRequiredColumns(ctx, checkDB, table, cols); err != nil {
			_ = checkDB.Close()
			return fmt.Errorf("上传的数据库表结构不兼容: %w", err)
		}
	}
	var adminCount int
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&adminCount); err != nil || adminCount == 0 {
		_ = checkDB.Close()
		return errors.New("上传的数据库缺少管理员账号，拒绝恢复")
	}
	_ = checkDB.Close()

	// Stage and run migrations on a temporary copy BEFORE touching the live database.
	stageSuffix, err := randomHex(6)
	if err != nil {
		return fmt.Errorf("generate staging name: %w", err)
	}
	stagingPath := s.dbPath + ".staging-" + stageSuffix
	defer func() {
		_ = os.Remove(stagingPath)
		_ = os.Remove(stagingPath + "-wal")
		_ = os.Remove(stagingPath + "-shm")
	}()
	if err := copyFileAtomic(srcPath, stagingPath); err != nil {
		return fmt.Errorf("prepare staging database: %w", err)
	}
	stageDB, err := openSQLite(stagingPath)
	if err != nil {
		return fmt.Errorf("open staging database: %w", err)
	}
	stageStore := &Store{db: stageDB, dbPath: stagingPath}
	if err := stageStore.migrate(); err != nil {
		_ = stageDB.Close()
		return fmt.Errorf("上传的数据库迁移失败: %w", err)
	}
	// Checkpoint staging WAL into the single file before swapping it in.
	_, _ = stageDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if err := stageDB.Close(); err != nil {
		return fmt.Errorf("close staging database: %w", err)
	}
	_ = os.Remove(stagingPath + "-wal")
	_ = os.Remove(stagingPath + "-shm")
	if err := syncFile(stagingPath); err != nil {
		return fmt.Errorf("fsync staging database: %w", err)
	}

	s.dbMu.Lock()
	defer s.dbMu.Unlock()

	preRestore := s.dbPath + ".pre-restore"
	if err := s.backupToLocked(ctx, preRestore); err != nil {
		return fmt.Errorf("恢复前创建安全备份失败: %w", err)
	}

	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close live database: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(s.dbPath + suffix)
	}

	restoreErr := os.Rename(stagingPath, s.dbPath)
	if restoreErr == nil {
		db, err := openSQLite(s.dbPath)
		if err != nil {
			restoreErr = err
		} else {
			s.db = db
		}
	}
	if restoreErr != nil {
		// Roll back to the pre-restore snapshot.
		_ = copyFileAtomic(preRestore, s.dbPath)
		db, err := openSQLite(s.dbPath)
		if err == nil {
			s.db = db
			_ = s.migrate()
		}
		return fmt.Errorf("restore failed, rolled back: %w", restoreErr)
	}

	// Keep a timestamped copy of the restored upload for auditing.
	_ = os.Chtimes(s.dbPath, time.Now(), time.Now())
	return nil
}

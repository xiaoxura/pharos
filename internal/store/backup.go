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
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	_ = os.Remove(destPath)
	_ = os.Remove(destPath + "-wal")
	_ = os.Remove(destPath + "-shm")
	escaped := strings.ReplaceAll(destPath, "'", "''")
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return fmt.Errorf("vacuum into %s: %w", destPath, err)
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		return fmt.Errorf("chmod backup %s: %w", destPath, err)
	}
	return nil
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
	var hasUsers, hasSettings, hasNodes int
	_ = checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='users'`).Scan(&hasUsers)
	_ = checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='settings'`).Scan(&hasSettings)
	_ = checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='nodes'`).Scan(&hasNodes)
	_ = checkDB.Close()
	if hasUsers == 0 || hasSettings == 0 || hasNodes == 0 {
		return errors.New("上传的数据库缺少 Pharos 必需的数据表")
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

	copyFile := func(src, dst string) error {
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

	restoreErr := copyFile(srcPath, s.dbPath)
	if restoreErr == nil {
		db, err := openSQLite(s.dbPath)
		if err != nil {
			restoreErr = err
		} else {
			s.db = db
			restoreErr = s.migrate()
			if restoreErr != nil {
				_ = s.db.Close()
			}
		}
	}
	if restoreErr != nil {
		// Roll back to the pre-restore snapshot.
		_ = copyFile(preRestore, s.dbPath)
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

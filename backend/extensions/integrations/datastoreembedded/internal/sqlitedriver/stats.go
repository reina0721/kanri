package sqlitedriver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var (
	_ datastore.EngineStatser  = (*Store)(nil)
	_ datastore.SnapshotCopier = (*Store)(nil)
)

// EngineStats reports SQLite database + WAL file sizes, page footprint, and pool stats.
func (s *Store) EngineStats(ctx context.Context) (datastore.EngineStats, error) {
	s.mu.RLock()
	closed := s.closed
	db := s.db
	readDB := s.readDB
	dbPath := s.path
	s.mu.RUnlock()
	if closed || db == nil {
		return datastore.EngineStats{}, datastore.ErrUnavailable
	}
	poolStats := db.Stats()
	activeConns := poolStats.InUse
	idleConns := poolStats.Idle
	maxConns := poolStats.MaxOpenConnections
	if readDB != nil && readDB != db {
		rs := readDB.Stats()
		activeConns += rs.InUse
		idleConns += rs.Idle
		maxConns += rs.MaxOpenConnections
	}
	out := datastore.EngineStats{
		Driver:      DriverName,
		ActiveConns: activeConns,
		IdleConns:   idleConns,
		MaxConns:    maxConns,
		Supported:   true,
	}
	var pageCount, pageSize int64
	if err := db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pageCount); err == nil {
		if err2 := db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err2 == nil {
			out.DataBytes = pageCount * pageSize
		}
	}
	if dbPath != "" && dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if fi, err := os.Stat(dbPath); err == nil {
			out.DataBytes = fi.Size()
		}
		if fi, err := os.Stat(dbPath + "-wal"); err == nil {
			out.WALBytes += fi.Size()
		}
		if fi, err := os.Stat(dbPath + "-shm"); err == nil {
			out.WALBytes += fi.Size()
		}
	}
	out.TotalBytes = out.DataBytes + out.WALBytes
	return out, nil
}

// CopySnapshotTo writes an atomic point-in-time consistent SQLite snapshot using VACUUM INTO.
func (s *Store) CopySnapshotTo(ctx context.Context, destPath string) error {
	destPath = strings.TrimSpace(destPath)
	if destPath == "" {
		return errors.New("sqlite snapshot destination path required")
	}
	s.mu.RLock()
	closed := s.closed
	db := s.db
	s.mu.RUnlock()
	if closed || db == nil {
		return datastore.ErrUnavailable
	}
	if dir := filepath.Dir(destPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	// VACUUM INTO fails if target file already exists; remove stale file first.
	if err := os.Remove(destPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err := db.ExecContext(ctx, `VACUUM INTO ?`, filepath.Clean(destPath))
	return err
}

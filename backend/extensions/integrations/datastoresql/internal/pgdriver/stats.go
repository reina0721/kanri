package pgdriver

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var _ datastore.EngineStatser = (*Store)(nil)

// EngineStats queries PostgreSQL database size, per-collection table sizes, and pool metrics.
func (s *Store) EngineStats(ctx context.Context) (datastore.EngineStats, error) {
	s.mu.RLock()
	closed := s.closed
	pool := s.pool
	schema := s.schema
	s.mu.RUnlock()
	if closed || pool == nil {
		return datastore.EngineStats{}, datastore.ErrUnavailable
	}
	stat := pool.Stat()
	out := datastore.EngineStats{
		Driver:          DriverName,
		ActiveConns:     int(stat.AcquiredConns()),
		IdleConns:       int(stat.IdleConns()),
		MaxConns:        int(stat.MaxConns()),
		CollectionBytes: make(map[string]int64),
		Supported:       true,
	}
	var dbSize int64
	if err := pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&dbSize); err == nil {
		out.TotalBytes = dbSize
	}
	rows, err := pool.Query(ctx, `
		SELECT tablename,
		       pg_relation_size(quote_ident(schemaname) || '.' || quote_ident(tablename)) AS data_bytes,
		       pg_indexes_size(quote_ident(schemaname) || '.' || quote_ident(tablename)) AS idx_bytes,
		       pg_total_relation_size(quote_ident(schemaname) || '.' || quote_ident(tablename)) AS total_bytes
		FROM pg_tables
		WHERE schemaname = $1
	`, schema)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var sumData, sumIdx int64
	for rows.Next() {
		var tbl string
		var dBytes, iBytes, tBytes int64
		if scanErr := rows.Scan(&tbl, &dBytes, &iBytes, &tBytes); scanErr != nil {
			return out, scanErr
		}
		out.CollectionBytes[tbl] = tBytes
		sumData += dBytes
		sumIdx += iBytes
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.DataBytes = sumData
	out.IndexBytes = sumIdx
	if out.TotalBytes == 0 {
		out.TotalBytes = sumData + sumIdx
	}
	return out, nil
}

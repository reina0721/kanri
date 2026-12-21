package sqlitedriver

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const DriverName = "sqlite"

type Factory struct{}

func NewFactory() *Factory { return &Factory{} }

func (f *Factory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:      DriverName,
		SlotID:      "datastore:embedded",
		Kind:        storage.KindDatastore,
		DisplayName: "SQLite (Embedded)",
		Description: "Pure-Go embedded SQLite database with WAL mode, JSON expression indexes, partial unique indexes, and native ACID transactions.",
		Fields: []storage.DriverFieldSpec{
			{Key: "path", Type: "string", Required: true, Placeholder: ".data/data.db"},
			{Key: "busyTimeoutMs", Type: "int", Default: 5000, Placeholder: "5000"},
			{Key: "readPoolSize", Type: "int", Default: 0, Placeholder: "0 (auto: max(4, 2*CPU))"},
		},
	}
}

func (f *Factory) Probe(ctx context.Context, spec storage.StoreSpec, opts storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	dbPath, err := resolvePath(spec, opts.DataDir)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "sqlite.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return storage.ProbeResult{OK: false, Code: "sqlite.open_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
			}
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "sqlite.open_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	defer func() {
		// Ephemeral probe connection cleanup after probe outcome is captured.
		_ = db.Close()
	}()
	db.SetMaxOpenConns(1)
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var ver string
	if err := db.QueryRowContext(probeCtx, `SELECT sqlite_version()`).Scan(&ver); err != nil {
		return storage.ProbeResult{OK: false, Code: "sqlite.ping_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	return storage.ProbeResult{
		OK:            true,
		Code:          "sqlite.ok",
		Message:       "SQLite store reachable",
		LatencyMs:     time.Since(start).Milliseconds(),
		EngineVersion: "sqlite-" + ver,
		Details: map[string]any{
			"path":               dbPath,
			"nativeTransactions": true,
			"partialUnique":      true,
		},
	}
}

func (f *Factory) Open(ctx context.Context, id string, spec storage.StoreSpec, opts storage.OpenOptions) (storage.OpenedStore, error) {
	dbPath, err := resolvePath(spec, opts.DataDir)
	if err != nil {
		return storage.OpenedStore{}, err
	}
	st, err := openWithOptions(ctx, id, dbPath, resolveBusyTimeout(spec), resolveReadPoolSize(spec))
	if err != nil {
		return storage.OpenedStore{}, err
	}
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindDatastore,
		Driver:        DriverName,
		EngineVersion: st.Capabilities().EngineVersion,
		Datastore:     st,
		Ping:          st.Ping,
		Close:         st.Close,
	}, nil
}

func resolvePath(spec storage.StoreSpec, dataDir string) (string, error) {
	raw, _ := spec.Config["path"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("sqlite store requires non-empty 'path'")
	}
	if raw == ":memory:" || strings.HasPrefix(raw, "file:") {
		return raw, nil
	}
	if !filepath.IsAbs(raw) && dataDir != "" {
		cleanDataDir := filepath.Clean(dataDir)
		cleanRaw := filepath.Clean(raw)
		if !strings.HasPrefix(cleanRaw, cleanDataDir) {
			return filepath.Join(cleanDataDir, cleanRaw), nil
		}
		return cleanRaw, nil
	}
	return filepath.Clean(raw), nil
}

func resolveReadPoolSize(spec storage.StoreSpec) int {
	switch v := spec.Config["readPoolSize"].(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if v > 0 {
			return int(v)
		}
	}
	return 0
}

func resolveBusyTimeout(spec storage.StoreSpec) int {
	switch v := spec.Config["busyTimeoutMs"].(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if v > 0 {
			return int(v)
		}
	}
	return 5000
}

type txContextKey struct{ store *Store }

type ttlRule struct {
	collection  string
	indexName   string
	field       string
	expireAfter time.Duration
}

// Store implements datastore.Store backed by modernc.org/sqlite.
// For file-backed WAL databases, writes are serialized on db (MaxOpenConns=1, BEGIN IMMEDIATE)
// while non-transactional reads execute concurrently on readDB (query_only=ON).
type Store struct {
	id            string
	path          string
	db            *sql.DB
	readDB        *sql.DB
	engineVersion string

	mu       sync.RWMutex
	ensured  map[string]bool
	ttlRules map[string]ttlRule
	closed   bool

	sweepCancel context.CancelFunc
	sweepDone   chan struct{}
}

// Open initializes a SQLite-backed datastore.Store.
func Open(ctx context.Context, id, dbPath string, busyTimeoutMs int) (*Store, error) {
	return openWithOptions(ctx, id, dbPath, busyTimeoutMs, 0)
}

func openWithOptions(ctx context.Context, id, dbPath string, busyTimeoutMs, readPoolSize int) (*Store, error) {
	if busyTimeoutMs <= 0 {
		busyTimeoutMs = 5000
	}
	isFile := dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:")
	if isFile {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("create sqlite parent dir: %w", err)
			}
		}
	}
	dsn := dbPath
	if isFile {
		dsn = fmt.Sprintf(
			"file:%s?_txlock=immediate&_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-32000)",
			filepath.ToSlash(dbPath), busyTimeoutMs,
		)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	// Single-connection writer pool eliminates in-process SQLITE_BUSY and guarantees
	// :memory: databases remain shared across all operations.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		// Best-effort close on open failure; primary ping error is returned.
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", dbPath, err)
	}
	var ver string
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&ver); err != nil {
		// Best-effort close on open failure; primary query error is returned.
		_ = db.Close()
		return nil, fmt.Errorf("query sqlite_version: %w", err)
	}
	if dbPath == ":memory:" {
		_, _ = db.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout=%d; PRAGMA foreign_keys=ON;", busyTimeoutMs))
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "_kanri_ttl_specs" (
		collection TEXT NOT NULL,
		index_name TEXT NOT NULL,
		field TEXT NOT NULL,
		expire_after_ns INTEGER NOT NULL,
		PRIMARY KEY (collection, index_name)
	)`); err != nil {
		// Best-effort close on open failure; primary schema init error is returned.
		_ = db.Close()
		return nil, fmt.Errorf("init sqlite ttl metadata table: %w", err)
	}

	readDB := db
	if isFile {
		if readPoolSize <= 0 {
			readPoolSize = max(4, runtime.NumCPU()*2)
			if readPoolSize > 32 {
				readPoolSize = 32
			}
		}
		readDSN := fmt.Sprintf(
			"file:%s?_pragma=busy_timeout(%d)&_pragma=query_only(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)",
			filepath.ToSlash(dbPath), busyTimeoutMs,
		)
		rdb, rErr := sql.Open("sqlite", readDSN)
		if rErr != nil {
			// Best-effort close of writer handle on read-pool init failure.
			_ = db.Close()
			return nil, fmt.Errorf("open sqlite reader pool %q: %w", dbPath, rErr)
		}
		rdb.SetMaxOpenConns(readPoolSize)
		rdb.SetMaxIdleConns(readPoolSize)
		if pErr := rdb.PingContext(ctx); pErr != nil {
			_ = rdb.Close() // Best-effort cleanup on read-pool ping failure; primary error is returned.
			_ = db.Close()  // Best-effort cleanup of writer pool on read-pool ping failure; primary error is returned.
			return nil, fmt.Errorf("ping sqlite reader pool %q: %w", dbPath, pErr)
		}
		readDB = rdb
	}

	sweepCtx, sweepCancel := context.WithCancel(context.Background())
	s := &Store{
		id:            id,
		path:          dbPath,
		db:            db,
		readDB:        readDB,
		engineVersion: "sqlite-" + ver,
		ensured:       make(map[string]bool),
		ttlRules:      make(map[string]ttlRule),
		sweepCancel:   sweepCancel,
		sweepDone:     make(chan struct{}),
	}
	if err := s.loadTTLRules(ctx); err != nil {
		sweepCancel()
		if readDB != db {
			// Best-effort close on open failure; primary TTL load error is returned.
			_ = readDB.Close()
		}
		// Best-effort close on open failure; primary TTL load error is returned.
		_ = db.Close()
		return nil, err
	}
	go s.runTTLSweeper(sweepCtx)
	return s, nil
}

func (s *Store) ID() string     { return s.id }
func (s *Store) Driver() string { return DriverName }

func (s *Store) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{
		Driver:               DriverName,
		EngineVersion:        s.engineVersion,
		NativeTransactions:   true,
		NativePartialUnique:  true,
		NativeTTL:            false,
		ManagedTTLSweeper:    true,
		ReadWriteConcurrency: "wal_multi_reader_single_writer",
	}
}

func (s *Store) Ping(ctx context.Context) error {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}
	return s.db.PingContext(ctx)
}

func (s *Store) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	if s.sweepCancel != nil {
		s.sweepCancel()
		select {
		case <-s.sweepDone:
		case <-ctx.Done():
		}
	}
	if s.readDB != nil && s.readDB != s.db {
		// Close read pool before closing writer handle so WAL-SHM stays valid until readers drain.
		_ = s.readDB.Close()
	}
	return s.db.Close()
}

func (s *Store) InTx(ctx context.Context) bool {
	_, ok := s.activeTx(ctx)
	return ok
}

func (s *Store) activeTx(ctx context.Context) (*sql.Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{store: s}).(*sql.Tx)
	return tx, ok && tx != nil
}

func (s *Store) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := s.activeTx(ctx); ok {
		return fn(ctx)
	}
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	txCtx, scope := datastore.BeginCommitScope(ctx)
	txCtx = context.WithValue(txCtx, txContextKey{store: s}, tx)
	if err := fn(txCtx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	scope.Commit()
	return nil
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) execer(ctx context.Context) (sqlExecer, error) {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return nil, datastore.ErrUnavailable
	}
	if tx, ok := s.activeTx(ctx); ok {
		return tx, nil
	}
	return s.db, nil
}

func (s *Store) readExecer(ctx context.Context) (sqlExecer, error) {
	s.mu.RLock()
	closed := s.closed
	rdb := s.readDB
	s.mu.RUnlock()
	if closed {
		return nil, datastore.ErrUnavailable
	}
	if tx, ok := s.activeTx(ctx); ok {
		return tx, nil
	}
	if rdb != nil {
		return rdb, nil
	}
	return s.db, nil
}

func safeTableName(collection string) (string, error) {
	if collection == "" {
		return "", fmt.Errorf("%w: empty collection name", datastore.ErrInvalidQuery)
	}
	for i := 0; i < len(collection); i++ {
		c := collection[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !ok {
			return "", fmt.Errorf("%w: invalid collection name %q", datastore.ErrInvalidQuery, collection)
		}
	}
	return "col_" + strings.ReplaceAll(collection, "-", "_"), nil
}

func safeIndexName(table, idxName string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, idxName)
	return "idx_" + table + "_" + clean
}

func (s *Store) ensureTable(ctx context.Context, collection string) (string, error) {
	tbl, err := safeTableName(collection)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	ok := s.ensured[tbl]
	s.mu.RUnlock()
	if ok {
		return tbl, nil
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return "", err
	}
	ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" (id TEXT PRIMARY KEY, doc TEXT NOT NULL, updated_at TEXT NOT NULL)`, tbl)
	if _, err := ex.ExecContext(ctx, ddl); err != nil {
		return "", fmt.Errorf("create sqlite table %q: %w", tbl, err)
	}
	// Only cache after non-tx or committed table creation.
	if !s.InTx(ctx) {
		s.mu.Lock()
		s.ensured[tbl] = true
		s.mu.Unlock()
	}
	return tbl, nil
}

func (s *Store) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	tbl, err := s.ensureTable(ctx, spec.Collection)
	if err != nil {
		return err
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return err
	}
	for _, idx := range spec.Indexes {
		if idx.Name == "" || len(idx.Keys) == 0 {
			continue
		}
		if idx.Multikey {
			// SQLite queries array fields through json_each; keep a marker index on the table
			// or index the raw json text so InspectSchema verifies presence cleanly.
			idxSQL := fmt.Sprintf(`CREATE INDEX IF NOT EXISTS "%s" ON "%s" (json_extract(doc, '%s'))`,
				safeIndexName(tbl, idx.Name), tbl, jsonPathExpr(idx.Keys[0].Field))
			if _, err := ex.ExecContext(ctx, idxSQL); err != nil {
				return fmt.Errorf("create sqlite multikey index %q on %q: %w", idx.Name, spec.Collection, err)
			}
			continue
		}
		keyExprs := make([]string, 0, len(idx.Keys))
		for _, k := range idx.Keys {
			if err := datastore.ValidateFieldPath(k.Field); err != nil {
				return err
			}
			colExpr := sqliteFieldExpr(k.Field)
			if k.Desc {
				colExpr += " DESC"
			}
			keyExprs = append(keyExprs, colExpr)
		}
		uniqueKW := ""
		if idx.Unique {
			uniqueKW = "UNIQUE "
		}
		whereClause := ""
		if !idx.PartialFilter.IsEmpty() {
			lit, err := buildSQLiteLiteralFilter(idx.PartialFilter)
			if err != nil {
				return fmt.Errorf("partial filter for index %q: %w", idx.Name, err)
			}
			whereClause = " WHERE " + lit
		}
		ddl := fmt.Sprintf(`CREATE %sINDEX IF NOT EXISTS "%s" ON "%s" (%s)%s`,
			uniqueKW, safeIndexName(tbl, idx.Name), tbl, strings.Join(keyExprs, ", "), whereClause)
		if _, err := ex.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("create sqlite index %q on %q: %w", idx.Name, spec.Collection, err)
		}
		if idx.TTL {
			rule := ttlRule{
				collection:  spec.Collection,
				indexName:   idx.Name,
				field:       idx.Keys[0].Field,
				expireAfter: idx.ExpireAfter,
			}
			if _, err := ex.ExecContext(ctx,
				`INSERT OR REPLACE INTO "_kanri_ttl_specs" (collection, index_name, field, expire_after_ns) VALUES (?, ?, ?, ?)`,
				rule.collection, rule.indexName, rule.field, int64(rule.expireAfter),
			); err != nil {
				return fmt.Errorf("register sqlite ttl rule %q: %w", idx.Name, err)
			}
			s.mu.Lock()
			s.ttlRules[rule.collection+"::"+rule.indexName] = rule
			s.mu.Unlock()
		}
	}
	return nil
}

func (s *Store) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	tbl, err := safeTableName(spec.Collection)
	if err != nil {
		return datastore.SchemaReport{}, err
	}
	ex, err := s.readExecer(ctx)
	if err != nil {
		return datastore.SchemaReport{}, err
	}
	rep := datastore.SchemaReport{Collection: spec.Collection, OK: true}
	var exists int
	if err := ex.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&exists); err != nil {
		return rep, err
	}
	if exists == 0 {
		rep.OK = false
		for _, idx := range spec.Indexes {
			rep.Missing = append(rep.Missing, idx.Name)
		}
		return rep, nil
	}
	rows, err := ex.QueryContext(ctx, `SELECT name, sql FROM sqlite_master WHERE type='index' AND tbl_name=?`, tbl)
	if err != nil {
		return rep, err
	}
	defer func() {
		// Rows close error does not invalidate already-scanned index or TTL metadata.
		_ = rows.Close()
	}()
	present := map[string]string{}
	for rows.Next() {
		var name string
		var sqlText sql.NullString
		if err := rows.Scan(&name, &sqlText); err != nil {
			return rep, err
		}
		present[name] = sqlText.String
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	for _, idx := range spec.Indexes {
		wantName := safeIndexName(tbl, idx.Name)
		sqlDef, ok := present[wantName]
		if !ok {
			rep.OK = false
			rep.Missing = append(rep.Missing, idx.Name)
			continue
		}
		if idx.Unique && !strings.Contains(strings.ToUpper(sqlDef), "CREATE UNIQUE INDEX") {
			rep.OK = false
			rep.Drifted = append(rep.Drifted, idx.Name)
		}
	}
	return rep, nil
}

func (s *Store) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	ex, err := s.readExecer(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]datastore.CollectionStat, 0, len(names))
	for _, name := range names {
		tbl, err := safeTableName(name)
		if err != nil {
			return nil, err
		}
		var exists int
		if err := ex.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&exists); err != nil {
			return nil, err
		}
		if exists == 0 {
			out = append(out, datastore.CollectionStat{Name: name, Exists: false, EstimatedCount: 0})
			continue
		}
		var cnt int64
		if err := ex.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(1) FROM "%s"`, tbl)).Scan(&cnt); err != nil {
			return nil, err
		}
		out = append(out, datastore.CollectionStat{Name: name, Exists: true, EstimatedCount: cnt})
	}
	return out, nil
}

func (s *Store) Collection(name string) datastore.Collection {
	return &sqliteCollection{store: s, name: name}
}

func (s *Store) loadTTLRules(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT collection, index_name, field, expire_after_ns FROM "_kanri_ttl_specs"`)
	if err != nil {
		return err
	}
	defer func() {
		// Rows close error does not invalidate already-scanned index or TTL metadata.
		_ = rows.Close()
	}()
	for rows.Next() {
		var r ttlRule
		var ns int64
		if err := rows.Scan(&r.collection, &r.indexName, &r.field, &ns); err != nil {
			return err
		}
		r.expireAfter = time.Duration(ns)
		s.ttlRules[r.collection+"::"+r.indexName] = r
	}
	return rows.Err()
}

func (s *Store) runTTLSweeper(ctx context.Context) {
	defer close(s.sweepDone)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.SweepTTLOnce(ctx, time.Now().UTC())
		}
	}
}

// SweepTTLOnce executes one immediate pass of registered TTL deletion rules.
func (s *Store) SweepTTLOnce(ctx context.Context, now time.Time) {
	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return
	}
	rules := make([]ttlRule, 0, len(s.ttlRules))
	for _, r := range s.ttlRules {
		rules = append(rules, r)
	}
	s.mu.RUnlock()
	for _, r := range rules {
		tbl, err := safeTableName(r.collection)
		if err != nil {
			continue
		}
		cutoff := datastore.FormatCanonicalTime(now.Add(-r.expireAfter))
		if s.readDB != nil && s.readDB != s.db {
			probeQ := fmt.Sprintf(`SELECT 1 FROM "%s" WHERE json_type(doc, '%s') = 'text' AND json_extract(doc, '%s') <= ? LIMIT 1`,
				tbl, jsonPathExpr(r.field), jsonPathExpr(r.field))
			var hit int
			if err := s.readDB.QueryRowContext(ctx, probeQ, cutoff).Scan(&hit); err != nil {
				continue
			}
		}
		q := fmt.Sprintf(`DELETE FROM "%s" WHERE json_type(doc, '%s') = 'text' AND json_extract(doc, '%s') <= ?`,
			tbl, jsonPathExpr(r.field), jsonPathExpr(r.field))
		_, _ = s.db.ExecContext(ctx, q, cutoff)
	}
}

type sqliteCollection struct {
	store *Store
	name  string
}

func (c *sqliteCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var o datastore.FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return false, err
	}
	whereSQL, args, err := buildSQLiteFilter(filter)
	if err != nil {
		return false, err
	}
	orderSQL, err := buildSQLiteOrder(o.Sort)
	if err != nil {
		return false, err
	}
	q := fmt.Sprintf(`SELECT doc FROM "%s"%s%s LIMIT 1`, tbl, whereSQL, orderSQL)
	ex, err := c.store.readExecer(ctx)
	if err != nil {
		return false, err
	}
	var raw string
	err = ex.QueryRowContext(ctx, q, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if out != nil {
		if err := datastore.DecodeJSON([]byte(raw), out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *sqliteCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return nil, err
	}
	whereSQL, args, err := buildSQLiteFilter(filter)
	if err != nil {
		return nil, err
	}
	orderSQL, err := buildSQLiteOrder(o.Sort)
	if err != nil {
		return nil, err
	}
	limitSQL := ""
	if o.Limit > 0 {
		limitSQL = fmt.Sprintf(" LIMIT %d", o.Limit)
		if o.Skip > 0 {
			limitSQL += fmt.Sprintf(" OFFSET %d", o.Skip)
		}
	} else if o.Skip > 0 {
		limitSQL = fmt.Sprintf(" LIMIT -1 OFFSET %d", o.Skip)
	}
	q := fmt.Sprintf(`SELECT doc FROM "%s"%s%s%s`, tbl, whereSQL, orderSQL, limitSQL)
	ex, err := c.store.readExecer(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := ex.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	// Buffer rows into memory so SQLite's single connection is freed immediately for any
	// subsequent writes while the caller iterates the cursor.
	defer func() {
		// Rows close error does not invalidate already-scanned index or TTL metadata.
		_ = rows.Close()
	}()
	var docs [][]byte
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		docs = append(docs, []byte(raw))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &sliceCursor{docs: docs, idx: -1}, nil
}

func (c *sqliteCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := buildSQLiteFilter(filter)
	if err != nil {
		return 0, err
	}
	ex, err := c.store.readExecer(ctx)
	if err != nil {
		return 0, err
	}
	var cnt int64
	if err := ex.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(1) FROM "%s"%s`, tbl, whereSQL), args...).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}

func (c *sqliteCollection) Insert(ctx context.Context, doc any) error {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return err
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	id, ok := datastore.ExtractID(m)
	if !ok {
		id = randomID()
		m["_id"] = id
	} else if _, hasUnderscore := m["_id"]; !hasUnderscore {
		m["_id"] = id
	}
	raw, err := datastore.MarshalCanonicalJSON(m)
	if err != nil {
		return err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return err
	}
	now := datastore.FormatCanonicalTime(time.Now().UTC())
	_, err = ex.ExecContext(ctx, fmt.Sprintf(`INSERT INTO "%s" (id, doc, updated_at) VALUES (?, ?, ?)`, tbl), id, string(raw), now)
	return mapSQLiteErr(err)
}

func (c *sqliteCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	var matched int64
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildSQLiteFilter(filter)
		if err != nil {
			return err
		}
		var existingID string
		qErr := ex.QueryRowContext(txCtx, fmt.Sprintf(`SELECT id FROM "%s"%s LIMIT 1`, tbl, whereSQL), args...).Scan(&existingID)
		now := datastore.FormatCanonicalTime(time.Now().UTC())
		if errors.Is(qErr, sql.ErrNoRows) {
			if !o.Upsert {
				matched = 0
				return nil
			}
			id, ok := datastore.ExtractID(m)
			if !ok {
				if seed, sErr := datastore.SeedFromFilter(filter); sErr == nil {
					if sid, sok := datastore.ExtractID(seed); sok {
						id = sid
					}
				}
			}
			if id == "" {
				id = randomID()
			}
			m["_id"] = id
			raw, err := datastore.MarshalCanonicalJSON(m)
			if err != nil {
				return err
			}
			if _, err := ex.ExecContext(txCtx, fmt.Sprintf(`INSERT INTO "%s" (id, doc, updated_at) VALUES (?, ?, ?)`, tbl), id, string(raw), now); err != nil {
				return mapSQLiteErr(err)
			}
			matched = 1
			return nil
		}
		if qErr != nil {
			return qErr
		}
		m["_id"] = existingID
		raw, err := datastore.MarshalCanonicalJSON(m)
		if err != nil {
			return err
		}
		if _, err := ex.ExecContext(txCtx, fmt.Sprintf(`UPDATE "%s" SET doc = ?, updated_at = ? WHERE id = ?`, tbl), string(raw), now, existingID); err != nil {
			return mapSQLiteErr(err)
		}
		matched = 1
		return nil
	})
	return matched, err
}

func (c *sqliteCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	found, err := c.FindOneAndUpdate(ctx, filter, update, nil, datastore.WithFAUUpsert(o.Upsert), datastore.WithReturnAfter(true))
	if err != nil {
		return 0, err
	}
	if found {
		return 1, nil
	}
	return 0, nil
}

func (c *sqliteCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	var count int64
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildSQLiteFilter(filter)
		if err != nil {
			return err
		}
		rows, err := ex.QueryContext(txCtx, fmt.Sprintf(`SELECT id, doc FROM "%s"%s`, tbl, whereSQL), args...)
		if err != nil {
			return err
		}
		type pair struct {
			id  string
			raw string
		}
		var targets []pair
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.id, &p.raw); err != nil {
				// Best-effort rows release on scan error; primary scan error is returned.
				_ = rows.Close()
				return err
			}
			targets = append(targets, p)
		}
		// Release rows before issuing updates on the single SQLite connection; rows.Err() is checked next.
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		now := datastore.FormatCanonicalTime(time.Now().UTC())
		for _, t := range targets {
			var m map[string]any
			if err := datastore.DecodeJSON([]byte(t.raw), &m); err != nil {
				return err
			}
			if err := datastore.ApplyUpdate(m, update, false); err != nil {
				return err
			}
			m["_id"] = t.id
			nextRaw, err := datastore.MarshalCanonicalJSON(m)
			if err != nil {
				return err
			}
			if _, err := ex.ExecContext(txCtx, fmt.Sprintf(`UPDATE "%s" SET doc = ?, updated_at = ? WHERE id = ?`, tbl), string(nextRaw), now, t.id); err != nil {
				return mapSQLiteErr(err)
			}
			count++
		}
		return nil
	})
	return count, err
}

func (c *sqliteCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return false, err
	}
	var found bool
	var resultRaw []byte
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildSQLiteFilter(filter)
		if err != nil {
			return err
		}
		orderSQL, err := buildSQLiteOrder(o.Sort)
		if err != nil {
			return err
		}
		var id, raw string
		qErr := ex.QueryRowContext(txCtx, fmt.Sprintf(`SELECT id, doc FROM "%s"%s%s LIMIT 1`, tbl, whereSQL, orderSQL), args...).Scan(&id, &raw)
		now := datastore.FormatCanonicalTime(time.Now().UTC())
		if errors.Is(qErr, sql.ErrNoRows) {
			if !o.Upsert {
				found = false
				return nil
			}
			m, err := datastore.SeedFromFilter(filter)
			if err != nil {
				return err
			}
			if err := datastore.ApplyUpdate(m, update, true); err != nil {
				return err
			}
			newID, ok := datastore.ExtractID(m)
			if !ok {
				newID = randomID()
			}
			m["_id"] = newID
			nextRaw, err := datastore.MarshalCanonicalJSON(m)
			if err != nil {
				return err
			}
			if _, err := ex.ExecContext(txCtx, fmt.Sprintf(`INSERT INTO "%s" (id, doc, updated_at) VALUES (?, ?, ?)`, tbl), newID, string(nextRaw), now); err != nil {
				return mapSQLiteErr(err)
			}
			found = true
			if o.ReturnAfter {
				resultRaw = nextRaw
			}
			return nil
		}
		if qErr != nil {
			return qErr
		}
		beforeRaw := []byte(raw)
		var m map[string]any
		if err := datastore.DecodeJSON(beforeRaw, &m); err != nil {
			return err
		}
		if err := datastore.ApplyUpdate(m, update, false); err != nil {
			return err
		}
		m["_id"] = id
		afterRaw, err := datastore.MarshalCanonicalJSON(m)
		if err != nil {
			return err
		}
		if _, err := ex.ExecContext(txCtx, fmt.Sprintf(`UPDATE "%s" SET doc = ?, updated_at = ? WHERE id = ?`, tbl), string(afterRaw), now, id); err != nil {
			return mapSQLiteErr(err)
		}
		found = true
		if o.ReturnAfter {
			resultRaw = afterRaw
		} else {
			resultRaw = beforeRaw
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	if found && out != nil && len(resultRaw) > 0 {
		if err := datastore.DecodeJSON(resultRaw, out); err != nil {
			return false, err
		}
	}
	return found, nil
}

func (c *sqliteCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	var deleted int64
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildSQLiteFilter(filter)
		if err != nil {
			return err
		}
		var id string
		qErr := ex.QueryRowContext(txCtx, fmt.Sprintf(`SELECT id FROM "%s"%s LIMIT 1`, tbl, whereSQL), args...).Scan(&id)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		if qErr != nil {
			return qErr
		}
		res, err := ex.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM "%s" WHERE id = ?`, tbl), id)
		if err != nil {
			return err
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return deleted, err
}

func (c *sqliteCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := buildSQLiteFilter(filter)
	if err != nil {
		return 0, err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, err
	}
	res, err := ex.ExecContext(ctx, fmt.Sprintf(`DELETE FROM "%s"%s`, tbl, whereSQL), args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (c *sqliteCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return err
	}
	whereSQL, args, err := buildSQLiteFilter(filter)
	if err != nil {
		return err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return err
	}
	// Touch updated_at inside the transaction to upgrade SQLite deferred tx to write lock.
	now := datastore.FormatCanonicalTime(time.Now().UTC())
	allArgs := append([]any{now}, args...)
	_, err = ex.ExecContext(ctx, fmt.Sprintf(`UPDATE "%s" SET updated_at = ?%s`, tbl, whereSQL), allArgs...)
	return err
}

// --- SQLite Filter & Sort Translation ---

func jsonPathExpr(field string) string {
	return "$." + field
}

func sqliteFieldExpr(field string) string {
	if field == "_id" {
		return "id"
	}
	return fmt.Sprintf("json_extract(doc, '%s')", jsonPathExpr(field))
}

func normalizeSQLiteArg(v any) any {
	switch x := v.(type) {
	case time.Time:
		return datastore.FormatCanonicalTime(x)
	case *time.Time:
		if x == nil {
			return nil
		}
		return datastore.FormatCanonicalTime(*x)
	case bool:
		if x {
			return 1
		}
		return 0
	default:
		return x
	}
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func buildSQLiteFilter(f datastore.Filter) (string, []any, error) {
	if f.IsEmpty() {
		return "", nil, nil
	}
	var args []any
	expr, err := translateSQLiteFilter(f, &args)
	if err != nil {
		return "", nil, err
	}
	if expr == "" {
		return "", nil, nil
	}
	return " WHERE " + expr, args, nil
}

func translateSQLiteFilter(f datastore.Filter, args *[]any) (string, error) {
	switch f.Op {
	case "", datastore.OpAll:
		return "1=1", nil
	case datastore.OpAnd:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := translateSQLiteFilter(c, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		if len(parts) == 0 {
			return "1=1", nil
		}
		return strings.Join(parts, " AND "), nil
	case datastore.OpOr:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := translateSQLiteFilter(c, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		if len(parts) == 0 {
			return "1=0", nil
		}
		return strings.Join(parts, " OR "), nil
	case datastore.OpNot:
		if len(f.Children) != 1 {
			return "", fmt.Errorf("%w: not expects 1 child", datastore.ErrInvalidQuery)
		}
		p, err := translateSQLiteFilter(f.Children[0], args)
		if err != nil {
			return "", err
		}
		return "NOT COALESCE((" + p + "), 0)", nil
	}

	if err := datastore.ValidateFieldPath(f.Field); err != nil {
		return "", err
	}
	col := sqliteFieldExpr(f.Field)
	switch f.Op {
	case datastore.OpEq:
		if f.Value == nil {
			return fmt.Sprintf("(%s IS NULL)", col), nil
		}
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s = ?)", col), nil
	case datastore.OpNe:
		if f.Value == nil {
			return fmt.Sprintf("(%s IS NOT NULL)", col), nil
		}
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s IS NULL OR %s != ?)", col, col), nil
	case datastore.OpGt:
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s > ?)", col), nil
	case datastore.OpGte:
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s >= ?)", col), nil
	case datastore.OpLt:
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s < ?)", col), nil
	case datastore.OpLte:
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf("(%s <= ?)", col), nil
	case datastore.OpIn, datastore.OpNin:
		if len(f.Values) == 0 {
			if f.Op == datastore.OpIn {
				return "1=0", nil
			}
			return "1=1", nil
		}
		qs := make([]string, len(f.Values))
		for i, v := range f.Values {
			qs[i] = "?"
			*args = append(*args, normalizeSQLiteArg(v))
		}
		if f.Op == datastore.OpIn {
			return fmt.Sprintf("(%s IN (%s))", col, strings.Join(qs, ",")), nil
		}
		return fmt.Sprintf("(%s IS NULL OR %s NOT IN (%s))", col, col, strings.Join(qs, ",")), nil
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		if f.Field == "_id" {
			if want {
				return "id IS NOT NULL", nil
			}
			return "1=0", nil
		}
		if want {
			return fmt.Sprintf("(json_type(doc, '%s') IS NOT NULL)", jsonPathExpr(f.Field)), nil
		}
		return fmt.Sprintf("(json_type(doc, '%s') IS NULL)", jsonPathExpr(f.Field)), nil
	case datastore.OpType:
		typ, _ := f.Value.(datastore.ValueType)
		jt := fmt.Sprintf("json_type(doc, '%s')", jsonPathExpr(f.Field))
		switch typ {
		case datastore.ValueString:
			return fmt.Sprintf("(%s = 'text')", jt), nil
		case datastore.ValueNumber:
			return fmt.Sprintf("(%s IN ('integer','real'))", jt), nil
		case datastore.ValueBool:
			return fmt.Sprintf("(%s IN ('true','false'))", jt), nil
		case datastore.ValueArray:
			return fmt.Sprintf("(%s = 'array')", jt), nil
		case datastore.ValueObject:
			return fmt.Sprintf("(%s = 'object')", jt), nil
		case datastore.ValueNull:
			return fmt.Sprintf("(%s = 'null')", jt), nil
		default:
			return "", fmt.Errorf("%w: unsupported value type %q", datastore.ErrInvalidQuery, typ)
		}
	case datastore.OpContainsFold:
		sub, _ := f.Value.(string)
		*args = append(*args, "%"+escapeLike(strings.ToLower(sub))+"%")
		return fmt.Sprintf(`(LOWER(CAST(%s AS TEXT)) LIKE ? ESCAPE '\')`, col), nil
	case datastore.OpPrefixFold:
		pre, _ := f.Value.(string)
		*args = append(*args, escapeLike(strings.ToLower(pre))+"%")
		return fmt.Sprintf(`(LOWER(CAST(%s AS TEXT)) LIKE ? ESCAPE '\')`, col), nil
	case datastore.OpArrayContains:
		*args = append(*args, normalizeSQLiteArg(f.Value))
		return fmt.Sprintf(`EXISTS (SELECT 1 FROM json_each(doc, '%s') WHERE json_each.value = ?)`, jsonPathExpr(f.Field)), nil
	case datastore.OpArrayContainsAny:
		if len(f.Values) == 0 {
			return "1=0", nil
		}
		qs := make([]string, len(f.Values))
		for i, v := range f.Values {
			qs[i] = "?"
			*args = append(*args, normalizeSQLiteArg(v))
		}
		return fmt.Sprintf(`EXISTS (SELECT 1 FROM json_each(doc, '%s') WHERE json_each.value IN (%s))`, jsonPathExpr(f.Field), strings.Join(qs, ",")), nil
	default:
		return "", fmt.Errorf("%w: unsupported filter op %q", datastore.ErrInvalidQuery, f.Op)
	}
}

func buildSQLiteLiteralFilter(f datastore.Filter) (string, error) {
	switch f.Op {
	case "", datastore.OpAll:
		return "1=1", nil
	case datastore.OpAnd:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := buildSQLiteLiteralFilter(c)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		return strings.Join(parts, " AND "), nil
	case datastore.OpOr:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := buildSQLiteLiteralFilter(c)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		return strings.Join(parts, " OR "), nil
	}
	if err := datastore.ValidateFieldPath(f.Field); err != nil {
		return "", err
	}
	col := sqliteFieldExpr(f.Field)
	switch f.Op {
	case datastore.OpEq:
		lit, err := sqliteLiteral(f.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s = %s", col, lit), nil
	case datastore.OpGt:
		lit, err := sqliteLiteral(f.Value)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s > %s", col, lit), nil
	case datastore.OpIn:
		lits := make([]string, len(f.Values))
		for i, v := range f.Values {
			l, err := sqliteLiteral(v)
			if err != nil {
				return "", err
			}
			lits[i] = l
		}
		return fmt.Sprintf("%s IN (%s)", col, strings.Join(lits, ", ")), nil
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		if want {
			return fmt.Sprintf("json_type(doc, '%s') IS NOT NULL", jsonPathExpr(f.Field)), nil
		}
		return fmt.Sprintf("json_type(doc, '%s') IS NULL", jsonPathExpr(f.Field)), nil
	case datastore.OpType:
		typ, _ := f.Value.(datastore.ValueType)
		jt := fmt.Sprintf("json_type(doc, '%s')", jsonPathExpr(f.Field))
		switch typ {
		case datastore.ValueString:
			return fmt.Sprintf("%s = 'text'", jt), nil
		case datastore.ValueNumber:
			return fmt.Sprintf("%s IN ('integer','real')", jt), nil
		case datastore.ValueBool:
			return fmt.Sprintf("%s IN ('true','false')", jt), nil
		default:
			return fmt.Sprintf("%s = '%s'", jt, string(typ)), nil
		}
	default:
		return "", fmt.Errorf("%w: unsupported partial-index filter op %q", datastore.ErrInvalidQuery, f.Op)
	}
}

func sqliteLiteral(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	case bool:
		if x {
			return "1", nil
		}
		return "0", nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case time.Time:
		return "'" + datastore.FormatCanonicalTime(x) + "'", nil
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return "'" + strings.ReplaceAll(string(raw), "'", "''") + "'", nil
	}
}

func buildSQLiteOrder(keys []datastore.SortKey) (string, error) {
	if len(keys) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if err := datastore.ValidateFieldPath(k.Field); err != nil {
			return "", err
		}
		dir := "ASC"
		if k.Desc {
			dir = "DESC"
		}
		parts = append(parts, fmt.Sprintf("%s %s", sqliteFieldExpr(k.Field), dir))
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

func mapSQLiteErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed") {
		return fmt.Errorf("%w: %v", datastore.ErrDuplicateKey, err)
	}
	return err
}

func randomID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type sliceCursor struct {
	docs [][]byte
	idx  int
}

func (c *sliceCursor) Next(context.Context) bool {
	c.idx++
	return c.idx < len(c.docs)
}

func (c *sliceCursor) Decode(out any) error {
	if c.idx < 0 || c.idx >= len(c.docs) {
		return datastore.ErrNotFound
	}
	return datastore.DecodeJSON(c.docs[c.idx], out)
}

func (c *sliceCursor) Err() error                  { return nil }
func (c *sliceCursor) Close(context.Context) error { return nil }

var _ = sort.Strings

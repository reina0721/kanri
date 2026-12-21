package pgdriver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const DriverName = "postgres"

type Factory struct{}

func NewFactory() *Factory { return &Factory{} }

func (f *Factory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:       DriverName,
		SlotID:       "datastore:sql",
		Kind:         storage.KindDatastore,
		DisplayName:  "PostgreSQL",
		Description:  "PostgreSQL database using pgxpool, JSONB document tables, native expression/partial-unique/GIN indexes, FOR UPDATE row locks, and ACID transactions.",
		SecretFields: []string{"password", "tlsKeyBase64"},
		Fields: []storage.DriverFieldSpec{
			{Key: "dsn", Type: "string", Required: true, Placeholder: "postgres://user@127.0.0.1:5432/kanri?sslmode=disable"},
			{Key: "password", Type: "secret", Sensitive: true, Placeholder: "Optional password override"},
			{Key: "schema", Type: "string", Default: "public", Placeholder: "public"},
			{Key: "maxConns", Type: "int", Default: 25, Placeholder: "25"},
			{Key: "minConns", Type: "int", Default: 4, Placeholder: "4"},
			{Key: "tlsCaBase64", Type: "multiline", Placeholder: "Optional base64 PEM CA"},
			{Key: "tlsCertBase64", Type: "multiline", Placeholder: "Optional base64 PEM client cert"},
			{Key: "tlsKeyBase64", Type: "secret", Sensitive: true, Placeholder: "Optional base64 PEM client key"},
		},
	}
}

func (f *Factory) Probe(ctx context.Context, spec storage.StoreSpec, _ storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	dsn, _ := spec.Config["dsn"].(string)
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return storage.ProbeResult{OK: false, Code: "postgres.invalid_config", Message: "postgres store requires non-empty 'dsn'", LatencyMs: time.Since(start).Milliseconds()}
	}
	poolCfg, err := parsePoolConfig(dsn)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "postgres.invalid_config", Message: fmt.Sprintf("parse postgres dsn: %v", err), LatencyMs: time.Since(start).Milliseconds()}
	}
	if pwd, _ := spec.Config["password"].(string); pwd != "" {
		poolCfg.ConnConfig.Password = pwd
	}
	if tlsCfg, err := buildTLSConfig(spec.Config); err != nil {
		return storage.ProbeResult{OK: false, Code: "postgres.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	} else if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}
	schema, _ := spec.Config["schema"].(string)
	schema = strings.TrimSpace(schema)
	if schema == "" {
		schema = "public"
	}
	if !validIdent(schema) {
		return storage.ProbeResult{OK: false, Code: "postgres.invalid_config", Message: fmt.Sprintf("invalid postgres schema %q", schema), LatencyMs: time.Since(start).Milliseconds()}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(probeCtx, poolCfg.ConnConfig)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "postgres.open_failed", Message: fmt.Sprintf("connect postgres: %v", err), LatencyMs: time.Since(start).Milliseconds()}
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		// Ephemeral probe connection cleanup after version query completes; probe result is already finalized.
		_ = conn.Close(closeCtx)
		closeCancel()
	}()
	pingStart := time.Now()
	var ver string
	if err := conn.QueryRow(probeCtx, `SELECT current_setting('server_version')`).Scan(&ver); err != nil {
		return storage.ProbeResult{OK: false, Code: "postgres.ping_failed", Message: err.Error(), LatencyMs: time.Since(pingStart).Milliseconds()}
	}
	return storage.ProbeResult{
		OK:            true,
		Code:          "postgres.ok",
		Message:       "PostgreSQL store reachable",
		LatencyMs:     time.Since(pingStart).Milliseconds(),
		EngineVersion: "postgres-" + ver,
		Details: map[string]any{
			"schema":             schema,
			"nativeTransactions": true,
			"partialUnique":      true,
		},
	}
}

func (f *Factory) Open(ctx context.Context, id string, spec storage.StoreSpec, _ storage.OpenOptions) (storage.OpenedStore, error) {
	st, err := Open(ctx, id, spec)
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

type txContextKey struct{ store *Store }

type ttlRule struct {
	collection  string
	indexName   string
	field       string
	expireAfter time.Duration
}

// Store implements datastore.Store backed by PostgreSQL + JSONB.
type Store struct {
	id            string
	schema        string
	pool          *pgxpool.Pool
	engineVersion string

	mu          sync.RWMutex
	ensured     map[string]bool
	ttlRules    map[string]ttlRule
	fieldTypes  map[string]map[string]datastore.ValueType
	schemaEpoch uint64
	closed      bool

	sweepCancel context.CancelFunc
	sweepDone   chan struct{}
}

func dsnHasPoolMaxConns(dsn string) bool {
	if strings.Contains(dsn, "://") {
		_, query, ok := strings.Cut(dsn, "?")
		if !ok {
			return false
		}
		for _, part := range strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == ';' }) {
			k, _, _ := strings.Cut(part, "=")
			if strings.EqualFold(k, "pool_max_conns") {
				return true
			}
		}
		return false
	}
	for _, field := range strings.Fields(dsn) {
		k, _, ok := strings.Cut(field, "=")
		if ok && strings.EqualFold(k, "pool_max_conns") {
			return true
		}
	}
	return false
}

func parsePoolConfig(dsn string) (*pgxpool.Config, error) {
	hasMaxConns := dsnHasPoolMaxConns(dsn)
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if !hasMaxConns && cfg.MaxConns <= 0 {
		cfg.MaxConns = 25
	} else if !hasMaxConns {
		cfg.MaxConns = 25
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeCacheStatement {
		return cfg, nil
	}
	// pgx consumes default_query_exec_mode while building the pool config.
	// pgconn retains the resolved parameter, including settings from PGSERVICE.
	resolved, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if _, explicit := resolved.RuntimeParams["default_query_exec_mode"]; !explicit {
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
	}
	return cfg, nil
}

func Open(ctx context.Context, id string, spec storage.StoreSpec) (*Store, error) {
	dsn, _ := spec.Config["dsn"].(string)
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("postgres store requires non-empty 'dsn'")
	}
	poolCfg, err := parsePoolConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if pwd, _ := spec.Config["password"].(string); pwd != "" {
		poolCfg.ConnConfig.Password = pwd
	}
	if maxC := readInt(spec.Config["maxConns"]); maxC > 0 {
		poolCfg.MaxConns = int32(maxC)
	} else if poolCfg.MaxConns <= 0 {
		poolCfg.MaxConns = 25
	}
	if mode, _ := spec.Config["queryExecMode"].(string); strings.TrimSpace(mode) != "" {
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "cache_describe":
			poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
		case "cache_statement":
			poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheStatement
		case "exec":
			poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
		default:
			return nil, fmt.Errorf("invalid postgres queryExecMode %q", mode)
		}
	}
	if _, hasMin := spec.Config["minConns"]; hasMin {
		minC := readInt(spec.Config["minConns"])
		if minC < 0 {
			minC = 0
		}
		if int32(minC) > poolCfg.MaxConns {
			minC = int(poolCfg.MaxConns)
		}
		poolCfg.MinConns = int32(minC)
	} else if poolCfg.MinConns == 0 {
		poolCfg.MinConns = min(int32(4), poolCfg.MaxConns)
	}
	if poolCfg.MaxConnIdleTime == 0 {
		poolCfg.MaxConnIdleTime = 10 * time.Minute
	}
	if poolCfg.MaxConnLifetime == 0 {
		poolCfg.MaxConnLifetime = 30 * time.Minute
	}
	if poolCfg.HealthCheckPeriod == 0 {
		poolCfg.HealthCheckPeriod = time.Minute
	}
	if poolCfg.ConnConfig.DialFunc == nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		poolCfg.ConnConfig.DialFunc = dialer.DialContext
	}
	if tlsCfg, err := buildTLSConfig(spec.Config); err != nil {
		return nil, err
	} else if tlsCfg != nil {
		poolCfg.ConnConfig.TLSConfig = tlsCfg
	}
	schema, _ := spec.Config["schema"].(string)
	schema = strings.TrimSpace(schema)
	if schema == "" {
		schema = "public"
	}
	if !validIdent(schema) {
		return nil, fmt.Errorf("invalid postgres schema %q", schema)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	var ver string
	var initialized bool
	const metadataStatus = `SELECT current_setting('server_version'),
		to_regclass(format('%I._kanri_schema_objects', $1::text)) IS NOT NULL AND
		to_regclass(format('%I._kanri_ttl_specs', $1::text)) IS NOT NULL`
	if err := pool.QueryRow(ctx, metadataStatus, schema).Scan(&ver, &initialized); err != nil {
		pool.Close()
		return nil, fmt.Errorf("query postgres metadata: %w", err)
	}
	if !initialized {
		if err := initMetadata(ctx, pool, schema); err != nil {
			pool.Close()
			return nil, err
		}
	}

	sweepCtx, sweepCancel := context.WithCancel(context.Background())
	s := &Store{
		id:            id,
		schema:        schema,
		pool:          pool,
		engineVersion: "postgres-" + ver,
		ensured:       make(map[string]bool),
		ttlRules:      make(map[string]ttlRule),
		fieldTypes:    make(map[string]map[string]datastore.ValueType),
		sweepCancel:   sweepCancel,
		sweepDone:     make(chan struct{}),
	}
	if err := s.loadTTLRules(ctx); err != nil {
		sweepCancel()
		pool.Close()
		return nil, err
	}
	go s.runTTLSweeper(sweepCtx)
	return s, nil
}

func buildTLSConfig(cfg map[string]any) (*tls.Config, error) {
	caB64, _ := cfg["tlsCaBase64"].(string)
	certB64, _ := cfg["tlsCertBase64"].(string)
	keyB64, _ := cfg["tlsKeyBase64"].(string)
	caB64 = strings.TrimSpace(caB64)
	certB64 = strings.TrimSpace(certB64)
	keyB64 = strings.TrimSpace(keyB64)
	if caB64 == "" && certB64 == "" && keyB64 == "" {
		return nil, nil
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caB64 != "" {
		pemBytes, err := base64.StdEncoding.DecodeString(caB64)
		if err != nil {
			return nil, fmt.Errorf("decode postgres tlsCaBase64: %w", err)
		}
		cp := x509.NewCertPool()
		if !cp.AppendCertsFromPEM(pemBytes) {
			return nil, errors.New("invalid postgres CA PEM")
		}
		tlsCfg.RootCAs = cp
	}
	if certB64 != "" || keyB64 != "" {
		if certB64 == "" || keyB64 == "" {
			return nil, errors.New("postgres tlsCertBase64 and tlsKeyBase64 must be provided together")
		}
		certPEM, err := base64.StdEncoding.DecodeString(certB64)
		if err != nil {
			return nil, fmt.Errorf("decode postgres tlsCertBase64: %w", err)
		}
		keyPEM, err := base64.StdEncoding.DecodeString(keyB64)
		if err != nil {
			return nil, fmt.Errorf("decode postgres tlsKeyBase64: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("load postgres client cert/key: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{pair}
	}
	return tlsCfg, nil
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
		ReadWriteConcurrency: "mvcc_row_locks",
	}
}

func (s *Store) Ping(ctx context.Context) error {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}
	return s.pool.Ping(ctx)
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
	s.pool.Close()
	return nil
}

func (s *Store) InTx(ctx context.Context) bool {
	_, ok := s.activeTx(ctx)
	return ok
}

func (s *Store) activeTx(ctx context.Context) (pgx.Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{store: s}).(*schemaTx)
	if !ok {
		return nil, false
	}
	return tx.Tx, true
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
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	state := &schemaTx{Tx: tx}
	txCtx, scope := datastore.BeginCommitScope(ctx)
	txCtx = context.WithValue(txCtx, txContextKey{store: s}, state)
	if err := fn(txCtx); err != nil {
		return err
	}
	if err := state.commit(ctx, s); err != nil {
		return err
	}
	scope.Commit()
	return nil
}

type pgExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Store) execer(ctx context.Context) (pgExecer, error) {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return nil, datastore.ErrUnavailable
	}
	if tx, ok := s.activeTx(ctx); ok {
		return tx, nil
	}
	return s.pool, nil
}

func validIdent(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func safeTableIdent(collection string) (string, error) {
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
	table := "col_" + strings.ReplaceAll(collection, "-", "_")
	// PostgreSQL truncated longer unquoted and quoted identifiers in older releases.
	return table[:min(len(table), 63)], nil
}

func (s *Store) qualifiedTable(tbl string) string {
	return fmt.Sprintf(`"%s"."%s"`, s.schema, tbl)
}

func safePGIndexName(tbl, idxName string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, idxName)
	name := "idx_" + tbl + "_" + clean
	if len(name) > 60 {
		sum := sha256.Sum256([]byte(tbl + ":" + clean))
		name = name[:51] + "_" + hex.EncodeToString(sum[:4])
	}
	return name
}

func legacyTruncatedPGIndexName(tbl, idxName string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, idxName)
	name := "idx_" + tbl + "_" + clean
	if len(name) > 60 {
		return name[:60]
	}
	return name
}

func (s *Store) lookupFieldTypes(tbl string) map[string]datastore.ValueType {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	ft := s.fieldTypes[tbl]
	s.mu.RUnlock()
	return ft
}

func (s *Store) ensureTable(ctx context.Context, collection string) (string, error) {
	tbl, err := safeTableIdent(collection)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	ok := s.ensured[tbl]
	s.mu.RUnlock()
	if ok {
		return tbl, nil
	}
	err = s.WithinTx(ctx, func(ctx context.Context) error {
		state := ctx.Value(txContextKey{store: s}).(*schemaTx)
		if state.tables[tbl] {
			return nil
		}
		for _, col := range state.prepared {
			if col.table == tbl {
				return nil
			}
		}
		if err := lockSchema(ctx, state.Tx, s.schema); err != nil {
			return err
		}
		ddl := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s %s", s.qualifiedTable(tbl), tableColumns)
		if _, err := state.Exec(ctx, ddl); err != nil {
			return fmt.Errorf("create postgres table %q: %w", tbl, err)
		}
		if state.tables == nil {
			state.tables = make(map[string]bool)
		}
		state.tables[tbl] = true
		return nil
	})
	return tbl, err
}

func (s *Store) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	tbl, err := safeTableIdent(spec.Collection)
	if err != nil {
		return datastore.SchemaReport{}, err
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return datastore.SchemaReport{}, err
	}
	rep := datastore.SchemaReport{Collection: spec.Collection, OK: true}
	var exists bool
	if err := ex.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2)`,
		s.schema, tbl,
	).Scan(&exists); err != nil {
		return rep, err
	}
	if !exists {
		rep.OK = false
		for _, idx := range spec.Indexes {
			rep.Missing = append(rep.Missing, idx.Name)
		}
		return rep, nil
	}
	rows, err := ex.Query(ctx,
		`SELECT indexname, indexdef FROM pg_indexes WHERE schemaname = $1 AND tablename = $2`,
		s.schema, tbl,
	)
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	present := map[string]string{}
	for rows.Next() {
		var name, def string
		if err := rows.Scan(&name, &def); err != nil {
			return rep, err
		}
		present[name] = def
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	for _, idx := range spec.Indexes {
		wantName := safePGIndexName(tbl, idx.Name)
		def, ok := present[wantName]
		if !ok {
			rep.OK = false
			rep.Missing = append(rep.Missing, idx.Name)
			continue
		}
		if idx.Unique && !strings.Contains(strings.ToUpper(def), "CREATE UNIQUE INDEX") {
			rep.OK = false
			rep.Drifted = append(rep.Drifted, idx.Name)
		}
	}
	return rep, nil
}

func (s *Store) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	if len(names) == 0 {
		return nil, nil
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return nil, err
	}
	tables := make([]string, len(names))
	for i, name := range names {
		tbl, err := safeTableIdent(name)
		if err != nil {
			return nil, err
		}
		tables[i] = tbl
	}
	rows, err := ex.Query(ctx,
		`SELECT c.relname, c.reltuples::bigint
		 FROM pg_catalog.pg_class c
		 JOIN pg_catalog.pg_namespace ns ON ns.oid = c.relnamespace
		 WHERE ns.nspname = $1 AND c.relkind IN ('r', 'p') AND c.relname = ANY($2::text[])`,
		s.schema, tables,
	)
	if err != nil {
		return nil, err
	}
	found := make(map[string]int64, len(tables))
	for rows.Next() {
		var rel string
		var tuples int64
		if scanErr := rows.Scan(&rel, &tuples); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		found[rel] = tuples
	}
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return nil, rowErr
	}

	out := make([]datastore.CollectionStat, len(names))
	var unanalyzedIdx []int
	for i, name := range names {
		tuples, exists := found[tables[i]]
		if !exists {
			out[i] = datastore.CollectionStat{Name: name, Exists: false, EstimatedCount: 0}
			continue
		}
		out[i] = datastore.CollectionStat{Name: name, Exists: true, EstimatedCount: tuples}
		if tuples <= 0 {
			unanalyzedIdx = append(unanalyzedIdx, i)
		}
	}
	if len(unanalyzedIdx) > 0 {
		// Newly created tables prior to first ANALYZE report reltuples=-1; count them in a single pipelined batch.
		var batch pgx.Batch
		for _, idx := range unanalyzedIdx {
			batch.Queue(fmt.Sprintf(`SELECT COUNT(1) FROM %s`, s.qualifiedTable(tables[idx])))
		}
		var br pgx.BatchResults
		if tx, ok := s.activeTx(ctx); ok {
			br = tx.SendBatch(ctx, &batch)
		} else {
			br = s.pool.SendBatch(ctx, &batch)
		}
		for _, idx := range unanalyzedIdx {
			var cnt int64
			if err := br.QueryRow().Scan(&cnt); err != nil {
				// Best-effort batch release; primary scan error is returned.
				_ = br.Close()
				return nil, err
			}
			out[idx].EstimatedCount = cnt
		}
		if err := br.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) Collection(name string) datastore.Collection {
	return &pgCollection{store: s, name: name}
}

func (s *Store) loadTTLRules(ctx context.Context) error {
	ttlTable := fmt.Sprintf(`"%s"."_kanri_ttl_specs"`, s.schema)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT collection, index_name, field, expire_after_ns FROM %s`, ttlTable))
	if err != nil {
		return err
	}
	defer rows.Close()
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
	const baseInterval = 2 * time.Minute
	const maxInterval = 5 * time.Minute
	interval := baseInterval
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if deleted := s.sweepTTLBatch(ctx, time.Now().UTC()); deleted > 0 {
				interval = baseInterval
			} else if interval < maxInterval {
				interval = min(interval+time.Minute, maxInterval)
			}
			timer.Reset(interval)
		}
	}
}

func (s *Store) SweepTTLOnce(ctx context.Context, now time.Time) {
	_ = s.sweepTTLBatch(ctx, now)
}

func (s *Store) sweepTTLBatch(ctx context.Context, now time.Time) int64 {
	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return 0
	}
	rules := make([]ttlRule, 0, len(s.ttlRules))
	for _, r := range s.ttlRules {
		rules = append(rules, r)
	}
	s.mu.RUnlock()
	if len(rules) == 0 {
		return 0
	}
	type ttlQuery struct {
		sql    string
		cutoff string
	}
	queries := make([]ttlQuery, 0, len(rules))
	var batch pgx.Batch
	for _, r := range rules {
		tbl, err := safeTableIdent(r.collection)
		if err != nil {
			continue
		}
		if err := datastore.ValidateFieldPath(r.field); err != nil {
			continue
		}
		cutoff := datastore.FormatCanonicalTime(now.Add(-r.expireAfter))
		q := fmt.Sprintf(`DELETE FROM %s WHERE jsonb_typeof(%s) = 'string' AND (%s) <= $1`,
			s.qualifiedTable(tbl), pgJSONBPath(r.field), pgTextPath(r.field))
		batch.Queue(q, cutoff)
		queries = append(queries, ttlQuery{sql: q, cutoff: cutoff})
	}
	if len(queries) == 0 {
		return 0
	}
	br := s.pool.SendBatch(ctx, &batch)
	var totalDeleted int64
	failedAt := -1
	for i := range queries {
		tag, err := br.Exec()
		if err != nil {
			failedAt = i
			break
		}
		totalDeleted += tag.RowsAffected()
	}
	// Release pipelined batch before issuing any isolated fallback statements.
	_ = br.Close()
	if failedAt >= 0 {
		// In pgx/v5 a pipeline error aborts subsequent queued statements; retry the
		// remaining rules individually so one missing/errored table does not starve others.
		for i := failedAt + 1; i < len(queries); i++ {
			if ctx.Err() != nil {
				break
			}
			if tag, err := s.pool.Exec(ctx, queries[i].sql, queries[i].cutoff); err == nil {
				totalDeleted += tag.RowsAffected()
			}
		}
	}
	return totalDeleted
}

type pgCollection struct {
	store *Store
	name  string
}

func (c *pgCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var o datastore.FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return false, err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return false, err
	}
	orderSQL, err := buildPGOrder(o.Sort, c.store.lookupFieldTypes(tbl))
	if err != nil {
		return false, err
	}
	projSQL, err := pgProjectionExpr(o.Projection)
	if err != nil {
		return false, err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return false, err
	}
	var raw []byte
	err = ex.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM %s%s%s LIMIT 1`, projSQL, c.store.qualifiedTable(tbl), whereSQL, orderSQL), args...).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if out != nil {
		if err := datastore.DecodeJSON(raw, out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *pgCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return nil, err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return nil, err
	}
	orderSQL, err := buildPGOrder(o.Sort, c.store.lookupFieldTypes(tbl))
	if err != nil {
		return nil, err
	}
	projSQL, err := pgProjectionExpr(o.Projection)
	if err != nil {
		return nil, err
	}
	limitSQL := ""
	if o.Limit > 0 {
		limitSQL += fmt.Sprintf(" LIMIT %d", o.Limit)
	}
	if o.Skip > 0 {
		limitSQL += fmt.Sprintf(" OFFSET %d", o.Skip)
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := ex.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s%s%s%s`, projSQL, c.store.qualifiedTable(tbl), whereSQL, orderSQL, limitSQL), args...)
	if err != nil {
		return nil, err
	}
	return &pgCursor{rows: rows}, nil
}

func (c *pgCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return 0, err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, err
	}
	var cnt int64
	if err := ex.QueryRow(ctx, fmt.Sprintf(`SELECT COUNT(1) FROM %s%s`, c.store.qualifiedTable(tbl), whereSQL), args...).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}

func (c *pgCollection) Insert(ctx context.Context, doc any) error {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return err
	}
	id, raw, err := encodeInsert(doc)
	if err != nil {
		return err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return err
	}
	_, err = ex.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (id, doc, updated_at) VALUES ($1, $2::jsonb, NOW())`, c.store.qualifiedTable(tbl)), id, string(raw))
	return mapPGErr(err)
}

func (c *pgCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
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
	return c.replaceFast(ctx, tbl, filter, m, o.Upsert)
}

func (c *pgCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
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

func (c *pgCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	if n, handled, fastErr := c.updateManyFast(ctx, tbl, filter, update); handled {
		return n, fastErr
	}
	var count int64
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildPGFilter(filter)
		if err != nil {
			return err
		}
		rows, err := ex.Query(txCtx, fmt.Sprintf(`SELECT id, doc FROM %s%s FOR UPDATE`, c.store.qualifiedTable(tbl), whereSQL), args...)
		if err != nil {
			return err
		}
		type pair struct {
			id  string
			raw []byte
		}
		var targets []pair
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.id, &p.raw); err != nil {
				rows.Close()
				return err
			}
			targets = append(targets, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(targets) == 0 {
			return nil
		}
		tx, inTx := c.store.activeTx(txCtx)
		updateSQL := fmt.Sprintf(`UPDATE %s SET doc = $1::jsonb, updated_at = NOW() WHERE id = $2`, c.store.qualifiedTable(tbl))
		var batch pgx.Batch
		for _, t := range targets {
			var m map[string]any
			if err := datastore.DecodeJSON(t.raw, &m); err != nil {
				return err
			}
			if err := datastore.ApplyUpdate(m, update, false); err != nil {
				return err
			}
			m["_id"] = t.id
			nextRaw, err := marshalPGJSON(m)
			if err != nil {
				return err
			}
			if inTx {
				batch.Queue(updateSQL, string(nextRaw), t.id)
			} else {
				if _, err := ex.Exec(txCtx, updateSQL, string(nextRaw), t.id); err != nil {
					return mapPGErr(err)
				}
				count++
			}
		}
		if inTx && batch.Len() > 0 {
			br := tx.SendBatch(txCtx, &batch)
			for range targets {
				if _, err := br.Exec(); err != nil {
					// Best-effort close of batch results before returning primary update error.
					_ = br.Close()
					return mapPGErr(err)
				}
				count++
			}
			if err := br.Close(); err != nil {
				return mapPGErr(err)
			}
		}
		return nil
	})
	return count, err
}

func (c *pgCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return false, err
	}
	if fastFound, handled, fastErr := c.findOneAndUpdateFast(ctx, tbl, filter, update, out, o); handled {
		return fastFound, fastErr
	}
	var found bool
	var resultRaw []byte
	err = c.store.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := c.store.execer(txCtx)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildPGFilter(filter)
		if err != nil {
			return err
		}
		orderSQL, err := buildPGOrder(o.Sort, c.store.lookupFieldTypes(tbl))
		if err != nil {
			return err
		}
		var id string
		var raw []byte
		qErr := ex.QueryRow(txCtx, fmt.Sprintf(`SELECT id, doc FROM %s%s%s LIMIT 1 FOR UPDATE`, c.store.qualifiedTable(tbl), whereSQL, orderSQL), args...).Scan(&id, &raw)
		if errors.Is(qErr, pgx.ErrNoRows) {
			if !o.Upsert {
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
			nextRaw, err := marshalPGJSON(m)
			if err != nil {
				return err
			}
			if _, err := ex.Exec(txCtx, fmt.Sprintf(`INSERT INTO %s (id, doc, updated_at) VALUES ($1, $2::jsonb, NOW())`, c.store.qualifiedTable(tbl)), newID, string(nextRaw)); err != nil {
				return mapPGErr(err)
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
		beforeRaw := append([]byte(nil), raw...)
		var m map[string]any
		if err := datastore.DecodeJSON(beforeRaw, &m); err != nil {
			return err
		}
		if err := datastore.ApplyUpdate(m, update, false); err != nil {
			return err
		}
		m["_id"] = id
		afterRaw, err := marshalPGJSON(m)
		if err != nil {
			return err
		}
		if _, err := ex.Exec(txCtx, fmt.Sprintf(`UPDATE %s SET doc = $1::jsonb, updated_at = NOW() WHERE id = $2`, c.store.qualifiedTable(tbl)), string(afterRaw), id); err != nil {
			return mapPGErr(err)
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

func (c *pgCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	return c.deleteOneFast(ctx, tbl, filter)
}

func (c *pgCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return 0, err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := ex.Exec(ctx, fmt.Sprintf(`DELETE FROM %s%s`, c.store.qualifiedTable(tbl), whereSQL), args...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (c *pgCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	tbl, err := c.store.ensureTable(ctx, c.name)
	if err != nil {
		return err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return err
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return err
	}
	rows, err := ex.Query(ctx, fmt.Sprintf(`SELECT id FROM %s%s FOR UPDATE`, c.store.qualifiedTable(tbl), whereSQL), args...)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

// --- PostgreSQL JSONB Filter & Sort Translation ---

func pgPathArray(field string) string {
	return "{" + strings.ReplaceAll(field, ".", ",") + "}"
}

func pgTextPath(field string) string {
	if field == "_id" {
		return "id"
	}
	return fmt.Sprintf("doc #>> '%s'", pgPathArray(field))
}

func pgJSONBPath(field string) string {
	return fmt.Sprintf("doc #> '%s'", pgPathArray(field))
}

func pgTypedNumberExpr(field string) string {
	return fmt.Sprintf("(CASE WHEN jsonb_typeof(%s) = 'number' THEN (%s)::double precision END)", pgJSONBPath(field), pgTextPath(field))
}

func pgTypedBoolExpr(field string) string {
	return fmt.Sprintf("(CASE WHEN jsonb_typeof(%s) = 'boolean' THEN (%s)::boolean END)", pgJSONBPath(field), pgTextPath(field))
}

func pgCompareExpr(field string, val any) (expr string, arg any) {
	if field == "_id" {
		return "id", val
	}
	switch x := val.(type) {
	case time.Time:
		return "(" + pgTextPath(field) + ")", datastore.FormatCanonicalTime(x)
	case *time.Time:
		if x == nil {
			return "(" + pgTextPath(field) + ")", nil
		}
		return "(" + pgTextPath(field) + ")", datastore.FormatCanonicalTime(*x)
	case bool:
		return pgTypedBoolExpr(field), x
	case int, int32, int64, uint, uint32, uint64, float32, float64:
		return pgTypedNumberExpr(field), toFloat64(x)
	default:
		return "(" + pgTextPath(field) + ")", val
	}
}

func toFloat64(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	default:
		return 0
	}
}

func buildPGFilter(f datastore.Filter) (string, []any, error) {
	if f.IsEmpty() {
		return "", nil, nil
	}
	var args []any
	expr, err := translatePGFilter(f, &args)
	if err != nil {
		return "", nil, err
	}
	if expr == "" {
		return "", nil, nil
	}
	return " WHERE " + expr, args, nil
}

func nextParam(args *[]any, v any) string {
	*args = append(*args, v)
	return fmt.Sprintf("$%d", len(*args))
}

func escapeLikePG(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func translatePGFilter(f datastore.Filter, args *[]any) (string, error) {
	switch f.Op {
	case "", datastore.OpAll:
		return "TRUE", nil
	case datastore.OpAnd:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := translatePGFilter(c, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		if len(parts) == 0 {
			return "TRUE", nil
		}
		return strings.Join(parts, " AND "), nil
	case datastore.OpOr:
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := translatePGFilter(c, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		if len(parts) == 0 {
			return "FALSE", nil
		}
		return strings.Join(parts, " OR "), nil
	case datastore.OpNot:
		if len(f.Children) != 1 {
			return "", fmt.Errorf("%w: not expects 1 child", datastore.ErrInvalidQuery)
		}
		p, err := translatePGFilter(f.Children[0], args)
		if err != nil {
			return "", err
		}
		return "NOT COALESCE((" + p + "), FALSE)", nil
	}

	if err := datastore.ValidateFieldPath(f.Field); err != nil {
		return "", err
	}
	switch f.Op {
	case datastore.OpEq, datastore.OpNe, datastore.OpGt, datastore.OpGte, datastore.OpLt, datastore.OpLte:
		if f.Value == nil {
			if f.Op == datastore.OpEq {
				if f.Field == "_id" {
					return "id IS NULL", nil
				}
				return fmt.Sprintf("(%s IS NULL OR jsonb_typeof(%s) = 'null')", pgJSONBPath(f.Field), pgJSONBPath(f.Field)), nil
			}
			if f.Op == datastore.OpNe {
				if f.Field == "_id" {
					return "id IS NOT NULL", nil
				}
				return fmt.Sprintf("(%s IS NOT NULL AND jsonb_typeof(%s) != 'null')", pgJSONBPath(f.Field), pgJSONBPath(f.Field)), nil
			}
		}
		sqlOp := map[datastore.FilterOp]string{
			datastore.OpEq:  "=",
			datastore.OpNe:  "!=",
			datastore.OpGt:  ">",
			datastore.OpGte: ">=",
			datastore.OpLt:  "<",
			datastore.OpLte: "<=",
		}[f.Op]
		lhs, arg := pgCompareExpr(f.Field, f.Value)
		if b, isBool := f.Value.(bool); isBool && strings.HasPrefix(lhs, "(CASE WHEN jsonb_typeof(") {
			if f.Op == datastore.OpEq {
				return fmt.Sprintf("(%s = %t)", lhs, b), nil
			}
			if f.Op == datastore.OpNe {
				return fmt.Sprintf("NOT COALESCE((%s = %t), FALSE)", lhs, b), nil
			}
		}
		p := nextParam(args, arg)
		if strings.HasPrefix(lhs, "(CASE WHEN jsonb_typeof(") {
			if f.Op == datastore.OpNe {
				return fmt.Sprintf("NOT COALESCE((%s = %s), FALSE)", lhs, p), nil
			}
			return fmt.Sprintf("(%s %s %s)", lhs, sqlOp, p), nil
		}
		if f.Op == datastore.OpNe {
			return fmt.Sprintf("(%s IS NULL OR %s != %s)", lhs, lhs, p), nil
		}
		return fmt.Sprintf("(%s %s %s)", lhs, sqlOp, p), nil
	case datastore.OpIn, datastore.OpNin:
		if len(f.Values) == 0 {
			if f.Op == datastore.OpIn {
				return "FALSE", nil
			}
			return "TRUE", nil
		}
		// Fast path: homogeneous string/time slices compile to indexable `= ANY($N::text[])`.
		if strVals, ok := allStringOrTimeValues(f.Values); ok {
			p := nextParam(args, strVals)
			lhs := "(" + pgTextPath(f.Field) + ")"
			if f.Field == "_id" {
				lhs = "id"
			}
			expr := fmt.Sprintf("(%s = ANY(%s::text[]))", lhs, p)
			if f.Op == datastore.OpNin {
				return "NOT COALESCE(" + expr + ", FALSE)", nil
			}
			return expr, nil
		}
		// Fast path: homogeneous numeric slices compile to indexable `= ANY($N::double precision[])`.
		if f.Field != "_id" {
			if numVals, ok := allNumericValues(f.Values); ok {
				p := nextParam(args, numVals)
				expr := fmt.Sprintf("(%s = ANY(%s::double precision[]))", pgTypedNumberExpr(f.Field), p)
				if f.Op == datastore.OpNin {
					return "NOT COALESCE(" + expr + ", FALSE)", nil
				}
				return expr, nil
			}
		}
		parts := make([]string, 0, len(f.Values))
		for _, v := range f.Values {
			eqExpr, err := translatePGFilter(datastore.Eq(f.Field, v), args)
			if err != nil {
				return "", err
			}
			parts = append(parts, eqExpr)
		}
		joined := "(" + strings.Join(parts, " OR ") + ")"
		if f.Op == datastore.OpNin {
			return "NOT COALESCE(" + joined + ", FALSE)", nil
		}
		return joined, nil
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		if f.Field == "_id" {
			if want {
				return "id IS NOT NULL", nil
			}
			return "FALSE", nil
		}
		if want {
			return fmt.Sprintf("(%s IS NOT NULL)", pgJSONBPath(f.Field)), nil
		}
		return fmt.Sprintf("(%s IS NULL)", pgJSONBPath(f.Field)), nil
	case datastore.OpType:
		typ, _ := f.Value.(datastore.ValueType)
		pgType := string(typ)
		if typ == datastore.ValueBool {
			pgType = "boolean"
		}
		return fmt.Sprintf("(jsonb_typeof(%s) = '%s')", pgJSONBPath(f.Field), pgType), nil
	case datastore.OpContainsFold:
		sub, _ := f.Value.(string)
		p := nextParam(args, "%"+escapeLikePG(sub)+"%")
		return fmt.Sprintf(`(%s ILIKE %s ESCAPE '\')`, pgTextPath(f.Field), p), nil
	case datastore.OpPrefixFold:
		pre, _ := f.Value.(string)
		p := nextParam(args, escapeLikePG(pre)+"%")
		return fmt.Sprintf(`(%s ILIKE %s ESCAPE '\')`, pgTextPath(f.Field), p), nil
	case datastore.OpArrayContains:
		rawElem, err := marshalPGJSON([]any{f.Value})
		if err != nil {
			return "", err
		}
		p := nextParam(args, string(rawElem))
		return fmt.Sprintf(`(jsonb_typeof(%s) = 'array' AND (%s) @> %s::jsonb)`, pgJSONBPath(f.Field), pgJSONBPath(f.Field), p), nil
	case datastore.OpArrayContainsAny:
		if len(f.Values) == 0 {
			return "FALSE", nil
		}
		if strVals, ok := allStringOrTimeValues(f.Values); ok {
			p := nextParam(args, strVals)
			return fmt.Sprintf(`(jsonb_typeof(%s) = 'array' AND (%s) ?| %s::text[])`, pgJSONBPath(f.Field), pgJSONBPath(f.Field), p), nil
		}
		parts := make([]string, 0, len(f.Values))
		for _, v := range f.Values {
			rawElem, err := marshalPGJSON([]any{v})
			if err != nil {
				return "", err
			}
			p := nextParam(args, string(rawElem))
			parts = append(parts, fmt.Sprintf("((%s) @> %s::jsonb)", pgJSONBPath(f.Field), p))
		}
		return fmt.Sprintf(`(jsonb_typeof(%s) = 'array' AND (%s))`, pgJSONBPath(f.Field), strings.Join(parts, " OR ")), nil
	default:
		return "", fmt.Errorf("%w: unsupported filter op %q", datastore.ErrInvalidQuery, f.Op)
	}
}

func buildPGLiteralFilter(f datastore.Filter) (string, error) {
	switch f.Op {
	case "", datastore.OpAll:
		return "TRUE", nil
	case datastore.OpAnd:
		if len(f.Children) == 0 {
			return "TRUE", nil
		}
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := buildPGLiteralFilter(c)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+p+")")
		}
		return strings.Join(parts, " AND "), nil
	case datastore.OpOr:
		if len(f.Children) == 0 {
			return "FALSE", nil
		}
		parts := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			p, err := buildPGLiteralFilter(c)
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
	switch f.Op {
	case datastore.OpEq:
		if f.Value == nil {
			if f.Field == "_id" {
				return "id IS NULL", nil
			}
			return fmt.Sprintf("(%s IS NULL OR jsonb_typeof(%s) = 'null')", pgJSONBPath(f.Field), pgJSONBPath(f.Field)), nil
		}
		switch x := f.Value.(type) {
		case bool:
			return fmt.Sprintf("(%s = %t)", pgTypedBoolExpr(f.Field), x), nil
		case string:
			return fmt.Sprintf("(%s) = '%s'", pgTextPath(f.Field), strings.ReplaceAll(x, "'", "''")), nil
		case int, int32, int64, uint, uint32, uint64, float32, float64:
			numLit, ok := formatNumericDelta(x)
			if !ok {
				return "", fmt.Errorf("%w: non-finite numeric partial filter", datastore.ErrInvalidQuery)
			}
			return fmt.Sprintf("(%s = %s)", pgTypedNumberExpr(f.Field), numLit), nil
		default:
			raw, _ := json.Marshal(x)
			return fmt.Sprintf("(%s) = '%s'", pgTextPath(f.Field), strings.ReplaceAll(string(raw), "'", "''")), nil
		}
	case datastore.OpGt:
		if s, ok := f.Value.(string); ok {
			return fmt.Sprintf("(%s) > '%s'", pgTextPath(f.Field), strings.ReplaceAll(s, "'", "''")), nil
		}
		numLit, ok := formatNumericDelta(f.Value)
		if !ok {
			return "", fmt.Errorf("%w: non-numeric partial OpGt value", datastore.ErrInvalidQuery)
		}
		return fmt.Sprintf("(%s > %s)", pgTypedNumberExpr(f.Field), numLit), nil
	case datastore.OpIn:
		if len(f.Values) == 0 {
			return "FALSE", nil
		}
		lits := make([]string, len(f.Values))
		for i, v := range f.Values {
			lits[i] = "'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
		}
		return fmt.Sprintf("(%s) IN (%s)", pgTextPath(f.Field), strings.Join(lits, ", ")), nil
	case datastore.OpType:
		typ, _ := f.Value.(datastore.ValueType)
		pgType := string(typ)
		if typ == datastore.ValueBool {
			pgType = "boolean"
		}
		return fmt.Sprintf("jsonb_typeof(%s) = '%s'", pgJSONBPath(f.Field), pgType), nil
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		if want {
			return fmt.Sprintf("(%s) IS NOT NULL", pgJSONBPath(f.Field)), nil
		}
		return fmt.Sprintf("(%s) IS NULL", pgJSONBPath(f.Field)), nil
	default:
		return "", fmt.Errorf("%w: unsupported postgres partial-index op %q", datastore.ErrInvalidQuery, f.Op)
	}
}

func buildPGOrder(keys []datastore.SortKey, fieldTypes map[string]datastore.ValueType) (string, error) {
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
		if k.Field == "_id" {
			parts = append(parts, "id "+dir)
			continue
		}
		if ft, known := fieldTypes[k.Field]; known {
			switch ft {
			case datastore.ValueNumber:
				parts = append(parts, pgTypedNumberExpr(k.Field)+" "+dir)
			case datastore.ValueBool:
				parts = append(parts, pgTypedBoolExpr(k.Field)+" "+dir)
			default:
				parts = append(parts, fmt.Sprintf("(%s) %s", pgTextPath(k.Field), dir))
			}
			continue
		}
		// Undeclared sort field: order numbers numerically when numeric, otherwise lexically via text path.
		parts = append(parts, fmt.Sprintf("%s %s, (%s) %s", pgTypedNumberExpr(k.Field), dir, pgTextPath(k.Field), dir))
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

func mapPGErr(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s", datastore.ErrDuplicateKey, pgErr.Message)
	}
	return err
}

func readInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func randomID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type pgCursor struct {
	rows pgx.Rows
}

func (c *pgCursor) Next(context.Context) bool { return c.rows.Next() }

func (c *pgCursor) Decode(out any) error {
	var raw []byte
	if err := c.rows.Scan(&raw); err != nil {
		return err
	}
	return datastore.DecodeJSON(raw, out)
}

func (c *pgCursor) Err() error { return c.rows.Err() }
func (c *pgCursor) Close(context.Context) error {
	c.rows.Close()
	return nil
}

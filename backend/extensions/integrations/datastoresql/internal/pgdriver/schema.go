package pgdriver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const schemaVersion = 3
const tableColumns = "(id TEXT PRIMARY KEY, doc JSONB NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())"
const lockSQL = "SELECT pg_advisory_xact_lock(hashtextextended('kanri.schema:' || $1, 0))"

func lockSchema(ctx context.Context, tx pgx.Tx, schema string) error {
	_, err := tx.Exec(ctx, lockSQL, schema)
	return err
}

func initMetadata(ctx context.Context, pool *pgxpool.Pool, schema string) error {
	// All names passed here have been validated by validIdent. The simple query
	// runs in one implicit transaction, including the database-scoped advisory lock.
	init := fmt.Sprintf("SELECT pg_advisory_xact_lock(hashtextextended('kanri.schema:%s', 0));", schema)
	if schema != "public" {
		init += fmt.Sprintf(`CREATE SCHEMA IF NOT EXISTS "%s";`, schema)
	}
	init += fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%[1]s"."_kanri_ttl_specs" (
		collection TEXT NOT NULL, index_name TEXT NOT NULL, field TEXT NOT NULL,
		expire_after_ns BIGINT NOT NULL, PRIMARY KEY (collection, index_name));
		CREATE TABLE IF NOT EXISTS "%[1]s"."_kanri_schema_objects" (
		name TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, object_oid OID NOT NULL)`, schema)
	_, err := pool.Exec(ctx, init)
	return err
}

type preparedCollection struct {
	name, table, fingerprint string
	indexes                  []preparedIndex
	rules                    []ttlRule
	fieldTypes               map[string]datastore.ValueType
}

type preparedIndex struct {
	name, legacyName, fingerprint, clause string
	unique                                bool
}

func (idx preparedIndex) ddl(table, name string) string {
	prefix := "CREATE INDEX"
	if idx.unique {
		prefix = "CREATE UNIQUE INDEX"
	}
	return fmt.Sprintf(`%s "%s" ON %s %s`, prefix, name, table, idx.clause)
}

func indexClause(idx datastore.IndexSpec) (string, error) {
	if idx.Multikey {
		if err := datastore.ValidateFieldPath(idx.Keys[0].Field); err != nil {
			return "", err
		}
		return fmt.Sprintf("USING GIN ((%s))", pgJSONBPath(idx.Keys[0].Field)), nil
	}
	keys := make([]string, 0, len(idx.Keys))
	for _, k := range idx.Keys {
		if err := datastore.ValidateFieldPath(k.Field); err != nil {
			return "", err
		}
		var expr string
		switch {
		case k.Field == "_id":
			expr = "id"
		case k.KeyType == datastore.ValueNumber:
			expr = pgTypedNumberExpr(k.Field)
		case k.KeyType == datastore.ValueBool:
			expr = pgTypedBoolExpr(k.Field)
		default:
			expr = "(" + pgTextPath(k.Field) + ")"
		}
		if k.Desc {
			expr += " DESC"
		}
		keys = append(keys, expr)
	}
	clause := "(" + strings.Join(keys, ", ") + ")"
	if !idx.PartialFilter.IsEmpty() {
		filter, err := buildPGLiteralFilter(idx.PartialFilter)
		if err != nil {
			return "", err
		}
		clause += " WHERE " + filter
	}
	return clause, nil
}

// SchemaSpec's public JSON omits partial filters. Sign them explicitly alongside
// the declared spec and the driver schema version.
func fingerprint(spec any, filters []datastore.Filter) (string, error) {
	raw, err := json.Marshal(struct {
		Version int
		Spec    any
		Filters []datastore.Filter
	}{schemaVersion, spec, filters})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

func compileSchemas(specs []datastore.SchemaSpec) ([]preparedCollection, error) {
	out := make([]preparedCollection, 0, len(specs))
	seen := make(map[string]string)
	for _, spec := range specs {
		tbl, err := safeTableIdent(spec.Collection)
		if err != nil {
			return nil, err
		}
		col := preparedCollection{name: spec.Collection, table: tbl}
		var filters []datastore.Filter
		for _, idx := range spec.Indexes {
			filters = append(filters, idx.PartialFilter)
			if idx.Name == "" || len(idx.Keys) == 0 {
				continue
			}
			name := safePGIndexName(tbl, idx.Name)
			legacyName := legacyTruncatedPGIndexName(tbl, idx.Name)
			clause, err := indexClause(idx)
			if err != nil {
				return nil, err
			}
			sig, err := fingerprint(idx, []datastore.Filter{idx.PartialFilter})
			if err != nil {
				return nil, err
			}
			col.indexes = append(col.indexes, preparedIndex{name: name, legacyName: legacyName, fingerprint: sig, clause: clause, unique: idx.Unique && !idx.Multikey})
			if !idx.Multikey {
				for _, k := range idx.Keys {
					if k.Field == "" || k.Field == "_id" {
						continue
					}
					if col.fieldTypes == nil {
						col.fieldTypes = make(map[string]datastore.ValueType)
					}
					if prev, exists := col.fieldTypes[k.Field]; !exists || (prev == "" && k.KeyType != "") {
						col.fieldTypes[k.Field] = k.KeyType
					}
				}
			}
			if idx.TTL && !idx.Multikey {
				col.rules = append(col.rules, ttlRule{collection: spec.Collection, indexName: idx.Name, field: idx.Keys[0].Field, expireAfter: idx.ExpireAfter})
			}
		}
		col.fingerprint, err = fingerprint(spec, filters)
		if err != nil {
			return nil, err
		}
		if prior, ok := seen[tbl]; ok {
			if prior == col.fingerprint {
				continue
			}
			return nil, fmt.Errorf("%w: conflicting postgres table declarations: %s", datastore.ErrInvalidQuery, tbl)
		}
		seen[tbl] = col.fingerprint
		for _, idx := range col.indexes {
			if _, ok := seen[idx.name]; ok {
				return nil, fmt.Errorf("%w: colliding postgres index name: %s", datastore.ErrInvalidQuery, idx.name)
			}
			seen[idx.name] = idx.fingerprint
		}
		out = append(out, col)
	}
	return out, nil
}

type schemaTx struct {
	pgx.Tx
	prepared []preparedCollection
	tables   map[string]bool
}

func (tx *schemaTx) commit(ctx context.Context, s *Store) error {
	if len(tx.prepared) == 0 && len(tx.tables) == 0 {
		return tx.Tx.Commit(ctx)
	}
	// Publish in commit order for overlapping operations against this store.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := tx.Tx.Commit(ctx); err != nil {
		return err
	}
	for tbl := range tx.tables {
		s.ensured[tbl] = true
	}
	s.publishSchemas(tx.prepared)
	return nil
}

// publishSchemas is called with s.mu held.
func (s *Store) publishSchemas(cols []preparedCollection) {
	s.schemaEpoch++
	for _, c := range cols {
		s.ensured[c.table] = true
		if len(c.fieldTypes) > 0 {
			if s.fieldTypes == nil {
				s.fieldTypes = make(map[string]map[string]datastore.ValueType)
			}
			ft := s.fieldTypes[c.table]
			if ft == nil {
				ft = make(map[string]datastore.ValueType, len(c.fieldTypes))
				s.fieldTypes[c.table] = ft
			}
			for field, typ := range c.fieldTypes {
				if typ != "" || ft[field] == "" {
					ft[field] = typ
				}
			}
		}
		for k, rule := range s.ttlRules {
			if rule.collection == c.name {
				delete(s.ttlRules, k)
			}
		}
		for _, rule := range c.rules {
			s.ttlRules[rule.collection+"::"+rule.indexName] = rule
		}
	}
}

type catalogObject struct {
	kind, table, signature string
	valid                  bool
}

func (s *Store) catalogObjects(ctx context.Context, tx pgx.Tx, names []string) (map[string]catalogObject, error) {
	stmt := fmt.Sprintf(`SELECT c.relname, c.relkind::text, COALESCE(t.relname,''), COALESCE(i.indisvalid AND i.indisready, true),
		COALESCE(m.fingerprint,'') FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace ns ON ns.oid=c.relnamespace
		LEFT JOIN pg_catalog.pg_index i ON i.indexrelid=c.oid
		LEFT JOIN pg_catalog.pg_class t ON t.oid=i.indrelid
		LEFT JOIN %s m ON m.name=c.relname AND m.object_oid=c.oid
		WHERE ns.nspname=$1 AND c.relname=ANY($2::text[])`, s.qualifiedTable("_kanri_schema_objects"))
	rows, err := tx.Query(ctx, stmt, s.schema, names)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]catalogObject)
	for rows.Next() {
		var name string
		var obj catalogObject
		if err := rows.Scan(&name, &obj.kind, &obj.table, &obj.valid, &obj.signature); err != nil {
			return nil, err
		}
		out[name] = obj
	}
	return out, rows.Err()
}

func (s *Store) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	return s.EnsureSchemas(ctx, []datastore.SchemaSpec{spec})
}

func (s *Store) EnsureSchemas(ctx context.Context, specs []datastore.SchemaSpec) error {
	if len(specs) == 0 {
		return nil
	}
	cols, err := compileSchemas(specs)
	if err != nil {
		return err
	}
	outer := s.InTx(ctx)
	if !outer {
		s.mu.RLock()
		epoch, closed := s.schemaEpoch, s.closed
		s.mu.RUnlock()
		if closed {
			return datastore.ErrUnavailable
		}
		current, err := s.schemasCurrent(ctx, cols)
		if err != nil {
			return err
		}
		if current {
			s.mu.Lock()
			if s.schemaEpoch == epoch {
				s.publishSchemas(cols)
				s.mu.Unlock()
				return nil
			}
			s.mu.Unlock()
		}
	}
	return s.WithinTx(ctx, func(ctx context.Context) error {
		state := ctx.Value(txContextKey{store: s}).(*schemaTx)
		prepare := func(tx pgx.Tx) error {
			if err := lockSchema(ctx, tx, s.schema); err != nil {
				return err
			}
			if err := s.prepareObjects(ctx, tx, cols); err != nil {
				return err
			}
			return s.reconcileTTL(ctx, tx, cols)
		}
		// An existing caller transaction owns its commit. A savepoint prevents
		// incomplete schema work from escaping even if that caller handles an error.
		if outer {
			if err := pgx.BeginFunc(ctx, state.Tx, prepare); err != nil {
				return err
			}
		} else if err := prepare(state.Tx); err != nil {
			return err
		}
		state.prepared = append(state.prepared, cols...)
		return nil
	})
}

// schemasCurrent observes all markers, their live relation OIDs, and TTL rules in
// one snapshot. A cold or changed catalog is checked again under the writer lock.
func (s *Store) schemasCurrent(ctx context.Context, cols []preparedCollection) (bool, error) {
	names, sigs := objectSignatures(cols)
	collections, owners, ttlNames, fields, durations := declaredTTL(cols)
	stmt := fmt.Sprintf(`WITH objects(name,sig) AS (SELECT * FROM unnest($2::text[],$3::text[])),
		desired(collection,index_name,field,expire_after_ns) AS (SELECT * FROM unnest($5::text[],$6::text[],$7::text[],$8::bigint[])),
		active AS (SELECT * FROM %s WHERE collection=ANY($4::text[]))
		SELECT NOT EXISTS(SELECT 1 FROM objects w
			LEFT JOIN pg_class c ON c.relname=w.name AND c.relnamespace=(SELECT oid FROM pg_namespace WHERE nspname=$1)
			LEFT JOIN %s m ON m.name=w.name AND m.object_oid=c.oid
			LEFT JOIN pg_index i ON i.indexrelid=c.oid
			WHERE m.fingerprint IS DISTINCT FROM w.sig OR NOT (i.indisvalid AND i.indisready))
		AND NOT EXISTS(SELECT 1 FROM desired d FULL JOIN active a USING(collection,index_name)
			WHERE (d.field,d.expire_after_ns) IS DISTINCT FROM (a.field,a.expire_after_ns))`, s.qualifiedTable("_kanri_ttl_specs"), s.qualifiedTable("_kanri_schema_objects"))
	var current bool
	err := s.pool.QueryRow(ctx, stmt, s.schema, names, sigs, collections, owners, ttlNames, fields, durations).Scan(&current)
	return current, err
}

type pendingIndex struct {
	index preparedIndex
	table string
}

// PostgreSQL normalizes both definitions on the same server. The empty comparison
// table is created and dropped in one transaction under the configured schema's
// ordinary CREATE privilege. Its indexes never scan application data.
func (s *Store) compareIndexes(ctx context.Context, tx pgx.Tx, existing []pendingIndex) (map[string]bool, error) {
	shadow := "kanri_shadow_" + randomID()
	table := s.qualifiedTable(shadow)
	if _, err := tx.Exec(ctx, fmt.Sprintf("CREATE TABLE %s %s", table, tableColumns)); err != nil {
		return nil, fmt.Errorf("create empty table for postgres index comparison: %w", err)
	}
	var batch pgx.Batch
	var names, probes []string
	for i, item := range existing {
		probe := fmt.Sprintf("%s_%d", shadow, i)
		batch.Queue(item.index.ddl(table, probe))
		names = append(names, item.index.name)
		probes = append(probes, probe)
	}
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT z.name,
		i.indisunique = pi.indisunique AND i.indisvalid AND i.indisready AND
		substring(pg_get_indexdef(i.indexrelid) from ' USING .*$') =
		substring(pg_get_indexdef(pi.indexrelid) from ' USING .*$')
		FROM unnest($2::text[], $3::text[]) AS z(name, probe)
		JOIN pg_index i ON i.indexrelid = to_regclass(format('%I.%I', $1::text,z.name))
		JOIN pg_index pi ON pi.indexrelid = to_regclass(format('%I.%I',$1::text,z.probe))`, s.schema, names, probes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var name string
		var equal bool
		if err := rows.Scan(&name, &equal); err != nil {
			return nil, err
		}
		out[name] = equal
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "DROP TABLE "+table); err != nil {
		return nil, err
	}
	return out, nil
}

func objectSignatures(cols []preparedCollection) (names, sigs []string) {
	for _, col := range cols {
		names = append(names, col.table)
		sigs = append(sigs, col.fingerprint)
		for _, idx := range col.indexes {
			names = append(names, idx.name)
			sigs = append(sigs, idx.fingerprint)
		}
	}
	return names, sigs
}

func (s *Store) prepareObjects(ctx context.Context, tx pgx.Tx, cols []preparedCollection) error {
	names, sigs := objectSignatures(cols)
	lookupNames := names
	var legacyCandidates []string
	for _, col := range cols {
		for _, idx := range col.indexes {
			if idx.legacyName != "" && idx.legacyName != idx.name {
				legacyCandidates = append(legacyCandidates, idx.legacyName)
			}
		}
	}
	if len(legacyCandidates) > 0 {
		lookupNames = make([]string, 0, len(names)+len(legacyCandidates))
		lookupNames = append(lookupNames, names...)
		lookupNames = append(lookupNames, legacyCandidates...)
	}
	objects, err := s.catalogObjects(ctx, tx, lookupNames)
	if err != nil {
		return err
	}
	var tables, drops, indexes pgx.Batch
	var existing []pendingIndex
	var legacyDrops []string
	for _, col := range cols {
		table := s.qualifiedTable(col.table)
		obj, ok := objects[col.table]
		if !ok {
			tables.Queue(fmt.Sprintf("CREATE TABLE %s %s", table, tableColumns))
		} else if obj.kind != "r" && obj.kind != "p" {
			return fmt.Errorf("postgres schema object %q is not a table", col.table)
		}
		for _, idx := range col.indexes {
			if idx.legacyName != "" && idx.legacyName != idx.name {
				if legacyObj, hasLegacy := objects[idx.legacyName]; hasLegacy && legacyObj.kind == "i" && legacyObj.table == col.table {
					drops.Queue("DROP INDEX IF EXISTS " + s.qualifiedTable(idx.legacyName))
					legacyDrops = append(legacyDrops, idx.legacyName)
				}
			}
			obj, ok := objects[idx.name]
			switch {
			case !ok:
				indexes.Queue(idx.ddl(table, idx.name))
			case obj.table != col.table:
				return fmt.Errorf("postgres index %q belongs to another table", idx.name)
			case obj.signature != idx.fingerprint || !obj.valid:
				existing = append(existing, pendingIndex{idx, table})
			}
		}
	}
	if len(existing) > 0 {
		matches, err := s.compareIndexes(ctx, tx, existing)
		if err != nil {
			return err
		}
		for _, item := range existing {
			if matches[item.index.name] {
				continue
			}
			drops.Queue("DROP INDEX " + s.qualifiedTable(item.index.name))
			indexes.Queue(item.index.ddl(item.table, item.index.name))
		}
	}
	// pgx may prepare every statement in a batch before executing its first
	// statement. Complete each DDL dependency level before sending the next.
	for _, b := range []*pgx.Batch{&tables, &drops, &indexes} {
		if b.Len() > 0 {
			if err := tx.SendBatch(ctx, b).Close(); err != nil {
				return err
			}
		}
	}
	if len(legacyDrops) > 0 {
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE name = ANY($1::text[])`, s.qualifiedTable("_kanri_schema_objects")), legacyDrops); err != nil {
			return err
		}
	}
	changed := false
	for i, n := range names {
		if objects[n].signature != sigs[i] || !objects[n].valid {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	stmt := fmt.Sprintf(`INSERT INTO %s AS m (name,fingerprint,object_oid)
		SELECT v.name,v.sig,c.oid FROM unnest($1::text[], $2::text[]) v(name,sig)
		JOIN pg_class c ON c.relname=v.name AND c.relnamespace=(SELECT oid FROM pg_namespace WHERE nspname=$3)
		ON CONFLICT(name) DO UPDATE SET fingerprint=EXCLUDED.fingerprint, object_oid=EXCLUDED.object_oid
		WHERE (m.fingerprint,m.object_oid) IS DISTINCT FROM (EXCLUDED.fingerprint,EXCLUDED.object_oid)`, s.qualifiedTable("_kanri_schema_objects"))
	_, err = tx.Exec(ctx, stmt, names, sigs, s.schema)
	return err
}

func declaredTTL(cols []preparedCollection) (collections, owners, names, fields []string, durations []int64) {
	for _, col := range cols {
		collections = append(collections, col.name)
		for _, r := range col.rules {
			owners = append(owners, r.collection)
			names = append(names, r.indexName)
			fields = append(fields, r.field)
			durations = append(durations, int64(r.expireAfter))
		}
	}
	return collections, owners, names, fields, durations
}

func (s *Store) reconcileTTL(ctx context.Context, tx pgx.Tx, cols []preparedCollection) error {
	collections, owners, names, fields, durations := declaredTTL(cols)
	table := s.qualifiedTable("_kanri_ttl_specs")
	stmt := fmt.Sprintf(`WITH wanted(collection,index_name,field,expire_after_ns) AS
		(SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::bigint[])),
		pruned AS (DELETE FROM %[1]s m WHERE m.collection=ANY($5::text[]) AND NOT EXISTS
			(SELECT 1 FROM wanted w WHERE (w.collection,w.index_name)=(m.collection,m.index_name)))
		INSERT INTO %[1]s AS m SELECT * FROM wanted
		ON CONFLICT(collection,index_name) DO UPDATE SET field=EXCLUDED.field,expire_after_ns=EXCLUDED.expire_after_ns
		WHERE (m.field,m.expire_after_ns) IS DISTINCT FROM (EXCLUDED.field,EXCLUDED.expire_after_ns)`, table)
	_, err := tx.Exec(ctx, stmt, owners, names, fields, durations, collections)
	return err
}

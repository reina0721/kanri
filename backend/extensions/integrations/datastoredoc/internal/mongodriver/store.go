package mongodriver

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const DriverName = "mongodb"

type Factory struct{}

func NewFactory() *Factory { return &Factory{} }

func (f *Factory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:       DriverName,
		SlotID:       "datastore:doc",
		Kind:         storage.KindDatastore,
		DisplayName:  "MongoDB",
		Description:  "MongoDB replica-set datastore with native BSON documents, partial unique indexes, native TTL indexes, and snapshot transactions.",
		SecretFields: []string{"password", "tlsKeyBase64"},
		Fields: []storage.DriverFieldSpec{
			{Key: "uri", Type: "string", Required: true, Placeholder: "mongodb://127.0.0.1:27017/?replicaSet=kanri-rs"},
			{Key: "database", Type: "string", Required: true, Default: "kanri", Placeholder: "kanri"},
			{Key: "username", Type: "string", Placeholder: "Optional username"},
			{Key: "password", Type: "secret", Sensitive: true, Placeholder: "Optional password"},
			{Key: "maxPoolSize", Type: "int", Default: 100, Placeholder: "100"},
			{Key: "minPoolSize", Type: "int", Default: 4, Placeholder: "4"},
			{Key: "tlsCaBase64", Type: "multiline", Placeholder: "Optional base64 PEM CA"},
			{Key: "tlsCertBase64", Type: "multiline", Placeholder: "Optional base64 PEM client cert"},
			{Key: "tlsKeyBase64", Type: "secret", Sensitive: true, Placeholder: "Optional base64 PEM client key"},
		},
	}
}

func (f *Factory) Probe(ctx context.Context, spec storage.StoreSpec, _ storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	opts, dbName, err := buildClientOptions(spec, true)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "mongodb.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "mongodb.open_failed", Message: fmt.Sprintf("connect mongodb: %v", err), LatencyMs: time.Since(start).Milliseconds()}
	}
	defer func() {
		discCtx, discCancel := context.WithTimeout(context.Background(), 2*time.Second)
		// Probe client is ephemeral; disconnect error after result capture does not affect probe state.
		_ = client.Disconnect(discCtx)
		discCancel()
	}()
	pingStart := time.Now()
	var buildInfo struct {
		Version string `bson:"version"`
	}
	if err := client.Database("admin").RunCommand(probeCtx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&buildInfo); err != nil {
		// Least-privilege users may lack admin.buildInfo permission; fall back to Primary ping (matching Open).
		if pingErr := client.Ping(probeCtx, readpref.Primary()); pingErr != nil {
			return storage.ProbeResult{OK: false, Code: "mongodb.ping_failed", Message: pingErr.Error(), LatencyMs: time.Since(pingStart).Milliseconds()}
		}
	} else if pingErr := client.Ping(probeCtx, readpref.Primary()); pingErr != nil {
		// Confirm a writable Primary is elected even when SecondaryPreferred served buildInfo.
		return storage.ProbeResult{OK: false, Code: "mongodb.ping_failed", Message: pingErr.Error(), LatencyMs: time.Since(pingStart).Milliseconds()}
	}
	ver := "mongodb"
	if buildInfo.Version != "" {
		ver = "mongodb-" + buildInfo.Version
	}
	return storage.ProbeResult{
		OK:            true,
		Code:          "mongodb.ok",
		Message:       "MongoDB store reachable",
		LatencyMs:     time.Since(pingStart).Milliseconds(),
		EngineVersion: ver,
		Details: map[string]any{
			"database":           dbName,
			"nativeTransactions": true,
			"nativeTtl":          true,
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

type Store struct {
	id            string
	dbName        string
	client        *mongo.Client
	db            *mongo.Database
	engineVersion string

	mu     sync.RWMutex
	closed bool
}

func buildClientOptions(spec storage.StoreSpec, probeOnly bool) (*options.ClientOptions, string, error) {
	uri, _ := spec.Config["uri"].(string)
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return nil, "", errors.New("mongodb store requires non-empty 'uri'")
	}
	dbName, _ := spec.Config["database"].(string)
	dbName = strings.TrimSpace(dbName)
	if dbName == "" {
		dbName = "kanri"
	}

	opts := options.Client().ApplyURI(uri)
	if opts.ReadPreference == nil {
		opts.SetReadPreference(readpref.SecondaryPreferred())
	}

	if probeOnly {
		opts.SetMinPoolSize(0).SetMaxPoolSize(2).SetMaxConnecting(2)
	} else {
		if opts.MaxConnIdleTime == nil {
			opts.SetMaxConnIdleTime(10 * time.Minute)
		}
		if opts.MaxConnecting == nil {
			opts.SetMaxConnecting(8)
		}
		maxPool := 100
		if _, hasMax := spec.Config["maxPoolSize"]; hasMax {
			if parsed := readInt(spec.Config["maxPoolSize"]); parsed > 0 {
				maxPool = parsed
			}
			opts.SetMaxPoolSize(uint64(maxPool))
		} else if opts.MaxPoolSize == nil {
			opts.SetMaxPoolSize(uint64(maxPool))
		} else {
			maxPool = int(*opts.MaxPoolSize)
		}
		if _, hasMin := spec.Config["minPoolSize"]; hasMin {
			minPool := readInt(spec.Config["minPoolSize"])
			if minPool < 0 {
				minPool = 0
			}
			if minPool > maxPool {
				minPool = maxPool
			}
			opts.SetMinPoolSize(uint64(minPool))
		} else if opts.MinPoolSize == nil {
			opts.SetMinPoolSize(uint64(min(4, maxPool)))
		}
	}
	if err := applyCredentialOverrides(opts, spec.Config); err != nil {
		return nil, "", err
	}
	if tlsCfg, err := buildTLSConfig(spec.Config); err != nil {
		return nil, "", err
	} else if tlsCfg != nil {
		opts.SetTLSConfig(tlsCfg)
	}
	return opts, dbName, nil
}

func Open(ctx context.Context, id string, spec storage.StoreSpec) (*Store, error) {
	opts, dbName, err := buildClientOptions(spec, false)
	if err != nil {
		return nil, err
	}

	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("connect mongodb: %w", err)
	}
	var buildInfo struct {
		Version string `bson:"version"`
	}
	ver := "mongodb"
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&buildInfo); err != nil {
		if pingErr := client.Ping(ctx, readpref.Primary()); pingErr != nil {
			// Best-effort client cleanup on open failure; primary ping error is returned.
			_ = client.Disconnect(context.Background())
			return nil, fmt.Errorf("ping mongodb primary: %w", pingErr)
		}
	} else if buildInfo.Version != "" {
		ver = "mongodb-" + buildInfo.Version
	}
	return &Store{
		id:            id,
		dbName:        dbName,
		client:        client,
		db:            client.Database(dbName),
		engineVersion: ver,
	}, nil
}

func buildTLSConfig(cfg map[string]any) (*tls.Config, error) {
	caB64, _ := cfg["tlsCaBase64"].(string)
	certB64, _ := cfg["tlsCertBase64"].(string)
	keyB64, _ := cfg["tlsKeyBase64"].(string)
	caB64, certB64, keyB64 = strings.TrimSpace(caB64), strings.TrimSpace(certB64), strings.TrimSpace(keyB64)
	if caB64 == "" && certB64 == "" && keyB64 == "" {
		return nil, nil
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caB64 != "" {
		pemBytes, err := base64.StdEncoding.DecodeString(caB64)
		if err != nil {
			return nil, fmt.Errorf("decode mongodb tlsCaBase64: %w", err)
		}
		cp := x509.NewCertPool()
		if !cp.AppendCertsFromPEM(pemBytes) {
			return nil, errors.New("invalid mongodb CA PEM")
		}
		tlsCfg.RootCAs = cp
	}
	if certB64 != "" || keyB64 != "" {
		if certB64 == "" || keyB64 == "" {
			return nil, errors.New("mongodb tlsCertBase64 and tlsKeyBase64 must be provided together")
		}
		certPEM, err := base64.StdEncoding.DecodeString(certB64)
		if err != nil {
			return nil, fmt.Errorf("decode mongodb tlsCertBase64: %w", err)
		}
		keyPEM, err := base64.StdEncoding.DecodeString(keyB64)
		if err != nil {
			return nil, fmt.Errorf("decode mongodb tlsKeyBase64: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("load mongodb client cert/key: %w", err)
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
		NativeTTL:            true,
		ManagedTTLSweeper:    false,
		ReadWriteConcurrency: "replica_set_snapshot",
	}
}

func (s *Store) Ping(ctx context.Context) error {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}
	return s.client.Ping(ctx, readpref.Primary())
}

func (s *Store) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.client.Disconnect(ctx)
}

func (s *Store) InTx(ctx context.Context) bool {
	sess := mongo.SessionFromContext(ctx)
	return sess != nil && sess.TransactionRunning() && sess.Client() == s.client
}

func (s *Store) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.InTx(ctx) {
		return fn(ctx)
	}
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}
	sess, err := s.client.StartSession()
	if err != nil {
		return err
	}
	defer sess.EndSession(ctx)
	txOpts := options.Transaction().
		SetReadConcern(readconcern.Snapshot()).
		SetReadPreference(readpref.Primary()).
		SetWriteConcern(writeconcern.Majority())
	scopedCtx, scope := datastore.BeginCommitScope(ctx)
	_, err = sess.WithTransaction(scopedCtx, func(txCtx context.Context) (any, error) {
		scope.Reset()
		return nil, fn(txCtx)
	}, txOpts)
	if err != nil {
		var cmdErr mongo.CommandError
		if errors.As(err, &cmdErr) && cmdErr.HasErrorLabel("UnknownTransactionCommitResult") {
			return fmt.Errorf("%w: %v", datastore.ErrCommitUnconfirmed, err)
		}
		return mapMongoErr(err)
	}
	scope.Commit()
	return nil
}

func (s *Store) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	col := s.db.Collection(spec.Collection)
	models := make([]mongo.IndexModel, 0, len(spec.Indexes))
	for _, idx := range spec.Indexes {
		if idx.Name == "" || len(idx.Keys) == 0 {
			continue
		}
		keys := make(bson.D, 0, len(idx.Keys))
		for _, k := range idx.Keys {
			dir := int32(1)
			if k.Desc {
				dir = -1
			}
			keys = append(keys, bson.E{Key: k.Field, Value: dir})
		}
		iopts := options.Index().SetName(idx.Name)
		if idx.Unique {
			iopts.SetUnique(true)
		}
		if !idx.PartialFilter.IsEmpty() {
			pf, err := translateMongoFilter(idx.PartialFilter)
			if err != nil {
				return fmt.Errorf("partial filter %q: %w", idx.Name, err)
			}
			iopts.SetPartialFilterExpression(pf)
		}
		if idx.TTL {
			secs := int32(idx.ExpireAfter / time.Second)
			iopts.SetExpireAfterSeconds(secs)
		}
		models = append(models, mongo.IndexModel{Keys: keys, Options: iopts})
	}
	if len(models) == 0 {
		return nil
	}
	_, err := col.Indexes().CreateMany(ctx, models)
	return err
}

func (s *Store) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	col := s.db.Collection(spec.Collection)
	rep := datastore.SchemaReport{Collection: spec.Collection, OK: true}
	cur, err := col.Indexes().List(ctx)
	if err != nil {
		return rep, err
	}
	defer func() {
		// Cursor close does not affect already-collected index metadata.
		_ = cur.Close(ctx)
	}()
	present := map[string]bson.M{}
	for cur.Next(ctx) {
		var row bson.M
		if err := cur.Decode(&row); err != nil {
			return rep, err
		}
		if name, ok := row["name"].(string); ok {
			present[name] = row
		}
	}
	for _, idx := range spec.Indexes {
		row, ok := present[idx.Name]
		if !ok {
			rep.OK = false
			rep.Missing = append(rep.Missing, idx.Name)
			continue
		}
		gotUnique, _ := row["unique"].(bool)
		if idx.Unique && !gotUnique {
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
	existing := map[string]bool{}
	colNames, err := s.db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	for _, n := range colNames {
		existing[n] = true
	}
	out := make([]datastore.CollectionStat, len(names))
	if s.InTx(ctx) || mongo.SessionFromContext(ctx) != nil {
		for i, name := range names {
			if !existing[name] {
				out[i] = datastore.CollectionStat{Name: name, Exists: false, EstimatedCount: 0}
				continue
			}
			cnt, cErr := s.db.Collection(name).EstimatedDocumentCount(ctx)
			if cErr != nil {
				return nil, cErr
			}
			out[i] = datastore.CollectionStat{Name: name, Exists: true, EstimatedCount: cnt}
		}
		return out, nil
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	sem := make(chan struct{}, 8)
	for i, name := range names {
		if !existing[name] {
			out[i] = datastore.CollectionStat{Name: name, Exists: false, EstimatedCount: 0}
			continue
		}
		wg.Add(1)
		go func(idx int, colName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cnt, cErr := s.db.Collection(colName).EstimatedDocumentCount(ctx)
			if cErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = cErr
				}
				mu.Unlock()
				return
			}
			out[idx] = datastore.CollectionStat{Name: colName, Exists: true, EstimatedCount: cnt}
		}(i, name)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (s *Store) Collection(name string) datastore.Collection {
	return &mongoCollection{store: s, name: name}
}

type mongoCollection struct {
	store *Store
	name  string
}

func (c *mongoCollection) col(primary bool) *mongo.Collection {
	if primary {
		return c.store.db.Collection(c.name, options.Collection().SetReadPreference(readpref.Primary()))
	}
	return c.store.db.Collection(c.name)
}

func (c *mongoCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var o datastore.FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return false, err
	}
	fo := options.FindOne()
	if len(o.Sort) > 0 {
		fo.SetSort(translateMongoSort(o.Sort))
	}
	if len(o.Projection) > 0 {
		fo.SetProjection(translateMongoProjection(o.Projection))
	}
	var raw bson.M
	err = c.col(o.PrimaryRead).FindOne(ctx, mf, fo).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, mapMongoErr(err)
	}
	if out != nil {
		if err := datastore.DecodeDocument(bsonToGoMap(raw), out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *mongoCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return nil, err
	}
	fo := options.Find()
	if len(o.Sort) > 0 {
		fo.SetSort(translateMongoSort(o.Sort))
	}
	if o.Skip > 0 {
		fo.SetSkip(o.Skip)
	}
	if o.Limit > 0 {
		fo.SetLimit(o.Limit)
	}
	if len(o.Projection) > 0 {
		fo.SetProjection(translateMongoProjection(o.Projection))
	}
	cur, err := c.col(o.PrimaryRead).Find(ctx, mf, fo)
	if err != nil {
		return nil, mapMongoErr(err)
	}
	return &mongoCursor{cur: cur}, nil
}

func (c *mongoCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	return c.countWithPref(ctx, filter, c.store.InTx(ctx))
}

func (c *mongoCollection) countWithPref(ctx context.Context, filter datastore.Filter, primary bool) (int64, error) {
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	n, err := c.col(primary).CountDocuments(ctx, mf)
	return n, mapMongoErr(err)
}

func (c *mongoCollection) Insert(ctx context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	if id, ok := datastore.ExtractID(m); !ok {
		m["_id"] = randomID()
	} else {
		m["_id"] = id
	}
	_, err = c.col(true).InsertOne(ctx, m)
	return mapMongoErr(err)
}

func (c *mongoCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	ro := options.Replace().SetUpsert(o.Upsert)
	res, err := c.col(true).ReplaceOne(ctx, mf, m, ro)
	if err != nil {
		return 0, mapMongoErr(err)
	}
	if res.MatchedCount > 0 {
		return res.MatchedCount, nil
	}
	if res.UpsertedCount > 0 {
		return res.UpsertedCount, nil
	}
	return 0, nil
}

func (c *mongoCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	mu, err := translateMongoUpdate(update)
	if err != nil {
		return 0, err
	}
	uo := options.UpdateOne().SetUpsert(o.Upsert)
	res, err := c.col(true).UpdateOne(ctx, mf, mu, uo)
	if err != nil {
		return 0, mapMongoErr(err)
	}
	if res.MatchedCount > 0 {
		return res.MatchedCount, nil
	}
	return res.UpsertedCount, nil
}

func (c *mongoCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	mu, err := translateMongoUpdate(update)
	if err != nil {
		return 0, err
	}
	res, err := c.col(true).UpdateMany(ctx, mf, mu)
	if err != nil {
		return 0, mapMongoErr(err)
	}
	return res.MatchedCount, nil
}

func (c *mongoCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return false, err
	}
	mu, err := translateMongoUpdate(update)
	if err != nil {
		return false, err
	}
	ret := options.After
	if !o.ReturnAfter {
		ret = options.Before
	}
	fo := options.FindOneAndUpdate().SetUpsert(o.Upsert).SetReturnDocument(ret)
	if len(o.Sort) > 0 {
		fo.SetSort(translateMongoSort(o.Sort))
	}
	var raw bson.M
	err = c.col(true).FindOneAndUpdate(ctx, mf, mu, fo).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, mapMongoErr(err)
	}
	if out != nil {
		if err := datastore.DecodeDocument(bsonToGoMap(raw), out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *mongoCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	res, err := c.col(true).DeleteOne(ctx, mf)
	if err != nil {
		return 0, mapMongoErr(err)
	}
	return res.DeletedCount, nil
}

func (c *mongoCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return 0, err
	}
	res, err := c.col(true).DeleteMany(ctx, mf)
	if err != nil {
		return 0, mapMongoErr(err)
	}
	return res.DeletedCount, nil
}

func (c *mongoCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	mf, err := translateMongoFilter(filter)
	if err != nil {
		return err
	}
	// Trigger MongoDB document-level write conflict detection cleanly inside the driver.
	_, err = c.col(true).UpdateMany(ctx, mf, bson.D{{Key: "$inc", Value: bson.D{{Key: "_kanriTxLock", Value: int64(1)}}}})
	return mapMongoErr(err)
}

func translateMongoFilter(f datastore.Filter) (bson.D, error) {
	switch f.Op {
	case "", datastore.OpAll:
		return bson.D{}, nil
	case datastore.OpAnd:
		arr := make(bson.A, 0, len(f.Children))
		for _, c := range f.Children {
			sub, err := translateMongoFilter(c)
			if err != nil {
				return nil, err
			}
			arr = append(arr, sub)
		}
		return bson.D{{Key: "$and", Value: arr}}, nil
	case datastore.OpOr:
		arr := make(bson.A, 0, len(f.Children))
		for _, c := range f.Children {
			sub, err := translateMongoFilter(c)
			if err != nil {
				return nil, err
			}
			arr = append(arr, sub)
		}
		return bson.D{{Key: "$or", Value: arr}}, nil
	case datastore.OpNot:
		if len(f.Children) != 1 {
			return nil, fmt.Errorf("%w: not expects 1 child", datastore.ErrInvalidQuery)
		}
		sub, err := translateMongoFilter(f.Children[0])
		if err != nil {
			return nil, err
		}
		return bson.D{{Key: "$nor", Value: bson.A{sub}}}, nil
	}
	if err := datastore.ValidateFieldPath(f.Field); err != nil {
		return nil, err
	}
	switch f.Op {
	case datastore.OpEq:
		return bson.D{{Key: f.Field, Value: f.Value}}, nil
	case datastore.OpNe:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$ne", Value: f.Value}}}}, nil
	case datastore.OpGt:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$gt", Value: f.Value}}}}, nil
	case datastore.OpGte:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$gte", Value: f.Value}}}}, nil
	case datastore.OpLt:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$lt", Value: f.Value}}}}, nil
	case datastore.OpLte:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$lte", Value: f.Value}}}}, nil
	case datastore.OpIn:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$in", Value: f.Values}}}}, nil
	case datastore.OpNin:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$nin", Value: f.Values}}}}, nil
	case datastore.OpExists:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$exists", Value: f.Value}}}}, nil
	case datastore.OpType:
		typ, _ := f.Value.(datastore.ValueType)
		mt := string(typ)
		if typ == datastore.ValueNumber {
			mt = "number"
		}
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$type", Value: mt}}}}, nil
	case datastore.OpContainsFold:
		sub, _ := f.Value.(string)
		return bson.D{{Key: f.Field, Value: bson.Regex{Pattern: regexp.QuoteMeta(sub), Options: "i"}}}, nil
	case datastore.OpPrefixFold:
		pre, _ := f.Value.(string)
		return bson.D{{Key: f.Field, Value: bson.Regex{Pattern: "^" + regexp.QuoteMeta(pre), Options: "i"}}}, nil
	case datastore.OpArrayContains:
		return bson.D{{Key: f.Field, Value: f.Value}}, nil
	case datastore.OpArrayContainsAny:
		return bson.D{{Key: f.Field, Value: bson.D{{Key: "$in", Value: f.Values}}}}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported filter op %q", datastore.ErrInvalidQuery, f.Op)
	}
}

func translateMongoUpdate(u datastore.Update) (bson.D, error) {
	sets := bson.D{}
	unsets := bson.D{}
	incs := bson.D{}
	setOnInserts := bson.D{}
	addToSets := bson.D{}
	pulls := bson.D{}

	for _, op := range u.Ops {
		if err := datastore.ValidateFieldPath(op.Field); err != nil {
			return nil, err
		}
		switch op.Op {
		case datastore.UpdSet:
			sets = append(sets, bson.E{Key: op.Field, Value: op.Value})
		case datastore.UpdUnset:
			unsets = append(unsets, bson.E{Key: op.Field, Value: ""})
		case datastore.UpdInc:
			incs = append(incs, bson.E{Key: op.Field, Value: op.Value})
		case datastore.UpdSetOnInsert:
			setOnInserts = append(setOnInserts, bson.E{Key: op.Field, Value: op.Value})
		case datastore.UpdAddToSet:
			addToSets = append(addToSets, bson.E{Key: op.Field, Value: op.Value})
		case datastore.UpdPull:
			pulls = append(pulls, bson.E{Key: op.Field, Value: op.Value})
		default:
			return nil, fmt.Errorf("%w: unsupported update op %q", datastore.ErrInvalidQuery, op.Op)
		}
	}
	out := bson.D{}
	if len(sets) > 0 {
		out = append(out, bson.E{Key: "$set", Value: sets})
	}
	if len(unsets) > 0 {
		out = append(out, bson.E{Key: "$unset", Value: unsets})
	}
	if len(incs) > 0 {
		out = append(out, bson.E{Key: "$inc", Value: incs})
	}
	if len(setOnInserts) > 0 {
		out = append(out, bson.E{Key: "$setOnInsert", Value: setOnInserts})
	}
	if len(addToSets) > 0 {
		out = append(out, bson.E{Key: "$addToSet", Value: addToSets})
	}
	if len(pulls) > 0 {
		out = append(out, bson.E{Key: "$pull", Value: pulls})
	}
	return out, nil
}

func translateMongoSort(keys []datastore.SortKey) bson.D {
	out := make(bson.D, 0, len(keys))
	for _, k := range keys {
		dir := int32(1)
		if k.Desc {
			dir = -1
		}
		out = append(out, bson.E{Key: k.Field, Value: dir})
	}
	return out
}

func bsonToGoMap(m bson.M) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == "_kanriTxLock" {
			continue
		}
		out[k] = bsonToGoVal(v)
	}
	return out
}

func bsonToGoVal(v any) any {
	switch x := v.(type) {
	case bson.DateTime:
		return x.Time().UTC()
	case bson.M:
		return bsonToGoMap(x)
	case bson.D:
		out := make(map[string]any, len(x))
		for _, e := range x {
			if e.Key == "_kanriTxLock" {
				continue
			}
			out[e.Key] = bsonToGoVal(e.Value)
		}
		return out
	case bson.A:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = bsonToGoVal(elem)
		}
		return out
	case bson.ObjectID:
		return x.Hex()
	case int32:
		return int64(x)
	default:
		return v
	}
}

func mapMongoErr(err error) error {
	if err == nil {
		return nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("%w: %v", datastore.ErrDuplicateKey, err)
	}
	return err
}

func applyCredentialOverrides(opts *options.ClientOptions, config map[string]any) error {
	user, _ := config["username"].(string)
	password, _ := config["password"].(string)
	user = strings.TrimSpace(user)
	if user == "" && password == "" {
		return nil
	}
	if user == "" || password == "" {
		return errors.New("mongodb username and password must be provided together")
	}
	credential := options.Credential{AuthSource: "admin"}
	if opts.Auth != nil {
		credential.AuthMechanism = opts.Auth.AuthMechanism
		credential.AuthMechanismProperties = opts.Auth.AuthMechanismProperties
	}
	if _, query, ok := strings.Cut(opts.GetURI(), "?"); ok {
		// ApplyURI omits Credential when authSource is the only authentication option.
		for _, option := range strings.FieldsFunc(query, func(r rune) bool { return r == ';' || r == '&' }) {
			rawKey, rawValue, _ := strings.Cut(option, "=")
			key, _ := url.QueryUnescape(rawKey) // GetURI returns the successfully parsed URI.
			if strings.EqualFold(key, "authSource") {
				credential.AuthSource, _ = url.QueryUnescape(rawValue)
			}
		}
	}
	credential.Username, credential.Password, credential.PasswordSet = user, password, true
	opts.SetAuth(credential)
	return nil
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

type mongoCursor struct {
	cur *mongo.Cursor
}

func (c *mongoCursor) Next(ctx context.Context) bool { return c.cur.Next(ctx) }
func (c *mongoCursor) Decode(out any) error {
	var raw bson.M
	if err := c.cur.Decode(&raw); err != nil {
		return err
	}
	return datastore.DecodeDocument(bsonToGoMap(raw), out)
}
func (c *mongoCursor) Err() error                      { return c.cur.Err() }
func (c *mongoCursor) Close(ctx context.Context) error { return c.cur.Close(ctx) }

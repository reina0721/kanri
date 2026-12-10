package datastore

import (
	"context"
	"time"
)

// Capabilities describes native engine features for diagnostics and admin inspection.
type Capabilities struct {
	Driver               string `json:"driver"`
	EngineVersion        string `json:"engineVersion,omitempty"`
	NativeTransactions   bool   `json:"nativeTransactions"`
	NativePartialUnique  bool   `json:"nativePartialUnique"`
	NativeTTL            bool   `json:"nativeTtl"`
	ManagedTTLSweeper    bool   `json:"managedTtlSweeper"`
	ReadWriteConcurrency string `json:"readWriteConcurrency,omitempty"`
}

// IndexKey specifies one ordered key in an IndexSpec.
// KeyType is optional; when set (ValueNumber or ValueBool), SQL JSONB drivers
// build typed expression indexes matching numeric/boolean filter casts.
type IndexKey struct {
	Field   string    `json:"field"`
	Desc    bool      `json:"desc,omitempty"`
	KeyType ValueType `json:"keyType,omitempty"`
}

// IndexSpec declares an engine-agnostic index on a logical collection.
type IndexSpec struct {
	Name          string        `json:"name"`
	Keys          []IndexKey    `json:"keys"`
	Unique        bool          `json:"unique,omitempty"`
	PartialFilter Filter        `json:"-"`
	TTL           bool          `json:"ttl,omitempty"`
	ExpireAfter   time.Duration `json:"expireAfter,omitempty"`
	Multikey      bool          `json:"multikey,omitempty"`
}

// SchemaSpec declares a logical collection and all indexes owned by a domain.
type SchemaSpec struct {
	Collection string      `json:"collection"`
	Indexes    []IndexSpec `json:"indexes,omitempty"`
}

// SchemaReport summarizes index conformance during maintenance inspection.
type SchemaReport struct {
	Collection string   `json:"collection"`
	OK         bool     `json:"ok"`
	Missing    []string `json:"missing,omitempty"`
	Drifted    []string `json:"drifted,omitempty"`
}

// CollectionStat summarizes collection existence and approximate document count.
type CollectionStat struct {
	Name           string `json:"name"`
	Exists         bool   `json:"exists"`
	EstimatedCount int64  `json:"estimatedCount"`
}

// FindOptions configures Collection.Find.
type FindOptions struct {
	Sort        []SortKey
	Skip        int64
	Limit       int64
	PrimaryRead bool
	Projection  []string
}

type FindOption func(*FindOptions)

func WithSort(keys ...SortKey) FindOption   { return func(o *FindOptions) { o.Sort = append(o.Sort, keys...) } }
func WithSkip(skip int64) FindOption        { return func(o *FindOptions) { o.Skip = skip } }
func WithLimit(limit int64) FindOption      { return func(o *FindOptions) { o.Limit = limit } }
func WithPrimaryRead() FindOption           { return func(o *FindOptions) { o.PrimaryRead = true } }
func WithProjection(fields ...string) FindOption {
	return func(o *FindOptions) { o.Projection = append(o.Projection, fields...) }
}

// FindOneOptions configures Collection.FindOne.
type FindOneOptions struct {
	Sort        []SortKey
	PrimaryRead bool
	Projection  []string
}

type FindOneOption func(*FindOneOptions)

func WithOneSort(keys ...SortKey) FindOneOption {
	return func(o *FindOneOptions) { o.Sort = append(o.Sort, keys...) }
}
func WithOnePrimaryRead() FindOneOption { return func(o *FindOneOptions) { o.PrimaryRead = true } }
func WithOneProjection(fields ...string) FindOneOption {
	return func(o *FindOneOptions) { o.Projection = append(o.Projection, fields...) }
}

// WriteOptions configures Replace and UpdateOne.
type WriteOptions struct {
	Upsert bool
}

type WriteOption func(*WriteOptions)

func WithUpsert(v bool) WriteOption { return func(o *WriteOptions) { o.Upsert = v } }

// FindAndUpdateOptions configures Collection.FindOneAndUpdate.
type FindAndUpdateOptions struct {
	Sort        []SortKey
	Upsert      bool
	ReturnAfter bool
}

type FindAndUpdateOption func(*FindAndUpdateOptions)

func WithFAUSort(keys ...SortKey) FindAndUpdateOption {
	return func(o *FindAndUpdateOptions) { o.Sort = append(o.Sort, keys...) }
}
func WithFAUUpsert(v bool) FindAndUpdateOption {
	return func(o *FindAndUpdateOptions) { o.Upsert = v }
}
func WithReturnAfter(v bool) FindAndUpdateOption {
	return func(o *FindAndUpdateOptions) { o.ReturnAfter = v }
}

// Cursor iterates matched documents returned by Collection.Find.
type Cursor interface {
	Next(ctx context.Context) bool
	Decode(out any) error
	Err() error
	Close(ctx context.Context) error
}

// Collection provides engine-agnostic structured record operations.
type Collection interface {
	FindOne(ctx context.Context, filter Filter, out any, opts ...FindOneOption) (bool, error)
	Find(ctx context.Context, filter Filter, opts ...FindOption) (Cursor, error)
	Count(ctx context.Context, filter Filter) (int64, error)
	Insert(ctx context.Context, doc any) error
	Replace(ctx context.Context, filter Filter, doc any, opts ...WriteOption) (int64, error)
	UpdateOne(ctx context.Context, filter Filter, update Update, opts ...WriteOption) (int64, error)
	UpdateMany(ctx context.Context, filter Filter, update Update) (int64, error)
	FindOneAndUpdate(ctx context.Context, filter Filter, update Update, out any, opts ...FindAndUpdateOption) (bool, error)
	DeleteOne(ctx context.Context, filter Filter) (int64, error)
	DeleteMany(ctx context.Context, filter Filter) (int64, error)
	// LockForUpdate acquires an exclusive write lock on matching records inside an active transaction.
	LockForUpdate(ctx context.Context, filter Filter) error
}

// Store represents one physical structured database instance (SQLite / PostgreSQL / MongoDB).
type Store interface {
	ID() string
	Driver() string
	Collection(name string) Collection
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
	InTx(ctx context.Context) bool
	EnsureSchema(ctx context.Context, spec SchemaSpec) error
	InspectSchema(ctx context.Context, spec SchemaSpec) (SchemaReport, error)
	CollectionStats(ctx context.Context, names []string) ([]CollectionStat, error)
	Ping(ctx context.Context) error
	Capabilities() Capabilities
	Close(ctx context.Context) error
}

// Handle lazily resolves the current physical Store bound to a domain/system owner.
// Live topology rebinding swaps the underlying Store atomically without restarting the owner.
type Handle interface {
	OwnerID() string
	StoreID() string
	Store() (Store, error)
	// OnSwitch registers a callback invoked after this owner is live-rebound to a different Store
	// (e.g. to flush domain-local L1 caches).
	OnSwitch(fn func()) (unregister func())
}

// Router resolves per-owner Handles and coordinates co-located vs split-store transactions ("datastore.router@1").
type Router interface {
	For(ownerID string) Handle
	StoreByID(storeID string) (Store, bool)
	SameStore(ownerIDs ...string) bool
	// WithinCoLocatedTx runs fn in a single native ACID transaction when every listed owner
	// resolves to the same physical Store; returns ErrCrossStoreTx if owners span distinct stores.
	WithinCoLocatedTx(ctx context.Context, owners []string, fn func(ctx context.Context) error) error
}

// FindAll executes col.Find and drains all matching records into a typed slice.
func FindAll[T any](ctx context.Context, col Collection, filter Filter, opts ...FindOption) ([]T, error) {
	cur, err := col.Find(ctx, filter, opts...)
	if err != nil {
		return nil, err
	}
	return ReadAll[T](ctx, cur)
}

// ReadAll is a convenience helper that drains a Cursor into a typed slice and always closes it.
func ReadAll[T any](ctx context.Context, cur Cursor) ([]T, error) {
	if cur == nil {
		return nil, nil
	}
	defer func() {
		// Cursor close errors do not invalidate already decoded rows; iteration error is checked via cur.Err().
		_ = cur.Close(ctx)
	}()
	var items []T
	for cur.Next(ctx) {
		var item T
		if decErr := cur.Decode(&item); decErr != nil {
			return nil, decErr
		}
		items = append(items, item)
	}
	if curErr := cur.Err(); curErr != nil {
		return nil, curErr
	}
	return items, nil
}

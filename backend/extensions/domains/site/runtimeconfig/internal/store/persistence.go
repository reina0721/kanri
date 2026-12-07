package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Backend abstracts raw durable persistence so business logic, caching, invalidation,
// and revision rollback can be tested deterministically without an external database.
type Backend interface {
	GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error)
	SaveNamespace(ctx context.Context, rec api.NamespaceRecord, rev api.NamespaceRevision) error
	GetNamespaceRevision(ctx context.Context, namespace string, version int64) (api.NamespaceRevision, bool, error)
	ListNamespaceRevisions(ctx context.Context, namespace string, page, pageSize int) ([]api.NamespaceRevision, int64, error)

	ListFlags(ctx context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error)
	GetFlag(ctx context.Context, key string) (api.FeatureFlag, bool, error)
	InsertFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error
	SaveFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error
	DeleteFlag(ctx context.Context, key string, rev api.FeatureFlagRevision) error
}

type settingDoc struct {
	Namespace      string `bson:"namespace"`
	Version        int64  `bson:"version"`
	RawJSON        string `bson:"rawJson"`
	UpdatedBy      string `bson:"updatedBy,omitempty"`
	ChangeNote     string `bson:"changeNote,omitempty"`
	UpdatedAtMilli int64  `bson:"updatedAt"`
}

type settingRevisionDoc struct {
	Namespace      string `bson:"namespace"`
	Version        int64  `bson:"version"`
	RawJSON        string `bson:"rawJson"`
	ActorAccountID string `bson:"actorAccountId,omitempty"`
	ChangeNote     string `bson:"changeNote,omitempty"`
	Action         string `bson:"action"`
	RestoredFrom   int64  `bson:"restoredFrom,omitempty"`
	CreatedAtMilli int64  `bson:"createdAt"`
}

type flagDoc struct {
	Key            string   `bson:"key"`
	Description    string   `bson:"description,omitempty"`
	Enabled        bool     `bson:"enabled"`
	KillSwitch     bool     `bson:"killSwitch"`
	RolloutPercent int      `bson:"rolloutPercent"`
	AllowRoles     []string `bson:"allowRoles,omitempty"`
	AllowUIDs      []int64  `bson:"allowUids,omitempty"`
	DenyUIDs       []int64  `bson:"denyUids,omitempty"`
	Variant        string   `bson:"variant,omitempty"`
	Version        int64    `bson:"version"`
	UpdatedBy      string   `bson:"updatedBy,omitempty"`
	CreatedAtMilli int64    `bson:"createdAt"`
	UpdatedAtMilli int64    `bson:"updatedAt"`
}

type flagRevisionDoc struct {
	Key            string  `bson:"key"`
	Version        int64   `bson:"version"`
	Snapshot       flagDoc `bson:"snapshot"`
	ActorAccountID string  `bson:"actorAccountId,omitempty"`
	Action         string  `bson:"action"`
	Reason         string  `bson:"reason,omitempty"`
	CreatedAtMilli int64   `bson:"createdAt"`
}

// MongoBackend implements Backend over the host's MongoDB database connection.
type MongoBackend struct {
	conn dbconn.Connection
}

// NewMongoBackend binds MongoBackend to conn.
func NewMongoBackend(conn dbconn.Connection) *MongoBackend {
	return &MongoBackend{conn: conn}
}

func (m *MongoBackend) database() (*mongo.Database, error) {
	if m == nil || m.conn == nil {
		return nil, api.ErrUnavailable
	}
	db := dbconn.Database(m.conn)
	if db == nil {
		return nil, api.ErrUnavailable
	}
	return db, nil
}

func (m *MongoBackend) GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error) {
	db, err := m.database()
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	var doc settingDoc
	err = db.Collection(SettingsCollection).FindOne(ctx, bson.M{"namespace": namespace}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.NamespaceRecord{}, false, nil
	}
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	rec, err := decodeSettingDoc(doc)
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	return rec, true, nil
}

func (m *MongoBackend) SaveNamespace(ctx context.Context, rec api.NamespaceRecord, rev api.NamespaceRevision) error {
	db, err := m.database()
	if err != nil {
		return err
	}
	sDoc := settingDoc{
		Namespace:      rec.Namespace,
		Version:        rec.Version,
		RawJSON:        string(rec.RawJSON),
		UpdatedBy:      rec.UpdatedBy,
		ChangeNote:     rec.ChangeNote,
		UpdatedAtMilli: rec.UpdatedAtMilli,
	}
	if _, err := db.Collection(SettingsCollection).ReplaceOne(
		ctx,
		bson.M{"namespace": rec.Namespace},
		sDoc,
		options.Replace().SetUpsert(true),
	); err != nil {
		return err
	}
	rDoc := settingRevisionDoc{
		Namespace:      rev.Namespace,
		Version:        rev.Version,
		RawJSON:        string(rev.RawJSON),
		ActorAccountID: rev.ActorAccountID,
		ChangeNote:     rev.ChangeNote,
		Action:         rev.Action,
		RestoredFrom:   rev.RestoredFrom,
		CreatedAtMilli: rev.CreatedAtMilli,
	}
	_, err = db.Collection(SettingRevisionsCollection).InsertOne(ctx, rDoc)
	return err
}

func (m *MongoBackend) GetNamespaceRevision(ctx context.Context, namespace string, version int64) (api.NamespaceRevision, bool, error) {
	db, err := m.database()
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	var doc settingRevisionDoc
	err = db.Collection(SettingRevisionsCollection).FindOne(ctx, bson.M{
		"namespace": namespace,
		"version":   version,
	}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.NamespaceRevision{}, false, nil
	}
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	rev, err := decodeSettingRevisionDoc(doc)
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	return rev, true, nil
}

func (m *MongoBackend) ListNamespaceRevisions(ctx context.Context, namespace string, page, pageSize int) ([]api.NamespaceRevision, int64, error) {
	db, err := m.database()
	if err != nil {
		return nil, 0, err
	}
	col := db.Collection(SettingRevisionsCollection)
	filter := bson.M{"namespace": namespace}
	total, err := col.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64(page-1) * int64(pageSize)
	cur, err := col.Find(
		ctx,
		filter,
		options.Find().
			SetSort(bson.D{{Key: "version", Value: -1}}).
			SetSkip(skip).
			SetLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		// Cursor close errors do not invalidate already decoded revision rows.
		_ = cur.Close(ctx)
	}()
	items := make([]api.NamespaceRevision, 0, pageSize)
	for cur.Next(ctx) {
		var doc settingRevisionDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, 0, err
		}
		rev, err := decodeSettingRevisionDoc(doc)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, rev)
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (m *MongoBackend) ListFlags(ctx context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	db, err := m.database()
	if err != nil {
		return nil, 0, err
	}
	col := db.Collection(FlagsCollection)
	total, err := col.CountDocuments(ctx, bson.M{})
	if err != nil {
		return nil, 0, err
	}
	skip := int64(page-1) * int64(pageSize)
	cur, err := col.Find(
		ctx,
		bson.M{},
		options.Find().
			SetSort(bson.D{{Key: "key", Value: 1}}).
			SetSkip(skip).
			SetLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		// Cursor close errors do not invalidate already decoded feature flag rows.
		_ = cur.Close(ctx)
	}()
	items := make([]api.FeatureFlag, 0, pageSize)
	for cur.Next(ctx) {
		var doc flagDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, 0, err
		}
		items = append(items, toAPIFlag(doc))
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (m *MongoBackend) GetFlag(ctx context.Context, key string) (api.FeatureFlag, bool, error) {
	db, err := m.database()
	if err != nil {
		return api.FeatureFlag{}, false, err
	}
	var doc flagDoc
	err = db.Collection(FlagsCollection).FindOne(ctx, bson.M{"key": key}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.FeatureFlag{}, false, nil
	}
	if err != nil {
		return api.FeatureFlag{}, false, err
	}
	return toAPIFlag(doc), true, nil
}

func (m *MongoBackend) InsertFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	db, err := m.database()
	if err != nil {
		return err
	}
	if _, err := db.Collection(FlagsCollection).InsertOne(ctx, toFlagDoc(flag)); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return api.ErrAlreadyExists
		}
		return err
	}
	_, err = db.Collection(FlagRevisionsCollection).InsertOne(ctx, toFlagRevisionDoc(rev))
	return err
}

func (m *MongoBackend) SaveFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	db, err := m.database()
	if err != nil {
		return err
	}
	res, err := db.Collection(FlagsCollection).ReplaceOne(ctx, bson.M{"key": flag.Key}, toFlagDoc(flag))
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return api.ErrNotFound
	}
	_, err = db.Collection(FlagRevisionsCollection).InsertOne(ctx, toFlagRevisionDoc(rev))
	return err
}

func (m *MongoBackend) DeleteFlag(ctx context.Context, key string, rev api.FeatureFlagRevision) error {
	db, err := m.database()
	if err != nil {
		return err
	}
	res, err := db.Collection(FlagsCollection).DeleteOne(ctx, bson.M{"key": key})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return api.ErrNotFound
	}
	_, err = db.Collection(FlagRevisionsCollection).InsertOne(ctx, toFlagRevisionDoc(rev))
	return err
}

func decodeSettingDoc(doc settingDoc) (api.NamespaceRecord, error) {
	vals := map[string]any{}
	raw := []byte(doc.RawJSON)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &vals); err != nil {
			return api.NamespaceRecord{}, err
		}
	}
	return api.NamespaceRecord{
		Namespace:      doc.Namespace,
		Version:        doc.Version,
		Values:         vals,
		RawJSON:        raw,
		UpdatedBy:      doc.UpdatedBy,
		ChangeNote:     doc.ChangeNote,
		UpdatedAtMilli: doc.UpdatedAtMilli,
	}, nil
}

func decodeSettingRevisionDoc(doc settingRevisionDoc) (api.NamespaceRevision, error) {
	vals := map[string]any{}
	raw := []byte(doc.RawJSON)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &vals); err != nil {
			return api.NamespaceRevision{}, err
		}
	}
	return api.NamespaceRevision{
		Namespace:      doc.Namespace,
		Version:        doc.Version,
		Values:         vals,
		RawJSON:        raw,
		ActorAccountID: doc.ActorAccountID,
		ChangeNote:     doc.ChangeNote,
		Action:         doc.Action,
		RestoredFrom:   doc.RestoredFrom,
		CreatedAtMilli: doc.CreatedAtMilli,
	}, nil
}

func toFlagDoc(f api.FeatureFlag) flagDoc {
	return flagDoc{
		Key:            f.Key,
		Description:    f.Description,
		Enabled:        f.Enabled,
		KillSwitch:     f.KillSwitch,
		RolloutPercent: f.RolloutPercent,
		AllowRoles:     f.AllowRoles,
		AllowUIDs:      f.AllowUIDs,
		DenyUIDs:       f.DenyUIDs,
		Variant:        f.Variant,
		Version:        f.Version,
		UpdatedBy:      f.UpdatedBy,
		CreatedAtMilli: f.CreatedAtMilli,
		UpdatedAtMilli: f.UpdatedAtMilli,
	}
}

func toAPIFlag(d flagDoc) api.FeatureFlag {
	return api.FeatureFlag{
		Key:            d.Key,
		Description:    d.Description,
		Enabled:        d.Enabled,
		KillSwitch:     d.KillSwitch,
		RolloutPercent: d.RolloutPercent,
		AllowRoles:     d.AllowRoles,
		AllowUIDs:      d.AllowUIDs,
		DenyUIDs:       d.DenyUIDs,
		Variant:        d.Variant,
		Version:        d.Version,
		UpdatedBy:      d.UpdatedBy,
		CreatedAtMilli: d.CreatedAtMilli,
		UpdatedAtMilli: d.UpdatedAtMilli,
	}
}

func toFlagRevisionDoc(r api.FeatureFlagRevision) flagRevisionDoc {
	return flagRevisionDoc{
		Key:            r.Key,
		Version:        r.Version,
		Snapshot:       toFlagDoc(r.Snapshot),
		ActorAccountID: r.ActorAccountID,
		Action:         r.Action,
		Reason:         r.Reason,
		CreatedAtMilli: r.CreatedAtMilli,
	}
}

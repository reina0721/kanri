package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

// Backend abstracts raw durable persistence so business logic, caching, invalidation,
// and revision rollback remain completely independent of any specific database engine.
type Backend interface {
	GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error)
	GetNamespaces(ctx context.Context, namespaces []string) (api.NamespaceSnapshot, error)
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
	Namespace      string `ds:"namespace"`
	Version        int64  `ds:"version"`
	RawJSON        string `ds:"rawJson"`
	UpdatedBy      string `ds:"updatedBy,omitempty"`
	ChangeNote     string `ds:"changeNote,omitempty"`
	UpdatedAtMilli int64  `ds:"updatedAt"`
}

type settingRevisionDoc struct {
	Namespace      string `ds:"namespace"`
	Version        int64  `ds:"version"`
	RawJSON        string `ds:"rawJson"`
	ActorAccountID string `ds:"actorAccountId,omitempty"`
	ChangeNote     string `ds:"changeNote,omitempty"`
	Action         string `ds:"action"`
	RestoredFrom   int64  `ds:"restoredFrom,omitempty"`
	CreatedAtMilli int64  `ds:"createdAt"`
}

type flagDoc struct {
	Key            string   `ds:"key"`
	Description    string   `ds:"description,omitempty"`
	Enabled        bool     `ds:"enabled"`
	KillSwitch     bool     `ds:"killSwitch"`
	RolloutPercent int      `ds:"rolloutPercent"`
	AllowRoles     []string `ds:"allowRoles,omitempty"`
	DenyRoles      []string `ds:"denyRoles,omitempty"`
	AllowUIDs      []int64  `ds:"allowUids,omitempty"`
	DenyUIDs       []int64  `ds:"denyUids,omitempty"`
	Variant        string   `ds:"variant,omitempty"`
	Version        int64    `ds:"version"`
	UpdatedBy      string   `ds:"updatedBy,omitempty"`
	CreatedAtMilli int64    `ds:"createdAt"`
	UpdatedAtMilli int64    `ds:"updatedAt"`
}

type flagRevisionDoc struct {
	Key            string  `ds:"key"`
	Version        int64   `ds:"version"`
	Snapshot       flagDoc `ds:"snapshot"`
	ActorAccountID string  `ds:"actorAccountId,omitempty"`
	Action         string  `ds:"action"`
	Reason         string  `ds:"reason,omitempty"`
	CreatedAtMilli int64   `ds:"createdAt"`
}

// DatastoreBackend implements Backend over any datastore.Handle (SQLite, PostgreSQL, MongoDB).
type DatastoreBackend struct {
	handle datastore.Handle
	cipher secretport.EnvelopeCipher
}

// NewDatastoreBackend binds DatastoreBackend to handle and an optional envelope cipher for at-rest protection.
func NewDatastoreBackend(handle datastore.Handle, ciphers ...secretport.EnvelopeCipher) *DatastoreBackend {
	var c secretport.EnvelopeCipher
	if len(ciphers) > 0 {
		c = ciphers[0]
	}
	return &DatastoreBackend{handle: handle, cipher: c}
}

func settingAAD(namespace string) []byte {
	return []byte("runtimeconfig:setting:" + namespace)
}

func revisionAAD(namespace string) []byte {
	return []byte("runtimeconfig:revision:" + namespace)
}

func (b *DatastoreBackend) sealRawJSON(aad, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if b.cipher == nil || !b.cipher.Enabled() {
		return string(raw), nil
	}
	return b.cipher.Encrypt(raw, aad)
}

func (b *DatastoreBackend) openRawJSON(aad []byte, stored string) ([]byte, error) {
	if stored == "" {
		return nil, nil
	}
	if !strings.HasPrefix(stored, secretport.EnvelopePrefix) {
		return []byte(stored), nil
	}
	if b.cipher == nil {
		return nil, secretport.ErrCipherDisabled
	}
	return b.cipher.Decrypt(stored, aad)
}

// RotateEnvelopes re-wraps all persisted setting documents and revision snapshots onto the active KEK.
func (b *DatastoreBackend) RotateEnvelopes(ctx context.Context) (secretport.RotationResult, error) {
	res := secretport.RotationResult{Target: "runtimeconfig"}
	if b.cipher == nil || !b.cipher.Enabled() {
		return res, secretport.ErrCipherDisabled
	}
	st, err := b.store()
	if err != nil {
		res.Error = "store_unavailable"
		return res, err
	}
	var firstErr error
	settings, err := datastore.FindAll[settingDoc](ctx, st.Collection(SettingsCollection), datastore.All())
	if err != nil {
		res.Error = "load_failed"
		return res, err
	}
	// rtt-guard:bounded operator-triggered key rotation over small namespace configuration collection
	for _, doc := range settings {
		res.Scanned++
		rewrapped, changed, rerr := b.cipher.Rewrap(doc.RawJSON, settingAAD(doc.Namespace))
		if rerr != nil {
			res.Failed++
			if firstErr == nil {
				firstErr = rerr
				res.Error = "rewrap_failed"
			}
			continue
		}
		if !changed {
			continue
		}
		doc.RawJSON = rewrapped
		filter := datastore.And(datastore.Eq("namespace", doc.Namespace), datastore.Eq("version", doc.Version))
		if _, uerr := st.Collection(SettingsCollection).Replace(ctx, filter, doc); uerr != nil {
			res.Failed++
			if firstErr == nil {
				firstErr = uerr
				res.Error = "persist_failed"
			}
			continue
		}
		res.Rotated++
	}
	revs, err := datastore.FindAll[settingRevisionDoc](ctx, st.Collection(SettingRevisionsCollection), datastore.All())
	if err != nil {
		if firstErr == nil {
			firstErr = err
			res.Error = "load_failed"
		}
		return res, firstErr
	}
	// rtt-guard:bounded operator-triggered key rotation over bounded revision history rows
	for _, doc := range revs {
		res.Scanned++
		rewrapped, changed, rerr := b.cipher.Rewrap(doc.RawJSON, revisionAAD(doc.Namespace))
		if rerr != nil {
			res.Failed++
			if firstErr == nil {
				firstErr = rerr
				res.Error = "rewrap_failed"
			}
			continue
		}
		if !changed {
			continue
		}
		doc.RawJSON = rewrapped
		filter := datastore.And(datastore.Eq("namespace", doc.Namespace), datastore.Eq("version", doc.Version))
		if _, uerr := st.Collection(SettingRevisionsCollection).Replace(ctx, filter, doc); uerr != nil {
			res.Failed++
			if firstErr == nil {
				firstErr = uerr
				res.Error = "persist_failed"
			}
			continue
		}
		res.Rotated++
	}
	return res, firstErr
}

func (b *DatastoreBackend) store() (datastore.Store, error) {
	if b == nil || b.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := b.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (b *DatastoreBackend) GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error) {
	st, err := b.store()
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	var doc settingDoc
	found, err := st.Collection(SettingsCollection).FindOne(ctx, datastore.Eq("namespace", namespace), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	if !found {
		return api.NamespaceRecord{}, false, nil
	}
	rec, err := b.decodeSettingDoc(doc)
	if err != nil {
		return api.NamespaceRecord{}, false, err
	}
	return rec, true, nil
}

func (b *DatastoreBackend) GetNamespaces(ctx context.Context, namespaces []string) (api.NamespaceSnapshot, error) {
	out := make(api.NamespaceSnapshot, len(namespaces))
	if len(namespaces) == 0 {
		return out, nil
	}
	st, err := b.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[settingDoc](ctx, st.Collection(SettingsCollection),
		datastore.In("namespace", namespaces...), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		rec, err := b.decodeSettingDoc(row)
		if err != nil {
			return nil, err
		}
		out[row.Namespace] = rec
	}
	return out, nil
}

func (b *DatastoreBackend) SaveNamespace(ctx context.Context, rec api.NamespaceRecord, rev api.NamespaceRevision) error {
	st, err := b.store()
	if err != nil {
		return err
	}
	sealedSetting, err := b.sealRawJSON(settingAAD(rec.Namespace), rec.RawJSON)
	if err != nil {
		return err
	}
	sealedRev, err := b.sealRawJSON(revisionAAD(rev.Namespace), rev.RawJSON)
	if err != nil {
		return err
	}
	sDoc := settingDoc{
		Namespace:      rec.Namespace,
		Version:        rec.Version,
		RawJSON:        sealedSetting,
		UpdatedBy:      rec.UpdatedBy,
		ChangeNote:     rec.ChangeNote,
		UpdatedAtMilli: rec.UpdatedAtMilli,
	}
	rDoc := settingRevisionDoc{
		Namespace:      rev.Namespace,
		Version:        rev.Version,
		RawJSON:        sealedRev,
		ActorAccountID: rev.ActorAccountID,
		ChangeNote:     rev.ChangeNote,
		Action:         rev.Action,
		RestoredFrom:   rev.RestoredFrom,
		CreatedAtMilli: rev.CreatedAtMilli,
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		settingsCol := st.Collection(SettingsCollection)
		if err := settingsCol.LockForUpdate(txCtx, datastore.Eq("namespace", rec.Namespace)); err != nil {
			return err
		}
		var cur settingDoc
		found, err := settingsCol.FindOne(
			txCtx,
			datastore.Eq("namespace", rec.Namespace),
			&cur,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return err
		}
		if found && cur.Version >= rec.Version {
			sDoc.Version = cur.Version + 1
			rDoc.Version = sDoc.Version
		}
		if _, err := st.Collection(SettingsCollection).Replace(txCtx, datastore.Eq("namespace", rec.Namespace), sDoc, datastore.WithUpsert(true)); err != nil {
			return err
		}
		return st.Collection(SettingRevisionsCollection).Insert(txCtx, rDoc)
	})
}

func (b *DatastoreBackend) GetNamespaceRevision(ctx context.Context, namespace string, version int64) (api.NamespaceRevision, bool, error) {
	st, err := b.store()
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	var doc settingRevisionDoc
	found, err := st.Collection(SettingRevisionsCollection).FindOne(ctx, datastore.And(
		datastore.Eq("namespace", namespace),
		datastore.Eq("version", version),
	), &doc)
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	if !found {
		return api.NamespaceRevision{}, false, nil
	}
	rev, err := b.decodeSettingRevisionDoc(doc)
	if err != nil {
		return api.NamespaceRevision{}, false, err
	}
	return rev, true, nil
}

func (b *DatastoreBackend) ListNamespaceRevisions(ctx context.Context, namespace string, page, pageSize int) ([]api.NamespaceRevision, int64, error) {
	st, err := b.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(SettingRevisionsCollection)
	filter := datastore.Eq("namespace", namespace)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64(page-1) * int64(pageSize)
	docs, err := datastore.FindAll[settingRevisionDoc](ctx, col, filter,
		datastore.WithSort(datastore.Desc("version")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	items := make([]api.NamespaceRevision, 0, len(docs))
	for _, doc := range docs {
		rev, err := b.decodeSettingRevisionDoc(doc)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, rev)
	}
	return items, total, nil
}

func (b *DatastoreBackend) ListFlags(ctx context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	return b.SearchFlags(ctx, "", page, pageSize)
}

func (b *DatastoreBackend) SearchFlags(ctx context.Context, query string, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	st, err := b.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(FlagsCollection)
	filter := datastore.All()
	if q := strings.TrimSpace(query); q != "" {
		filter = datastore.Or(
			datastore.ContainsFold("key", q),
			datastore.ContainsFold("description", q),
		)
	}
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64(page-1) * int64(pageSize)
	docs, err := datastore.FindAll[flagDoc](ctx, col, filter,
		datastore.WithSort(datastore.Asc("key")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	items := make([]api.FeatureFlag, 0, len(docs))
	for _, doc := range docs {
		items = append(items, toAPIFlag(doc))
	}
	return items, total, nil
}

func (b *DatastoreBackend) GetFlag(ctx context.Context, key string) (api.FeatureFlag, bool, error) {
	st, err := b.store()
	if err != nil {
		return api.FeatureFlag{}, false, err
	}
	var doc flagDoc
	found, err := st.Collection(FlagsCollection).FindOne(ctx, datastore.Eq("key", key), &doc)
	if err != nil {
		return api.FeatureFlag{}, false, err
	}
	if !found {
		return api.FeatureFlag{}, false, nil
	}
	return toAPIFlag(doc), true, nil
}

func (b *DatastoreBackend) InsertFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	st, err := b.store()
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(FlagsCollection).Insert(txCtx, toFlagDoc(flag)); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ErrAlreadyExists
			}
			return err
		}
		return st.Collection(FlagRevisionsCollection).Insert(txCtx, toFlagRevisionDoc(rev))
	})
}

func (b *DatastoreBackend) SaveFlag(ctx context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	st, err := b.store()
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		flagsCol := st.Collection(FlagsCollection)
		if err := flagsCol.LockForUpdate(txCtx, datastore.Eq("key", flag.Key)); err != nil {
			return err
		}
		var cur flagDoc
		found, err := flagsCol.FindOne(txCtx, datastore.Eq("key", flag.Key), &cur, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		if cur.Version >= flag.Version {
			flag.Version = cur.Version + 1
			rev.Version = flag.Version
			rev.Snapshot.Version = flag.Version
		}
		matched, err := flagsCol.Replace(txCtx, datastore.Eq("key", flag.Key), toFlagDoc(flag))
		if err != nil {
			return err
		}
		if matched == 0 {
			return api.ErrNotFound
		}
		return st.Collection(FlagRevisionsCollection).Insert(txCtx, toFlagRevisionDoc(rev))
	})
}

func (b *DatastoreBackend) DeleteFlag(ctx context.Context, key string, rev api.FeatureFlagRevision) error {
	st, err := b.store()
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		deleted, err := st.Collection(FlagsCollection).DeleteOne(txCtx, datastore.Eq("key", key))
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrNotFound
		}
		return st.Collection(FlagRevisionsCollection).Insert(txCtx, toFlagRevisionDoc(rev))
	})
}

func (b *DatastoreBackend) decodeSettingDoc(doc settingDoc) (api.NamespaceRecord, error) {
	vals := map[string]any{}
	raw, err := b.openRawJSON(settingAAD(doc.Namespace), doc.RawJSON)
	if err != nil {
		return api.NamespaceRecord{}, err
	}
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

func (b *DatastoreBackend) decodeSettingRevisionDoc(doc settingRevisionDoc) (api.NamespaceRevision, error) {
	vals := map[string]any{}
	raw, err := b.openRawJSON(revisionAAD(doc.Namespace), doc.RawJSON)
	if err != nil {
		return api.NamespaceRevision{}, err
	}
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
		DenyRoles:      f.DenyRoles,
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
		DenyRoles:      d.DenyRoles,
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

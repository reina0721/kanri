package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	SettingsCacheName   = "runtimecfg-settings"
	FlagsCacheName      = "runtimecfg-flags"
	InvalidationChannel = "runtimecfg:invalidate"
	DefaultCacheTTL     = 120 * time.Second
	DefaultMaxEntries   = 512
)

type cachedNamespace struct {
	found   bool
	version int64
	raw     []byte
	record  api.NamespaceRecord
}

type cachedFlag struct {
	found bool
	flag  api.FeatureFlag
}

type invalidationMessage struct {
	Kind string `json:"kind"` // "namespace" or "flag"
	Key  string `json:"key"`
}

// Service provides L1-cached runtimecfg.Reader, deterministic runtimecfg.FlagEvaluator,
// and full revisioned CRUD + cross-node cache invalidation for domains.runtimeconfig.
type Service struct {
	backend       Backend
	settingsCache hotcache.Namespace
	flagsCache    hotcache.Namespace
	broker        realtime.Broker
	clock         clock.Source
}

// Options configures Service construction.
type Options struct {
	Backend  Backend
	HotCache hotcache.Factory
	Broker   realtime.Broker
	Clock    clock.Source
	CacheTTL time.Duration
}

// NewService creates a Service with optional bounded hotcache L1 and cross-node broker invalidation.
func NewService(opts Options) (*Service, error) {
	if opts.Backend == nil {
		return nil, errors.New("runtimeconfig backend is required")
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	svc := &Service{
		backend: opts.Backend,
		broker:  opts.Broker,
		clock:   opts.Clock,
	}
	if opts.HotCache != nil {
		nsCache, err := opts.HotCache.Namespace(hotcache.Spec{
			Name:       SettingsCacheName,
			MaxEntries: DefaultMaxEntries,
			DefaultTTL: ttl,
		})
		if err != nil {
			return nil, err
		}
		flagCache, err := opts.HotCache.Namespace(hotcache.Spec{
			Name:       FlagsCacheName,
			MaxEntries: DefaultMaxEntries,
			DefaultTTL: ttl,
		})
		if err != nil {
			return nil, err
		}
		svc.settingsCache = nsCache
		svc.flagsCache = flagCache
	}
	return svc, nil
}

// Unit attaches optional cross-node broker invalidation subscription to the host lifecycle.
func (s *Service) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if s.broker == nil {
				return nil
			}
			unsub, err := s.SubscribeInvalidations(ctx)
			if err != nil {
				return err
			}
			return res.Defer("runtimecfg-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

// SubscribeInvalidations registers a broker listener that evicts local L1 cache entries on remote edits.
func (s *Service) SubscribeInvalidations(ctx context.Context) (func(), error) {
	if s.broker == nil {
		return func() {}, nil
	}
	return s.broker.Subscribe(ctx, InvalidationChannel, func(_ context.Context, payload []byte) {
		var msg invalidationMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			if s.settingsCache != nil {
				s.settingsCache.Purge()
			}
			if s.flagsCache != nil {
				s.flagsCache.Purge()
			}
			return
		}
		switch msg.Kind {
		case "namespace":
			if s.settingsCache != nil {
				if msg.Key == "" {
					s.settingsCache.Purge()
				} else {
					s.settingsCache.Delete(msg.Key)
				}
			}
		case "flag":
			if s.flagsCache != nil {
				if msg.Key == "" {
					s.flagsCache.Purge()
				} else {
					s.flagsCache.Delete(msg.Key)
				}
			}
		}
	})
}

func (s *Service) nowMillis() int64 {
	return clock.Now(s.clock).UTC().UnixMilli()
}

// PurgeCaches evicts all local L1 settings and flags entries (invoked on live store switch).
func (s *Service) PurgeCaches() {
	if s.settingsCache != nil {
		s.settingsCache.Purge()
	}
	if s.flagsCache != nil {
		s.flagsCache.Purge()
	}
}

func (s *Service) invalidateNamespace(ctx context.Context, namespace string) {
	if s.settingsCache != nil {
		s.settingsCache.Delete(namespace)
	}
	if s.broker != nil {
		if raw, err := json.Marshal(invalidationMessage{Kind: "namespace", Key: namespace}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			// Best-effort cross-node cache invalidation; detached from caller cancellation.
			_ = s.broker.Publish(pubCtx, InvalidationChannel, raw)
			cancel()
		}
	}
}

func (s *Service) invalidateFlag(ctx context.Context, key string) {
	if s.flagsCache != nil {
		s.flagsCache.Delete(key)
	}
	if s.broker != nil {
		if raw, err := json.Marshal(invalidationMessage{Kind: "flag", Key: key}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			// Best-effort cross-node cache invalidation; detached from caller cancellation.
			_ = s.broker.Publish(pubCtx, InvalidationChannel, raw)
			cancel()
		}
	}
}

type uncachedReader struct{ backend Backend }

func (reader uncachedReader) GetRaw(ctx context.Context, namespace string) ([]byte, int64, bool, error) {
	rec, found, err := reader.backend.GetNamespace(ctx, namespace)
	if err != nil {
		return nil, 0, false, err
	}
	if !found {
		return nil, 0, false, nil
	}
	raw := rec.RawJSON
	if len(raw) == 0 {
		raw, err = json.Marshal(rec.Values)
		if err != nil {
			return nil, 0, false, err
		}
	}
	return raw, rec.Version, true, nil
}

// SharePolicy reads cached settings when cross-node invalidation broker is active,
// falling back to primary datastore reads when running without a broker.
func (s *Service) SharePolicy(ctx context.Context) (api.SharePolicy, error) {
	var reader interface {
		GetRaw(context.Context, string) ([]byte, int64, bool, error)
	} = uncachedReader{s.backend}
	if s.broker != nil {
		reader = s
	}
	cfg, _, err := api.LoadSitePortal(ctx, reader)
	if err != nil {
		return api.SharePolicy{}, err
	}
	if cfg.ShareViewTTLMinutes < 1 || cfg.ShareViewTTLMinutes > 1440 {
		return api.SharePolicy{}, api.ErrInvalidInput
	}
	return api.SharePolicy{AllowPublicShares: cfg.AllowPublicShares, AllowShareAttachments: cfg.AllowShareAttachments, ViewTTL: time.Duration(cfg.ShareViewTTLMinutes) * time.Minute}, nil
}

// GetRaw implements runtimecfg.Reader with bounded L1 hotcache caching.
func (s *Service) GetRaw(ctx context.Context, namespace string) ([]byte, int64, bool, error) {
	if !schemas.ValidNamespace(namespace) {
		return nil, 0, false, api.ErrInvalidInput
	}
	entry, err := hotcache.GetOrLoad(ctx, s.settingsCache, namespace, func(loadCtx context.Context) (cachedNamespace, error) {
		rec, found, err := s.backend.GetNamespace(loadCtx, namespace)
		if err != nil {
			return cachedNamespace{}, err
		}
		if !found {
			return cachedNamespace{found: false}, nil
		}
		raw := rec.RawJSON
		if len(raw) == 0 {
			raw, err = json.Marshal(rec.Values)
			if err != nil {
				return cachedNamespace{}, err
			}
			rec.RawJSON = raw
		}
		return cachedNamespace{raw: slices.Clone(raw), version: rec.Version, found: true, record: rec}, nil
	})
	if err != nil {
		return nil, 0, false, err
	}
	if !entry.found {
		return nil, 0, false, nil
	}
	return slices.Clone(entry.raw), entry.version, true, nil
}

// Evaluate implements runtimecfg.FlagEvaluator with bounded L1 hotcache lookup.
func (s *Service) Evaluate(ctx context.Context, key string, subject runtimecfg.FlagSubject) (runtimecfg.FlagResult, error) {
	if !schemas.ValidFlagKey(key) {
		return runtimecfg.FlagResult{Key: key, Enabled: false, Reason: "not_found"}, nil
	}
	entry, err := hotcache.GetOrLoad(ctx, s.flagsCache, key, func(loadCtx context.Context) (cachedFlag, error) {
		flag, found, err := s.backend.GetFlag(loadCtx, key)
		if err != nil {
			return cachedFlag{}, err
		}
		return cachedFlag{found: found, flag: flag}, nil
	})
	if err != nil {
		return runtimecfg.FlagResult{}, err
	}
	if !entry.found {
		return runtimecfg.FlagResult{Key: key, Enabled: false, Reason: "not_found"}, nil
	}
	return EvaluateFlag(entry.flag, subject), nil
}

func (s *Service) GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error) {
	if !schemas.ValidNamespace(namespace) {
		return api.NamespaceRecord{}, false, api.ErrInvalidInput
	}
	return s.backend.GetNamespace(ctx, namespace)
}

func (s *Service) GetNamespaces(ctx context.Context, namespaces []string) (api.NamespaceSnapshot, error) {
	for _, namespace := range namespaces {
		if !schemas.ValidNamespace(namespace) {
			return nil, api.ErrInvalidInput
		}
	}
	if s.settingsCache == nil || hotcache.IsFreshRead(ctx) {
		return s.backend.GetNamespaces(ctx, namespaces)
	}
	out := make(api.NamespaceSnapshot, len(namespaces))
	var missing []string
	for _, ns := range namespaces {
		if v, hit := s.settingsCache.Get(ctx, ns); hit {
			if cached, ok := v.(cachedNamespace); ok {
				if cached.found {
					rec := cached.record
					rec.Values = api.CloneValues(rec.Values)
					rec.RawJSON = slices.Clone(rec.RawJSON)
					out[ns] = rec
				}
				continue
			}
		}
		missing = append(missing, ns)
	}
	if len(missing) == 0 {
		return out, nil
	}
	cacheEpoch := hotcache.Epoch(s.settingsCache)
	loaded, err := s.backend.GetNamespaces(ctx, missing)
	if err != nil {
		return nil, err
	}
	for _, ns := range missing {
		rec, found := loaded[ns]
		if !found {
			hotcache.SetIfEpoch(ctx, s.settingsCache, ns, hotcache.Entry{Value: cachedNamespace{found: false}}, cacheEpoch)
			continue
		}
		raw := rec.RawJSON
		if len(raw) == 0 {
			if encoded, encErr := json.Marshal(rec.Values); encErr == nil {
				raw = encoded
				rec.RawJSON = raw
			}
		}
		stored := rec
		stored.Values = api.CloneValues(rec.Values)
		stored.RawJSON = slices.Clone(raw)
		hotcache.SetIfEpoch(ctx, s.settingsCache, ns, hotcache.Entry{Value: cachedNamespace{found: true, version: rec.Version, raw: slices.Clone(raw), record: stored}}, cacheEpoch)
		out[ns] = rec
	}
	return out, nil
}

func (s *Service) PutNamespace(ctx context.Context, namespace string, values map[string]any, actorAccountID, changeNote string) (api.NamespaceRecord, error) {
	if !schemas.ValidNamespace(namespace) {
		return api.NamespaceRecord{}, api.ErrInvalidInput
	}
	cloned := api.CloneValues(values)
	raw, err := json.Marshal(cloned)
	if err != nil {
		return api.NamespaceRecord{}, api.ErrInvalidInput
	}
	cur, found, err := s.backend.GetNamespace(ctx, namespace)
	if err != nil {
		return api.NamespaceRecord{}, err
	}
	nextVersion := int64(1)
	if found {
		nextVersion = cur.Version + 1
	}
	now := s.nowMillis()
	note := strings.TrimSpace(changeNote)
	rec := api.NamespaceRecord{
		Namespace:      namespace,
		Version:        nextVersion,
		Values:         cloned,
		RawJSON:        raw,
		UpdatedBy:      actorAccountID,
		ChangeNote:     note,
		UpdatedAtMilli: now,
	}
	rev := api.NamespaceRevision{
		Namespace:      namespace,
		Version:        nextVersion,
		Values:         api.CloneValues(cloned),
		RawJSON:        slices.Clone(raw),
		ActorAccountID: actorAccountID,
		ChangeNote:     note,
		Action:         "update",
		CreatedAtMilli: now,
	}
	if err := s.backend.SaveNamespace(ctx, rec, rev); err != nil {
		return api.NamespaceRecord{}, err
	}
	s.invalidateNamespace(ctx, namespace)
	if latest, ok, getErr := s.backend.GetNamespace(ctx, namespace); getErr == nil && ok {
		return latest, nil
	}
	return rec, nil
}

func (s *Service) ListNamespaceRevisions(ctx context.Context, namespace string, page, pageSize int) ([]api.NamespaceRevision, int64, error) {
	if !schemas.ValidNamespace(namespace) {
		return nil, 0, api.ErrInvalidInput
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return s.backend.ListNamespaceRevisions(ctx, namespace, page, pageSize)
}

func (s *Service) RollbackNamespace(ctx context.Context, namespace string, targetVersion int64, actorAccountID, changeNote string) (api.NamespaceRecord, error) {
	if !schemas.ValidNamespace(namespace) || targetVersion < 1 {
		return api.NamespaceRecord{}, api.ErrInvalidInput
	}
	target, found, err := s.backend.GetNamespaceRevision(ctx, namespace, targetVersion)
	if err != nil {
		return api.NamespaceRecord{}, err
	}
	if !found {
		return api.NamespaceRecord{}, api.ErrRevisionNotFound
	}
	cur, hasCur, err := s.backend.GetNamespace(ctx, namespace)
	if err != nil {
		return api.NamespaceRecord{}, err
	}
	nextVersion := target.Version + 1
	if hasCur && cur.Version >= nextVersion {
		nextVersion = cur.Version + 1
	}
	cloned := api.CloneValues(target.Values)
	raw := target.RawJSON
	if len(raw) == 0 {
		raw, err = json.Marshal(cloned)
		if err != nil {
			return api.NamespaceRecord{}, err
		}
	}
	now := s.nowMillis()
	note := strings.TrimSpace(changeNote)
	rec := api.NamespaceRecord{
		Namespace:      namespace,
		Version:        nextVersion,
		Values:         cloned,
		RawJSON:        slices.Clone(raw),
		UpdatedBy:      actorAccountID,
		ChangeNote:     note,
		UpdatedAtMilli: now,
	}
	rev := api.NamespaceRevision{
		Namespace:      namespace,
		Version:        nextVersion,
		Values:         api.CloneValues(cloned),
		RawJSON:        slices.Clone(raw),
		ActorAccountID: actorAccountID,
		ChangeNote:     note,
		Action:         "rollback",
		RestoredFrom:   targetVersion,
		CreatedAtMilli: now,
	}
	if err := s.backend.SaveNamespace(ctx, rec, rev); err != nil {
		return api.NamespaceRecord{}, err
	}
	s.invalidateNamespace(ctx, namespace)
	if latest, ok, getErr := s.backend.GetNamespace(ctx, namespace); getErr == nil && ok {
		return latest, nil
	}
	return rec, nil
}

func (s *Service) ListFlags(ctx context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	return s.SearchFlags(ctx, "", page, pageSize)
}

func (s *Service) SearchFlags(ctx context.Context, query string, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return s.backend.ListFlags(ctx, page, pageSize)
	}
	if searcher, ok := s.backend.(api.FlagSearcher); ok {
		return searcher.SearchFlags(ctx, q, page, pageSize)
	}
	// Fallback in-memory filtering for minimal test backends that only implement ListFlags.
	all, _, err := s.backend.ListFlags(ctx, 1, 10000)
	if err != nil {
		return nil, 0, err
	}
	lowerQ := strings.ToLower(q)
	filtered := make([]api.FeatureFlag, 0, len(all))
	for _, f := range all {
		if strings.Contains(strings.ToLower(f.Key), lowerQ) || strings.Contains(strings.ToLower(f.Description), lowerQ) {
			filtered = append(filtered, f)
		}
	}
	total := int64(len(filtered))
	start := min((page-1)*pageSize, len(filtered))
	end := min(start+pageSize, len(filtered))
	return filtered[start:end], total, nil
}

func (s *Service) GetFlag(ctx context.Context, key string) (api.FeatureFlag, bool, error) {
	if !schemas.ValidFlagKey(key) {
		return api.FeatureFlag{}, false, api.ErrInvalidInput
	}
	return s.backend.GetFlag(ctx, key)
}

func (s *Service) CreateFlag(ctx context.Context, in api.CreateFlagInput) (api.FeatureFlag, error) {
	key := strings.TrimSpace(in.Key)
	if !schemas.ValidFlagKey(key) || in.RolloutPercent < 0 || in.RolloutPercent > 100 {
		return api.FeatureFlag{}, api.ErrInvalidInput
	}
	now := s.nowMillis()
	flag := api.FeatureFlag{
		Key:            key,
		Description:    strings.TrimSpace(in.Description),
		Enabled:        in.Enabled,
		KillSwitch:     in.KillSwitch,
		RolloutPercent: in.RolloutPercent,
		AllowRoles:     normalizeRoles(in.AllowRoles),
		DenyRoles:      normalizeRoles(in.DenyRoles),
		AllowUIDs:      normalizeUIDs(in.AllowUIDs),
		DenyUIDs:       normalizeUIDs(in.DenyUIDs),
		Variant:        strings.TrimSpace(in.Variant),
		Version:        1,
		UpdatedBy:      in.ActorAccountID,
		CreatedAtMilli: now,
		UpdatedAtMilli: now,
	}
	rev := api.FeatureFlagRevision{
		Key:            key,
		Version:        1,
		Snapshot:       flag,
		ActorAccountID: in.ActorAccountID,
		Action:         "create",
		Reason:         strings.TrimSpace(in.Reason),
		CreatedAtMilli: now,
	}
	if err := s.backend.InsertFlag(ctx, flag, rev); err != nil {
		return api.FeatureFlag{}, err
	}
	s.invalidateFlag(ctx, key)
	return flag, nil
}

func (s *Service) UpdateFlag(ctx context.Context, key string, in api.PatchFlagInput) (api.FeatureFlag, error) {
	key = strings.TrimSpace(key)
	if !schemas.ValidFlagKey(key) {
		return api.FeatureFlag{}, api.ErrInvalidInput
	}
	cur, found, err := s.backend.GetFlag(ctx, key)
	if err != nil {
		return api.FeatureFlag{}, err
	}
	if !found {
		return api.FeatureFlag{}, api.ErrNotFound
	}
	if in.Description != nil {
		cur.Description = strings.TrimSpace(*in.Description)
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
	}
	if in.KillSwitch != nil {
		cur.KillSwitch = *in.KillSwitch
	}
	if in.RolloutPercent != nil {
		if *in.RolloutPercent < 0 || *in.RolloutPercent > 100 {
			return api.FeatureFlag{}, api.ErrInvalidInput
		}
		cur.RolloutPercent = *in.RolloutPercent
	}
	if in.AllowRoles != nil {
		cur.AllowRoles = normalizeRoles(*in.AllowRoles)
	}
	if in.DenyRoles != nil {
		cur.DenyRoles = normalizeRoles(*in.DenyRoles)
	}
	if in.AllowUIDs != nil {
		cur.AllowUIDs = normalizeUIDs(*in.AllowUIDs)
	}
	if in.DenyUIDs != nil {
		cur.DenyUIDs = normalizeUIDs(*in.DenyUIDs)
	}
	if in.Variant != nil {
		cur.Variant = strings.TrimSpace(*in.Variant)
	}
	now := s.nowMillis()
	cur.Version++
	cur.UpdatedBy = in.ActorAccountID
	cur.UpdatedAtMilli = now
	rev := api.FeatureFlagRevision{
		Key:            key,
		Version:        cur.Version,
		Snapshot:       cur,
		ActorAccountID: in.ActorAccountID,
		Action:         "update",
		Reason:         strings.TrimSpace(in.Reason),
		CreatedAtMilli: now,
	}
	if err := s.backend.SaveFlag(ctx, cur, rev); err != nil {
		return api.FeatureFlag{}, err
	}
	s.invalidateFlag(ctx, key)
	if latest, ok, getErr := s.backend.GetFlag(ctx, key); getErr == nil && ok {
		return latest, nil
	}
	return cur, nil
}

func (s *Service) DeleteFlag(ctx context.Context, key, actorAccountID, reason string) error {
	key = strings.TrimSpace(key)
	if !schemas.ValidFlagKey(key) {
		return api.ErrInvalidInput
	}
	cur, found, err := s.backend.GetFlag(ctx, key)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	now := s.nowMillis()
	rev := api.FeatureFlagRevision{
		Key:            key,
		Version:        cur.Version + 1,
		Snapshot:       cur,
		ActorAccountID: actorAccountID,
		Action:         "delete",
		Reason:         strings.TrimSpace(reason),
		CreatedAtMilli: now,
	}
	if err := s.backend.DeleteFlag(ctx, key, rev); err != nil {
		return err
	}
	s.invalidateFlag(ctx, key)
	return nil
}

func (s *Service) SetKillSwitch(ctx context.Context, key string, active bool, actorAccountID, reason string) (api.FeatureFlag, error) {
	key = strings.TrimSpace(key)
	if !schemas.ValidFlagKey(key) {
		return api.FeatureFlag{}, api.ErrInvalidInput
	}
	cur, found, err := s.backend.GetFlag(ctx, key)
	if err != nil {
		return api.FeatureFlag{}, err
	}
	if !found {
		return api.FeatureFlag{}, api.ErrNotFound
	}
	now := s.nowMillis()
	cur.KillSwitch = active
	cur.Version++
	cur.UpdatedBy = actorAccountID
	cur.UpdatedAtMilli = now
	rev := api.FeatureFlagRevision{
		Key:            key,
		Version:        cur.Version,
		Snapshot:       cur,
		ActorAccountID: actorAccountID,
		Action:         "kill_switch",
		Reason:         strings.TrimSpace(reason),
		CreatedAtMilli: now,
	}
	if err := s.backend.SaveFlag(ctx, cur, rev); err != nil {
		return api.FeatureFlag{}, err
	}
	s.invalidateFlag(ctx, key)
	if latest, ok, getErr := s.backend.GetFlag(ctx, key); getErr == nil && ok {
		return latest, nil
	}
	return cur, nil
}

// RotateEnvelopes forwards envelope key rotation to the underlying durable backend when supported.
func (s *Service) RotateEnvelopes(ctx context.Context) (secrets.RotationResult, error) {
	if rot, ok := s.backend.(interface {
		RotateEnvelopes(context.Context) (secrets.RotationResult, error)
	}); ok {
		return rot.RotateEnvelopes(ctx)
	}
	return secrets.RotationResult{Target: "runtimeconfig"}, secrets.ErrCipherDisabled
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/profile"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID         = "domains.profiles"
	colUserInfos    = "user-infos"
	colUserSettings = "user-settings"
	cardCacheTTL    = 120 * time.Second
)

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountsDirectory interface {
	ByAccountID(context.Context, string) (AccountSummary, bool, error)
	ByUID(context.Context, int64) (AccountSummary, bool, error)
	BatchByAccountIDs(context.Context, []string) (map[string]AccountSummary, error)
	BatchByUIDs(context.Context, []int64) (map[int64]AccountSummary, error)
}

type AccountAdminStatus = struct {
	AccountID         string
	UID               int64
	Email             string
	RestrictionState  string
	MutedUntil        *int64
	BannedUntil       *int64
	RestrictionReason string
	LockedUntil       *int64
	FailedLoginCount  int
	LifecycleState    string
}

type AccountStatusDirectory interface {
	BatchStatusByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountAdminStatus, error)
	MatchAccountIDs(ctx context.Context, emailQuery, status string, nowMillis int64) ([]string, error)
}

type accountMFAStatusDirectory interface {
	BatchMFAByAccountIDs(ctx context.Context, accountIDs []string) (map[string]string, error)
}

type infoDoc struct {
	UUID              string       `json:"UUID"`
	UID               int64        `json:"uid"`
	Username          string       `json:"username"`
	UsernameLowerCase string       `json:"usernameLowerCase,omitempty"`
	Nickname          string       `json:"userNickname,omitempty"`
	Avatar            string       `json:"avatar,omitempty"`
	JobTitle          string       `json:"jobTitle,omitempty"`
	Department        string       `json:"department,omitempty"`
	Signature         string       `json:"signature,omitempty"`
	IPRegion          *ipRegionDoc `json:"ipRegion,omitempty"`
	CreatedAt         int64        `json:"createDateTime"`
	UpdatedAt         int64        `json:"editDateTime"`
}

type ipRegionDoc struct {
	CountryCode string `json:"countryCode,omitempty"`
	RegionName  string `json:"regionName,omitempty"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
}

type settingsDoc struct {
	UUID            string `json:"UUID"`
	UID             int64  `json:"uid"`
	Locale          string `json:"locale,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	ThemeType       string `json:"themeType,omitempty"`
	AccentColor     string `json:"accentColor,omitempty"`
	ReducedMotion   bool   `json:"reducedMotion,omitempty"`
	DefaultViewMode string `json:"defaultViewMode,omitempty"`
	EditorMode      string `json:"editorMode,omitempty"`
	CreatedAt       int64  `json:"createDateTime,omitempty"`
	UpdatedAt       int64  `json:"editDateTime,omitempty"`
}

func toProfile(doc infoDoc, acct *AccountSummary) api.Profile {
	p := api.Profile{
		AccountID:  doc.UUID,
		UID:        doc.UID,
		Username:   doc.Username,
		Nickname:   doc.Nickname,
		Avatar:     doc.Avatar,
		JobTitle:   doc.JobTitle,
		Department: doc.Department,
		Signature:  doc.Signature,
		CreatedAt:  doc.CreatedAt,
		UpdatedAt:  doc.UpdatedAt,
	}
	if doc.IPRegion != nil && (doc.IPRegion.CountryCode != "" || doc.IPRegion.RegionName != "") {
		p.IPRegion = &api.IPRegion{
			CountryCode: doc.IPRegion.CountryCode,
			RegionName:  doc.IPRegion.RegionName,
			UpdatedAt:   doc.IPRegion.UpdatedAt,
		}
	}
	if acct != nil {
		p.Email = acct.Email
		p.Roles = slices.Clone(acct.Roles)
	}
	if p.Roles == nil {
		p.Roles = []string{}
	}
	return p
}

func toCard(doc infoDoc) api.ProfileCard {
	return api.ProfileCard{
		AccountID:  doc.UUID,
		UID:        doc.UID,
		Username:   doc.Username,
		Nickname:   doc.Nickname,
		Avatar:     doc.Avatar,
		JobTitle:   doc.JobTitle,
		Department: doc.Department,
		Signature:  doc.Signature,
	}
}

func defaultSettings(doc settingsDoc) api.Settings {
	s := api.Settings{
		Locale:          doc.Locale,
		Timezone:        doc.Timezone,
		ThemeType:       doc.ThemeType,
		AccentColor:     doc.AccentColor,
		ReducedMotion:   doc.ReducedMotion,
		DefaultViewMode: doc.DefaultViewMode,
		EditorMode:      doc.EditorMode,
		UpdatedAt:       doc.UpdatedAt,
	}
	if s.Locale == "" {
		s.Locale = "zh-Hans"
	}
	if s.Timezone == "" {
		s.Timezone = "UTC"
	}
	if s.ThemeType == "" {
		s.ThemeType = "system"
	}
	if s.DefaultViewMode == "" {
		s.DefaultViewMode = "list"
	}
	if s.EditorMode == "" {
		s.EditorMode = "split"
	}
	return s
}

// Schemas declares all collections and indexes owned by domains.profiles.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colUserInfos,
			Indexes: []datastore.IndexSpec{
				{Name: "UUID_unique", Keys: []datastore.IndexKey{{Field: "UUID"}}, Unique: true},
				{Name: "uid_unique", Keys: []datastore.IndexKey{{Field: "uid", KeyType: datastore.ValueNumber}}, Unique: true},
				{Name: "username_unique", Keys: []datastore.IndexKey{{Field: "username"}}, Unique: true},
				{
					Name:   "usernameLowerCase_unique_partial",
					Keys:   []datastore.IndexKey{{Field: "usernameLowerCase"}},
					Unique: true,
					PartialFilter: datastore.And(
						datastore.IsType("usernameLowerCase", datastore.ValueString),
						datastore.Gt("usernameLowerCase", ""),
					),
				},
				{
					Name: "editDateTime_UUID_desc",
					Keys: []datastore.IndexKey{{Field: "editDateTime", Desc: true, KeyType: datastore.ValueNumber}, {Field: "UUID", Desc: true}},
				},
			},
		},
		{
			Collection: colUserSettings,
			Indexes: []datastore.IndexSpec{
				{Name: "UUID_unique", Keys: []datastore.IndexKey{{Field: "UUID"}}, Unique: true},
				{Name: "uid_unique", Keys: []datastore.IndexKey{{Field: "uid", KeyType: datastore.ValueNumber}}, Unique: true},
			},
		},
	}
}

// Descriptor returns the storage.descriptors@1 declaration for domains.profiles.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore, storage.KindBlob},
		Collections: []string{colUserInfos, colUserSettings},
		TxPartners:  []string{"domains.accounts"},
		Order:       21,
	}.WithSchemas(Schemas(), nil)
}

func resolveStore(handle datastore.Handle) (datastore.Store, error) {
	if handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return handle.Store()
}

type Registration struct{ Handle datastore.Handle }

func (Registration) NormalizeUsername(name string) string { return profile.NormalizeUsername(name) }

// Seed initializes user-infos and user-settings atomically on the profiles store.
// When called inside a co-located transaction, WithinTx joins the active transaction;
// when split across stores, it executes idempotently for the same account UUID.
func (s Registration) Seed(ctx context.Context, uuid string, uid int64, username string, nickname *string, created int64) error {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return err
	}
	normName := profile.NormalizeUsername(username)
	info := infoDoc{
		UUID:              uuid,
		UID:               uid,
		Username:          normName,
		UsernameLowerCase: strings.ToLower(normName),
		CreatedAt:         created,
		UpdatedAt:         created,
	}
	if nickname != nil {
		info.Nickname = *nickname
	}
	settings := settingsDoc{
		UUID:            uuid,
		UID:             uid,
		Locale:          "zh-Hans",
		Timezone:        "UTC",
		ThemeType:       "system",
		ReducedMotion:   false,
		DefaultViewMode: "list",
		EditorMode:      "split",
		CreatedAt:       created,
		UpdatedAt:       created,
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		infos := st.Collection(colUserInfos)
		if err := infos.Insert(txCtx, info); err != nil {
			if !errors.Is(err, datastore.ErrDuplicateKey) {
				return err
			}
			var existing infoDoc
			found, findErr := infos.FindOne(txCtx, datastore.Eq("UUID", uuid), &existing, datastore.WithOnePrimaryRead())
			if findErr != nil || !found {
				return err
			}
		}
		if err := st.Collection(colUserSettings).Insert(txCtx, settings); err != nil {
			if !errors.Is(err, datastore.ErrDuplicateKey) {
				return err
			}
			var existing settingsDoc
			found, findErr := st.Collection(colUserSettings).FindOne(txCtx, datastore.Eq("UUID", uuid), &existing, datastore.WithOnePrimaryRead())
			if findErr != nil || !found {
				return err
			}
		}
		return nil
	})
}

type NameStore struct{ Handle datastore.Handle }

func (s NameStore) NameAvailable(ctx context.Context, name, excludeUUID string) (bool, error) {
	normName := profile.NormalizeUsername(name)
	if !profile.ValidUsername(normName) {
		return false, nil
	}
	st, err := resolveStore(s.Handle)
	if err != nil {
		return false, err
	}
	filter := datastore.Eq("usernameLowerCase", strings.ToLower(normName))
	if excludeUUID != "" {
		filter = datastore.And(filter, datastore.Ne("UUID", excludeUUID))
	}
	found, err := st.Collection(colUserInfos).FindOne(ctx, filter, nil)
	if err != nil {
		return false, err
	}
	return !found, nil
}

func (s NameStore) ResolveByUsername(ctx context.Context, username string) (api.UsernameMatch, bool, error) {
	normName := strings.ToLower(profile.NormalizeUsername(username))
	if normName == "" {
		return api.UsernameMatch{}, false, nil
	}
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.UsernameMatch{}, false, err
	}
	var doc infoDoc
	found, err := st.Collection(colUserInfos).FindOne(ctx, datastore.Eq("usernameLowerCase", normName), &doc)
	if err != nil || !found {
		return api.UsernameMatch{}, false, err
	}
	return api.UsernameMatch{AccountID: doc.UUID, UID: doc.UID, Username: doc.Username}, true, nil
}

func (s NameStore) BatchByUsernames(ctx context.Context, usernames []string) (map[string]api.UsernameMatch, error) {
	out := make(map[string]api.UsernameMatch, len(usernames))
	lowers := make([]string, 0, len(usernames))
	for _, u := range usernames {
		l := strings.ToLower(profile.NormalizeUsername(u))
		if l != "" && !slices.Contains(lowers, l) {
			lowers = append(lowers, l)
		}
	}
	if len(lowers) == 0 {
		return out, nil
	}
	st, err := resolveStore(s.Handle)
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[infoDoc](ctx, st.Collection(colUserInfos), datastore.In("usernameLowerCase", lowers...))
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		out[strings.ToLower(doc.Username)] = api.UsernameMatch{AccountID: doc.UUID, UID: doc.UID, Username: doc.Username}
	}
	return out, nil
}

const cardInvalidationChannel = "profiles:card-invalidated"

type cardInvalidationMsg struct {
	AccountID string `json:"accountId,omitempty"`
	UID       int64  `json:"uid,omitempty"`
	PurgeAll  bool   `json:"purgeAll,omitempty"`
}

type PublicStore struct {
	Handle datastore.Handle
	Cache  hotcache.Namespace
	Clock  clock.Source
	Broker realtime.Broker
}

func NewPublicStore(handle datastore.Handle, factory hotcache.Factory, clk clock.Source) (*PublicStore, error) {
	return NewPublicStoreWithBroker(handle, factory, clk, nil)
}

func NewPublicStoreWithBroker(handle datastore.Handle, factory hotcache.Factory, clk clock.Source, broker realtime.Broker) (*PublicStore, error) {
	ps := &PublicStore{Handle: handle, Clock: clk, Broker: broker}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "profiles-card",
			MaxEntries: 4096,
			DefaultTTL: cardCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		ps.Cache = ns
	}
	return ps, nil
}

// Unit subscribes to cross-node profile card invalidations so edits and anonymization
// evict peer L1 caches immediately instead of serving stale PII for up to 120s.
func (s *PublicStore) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if s == nil || s.Broker == nil {
				return nil
			}
			unsub, err := s.Broker.Subscribe(ctx, cardInvalidationChannel, func(_ context.Context, payload []byte) {
				if s.Cache == nil {
					return
				}
				var msg cardInvalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll || (msg.AccountID == "" && msg.UID <= 0) {
					s.Cache.Purge()
					return
				}
				if msg.AccountID != "" {
					s.Cache.Delete("aid:" + msg.AccountID)
				}
				if msg.UID > 0 {
					s.Cache.Delete(fmt.Sprintf("uid:%d", msg.UID))
				}
			})
			if err != nil {
				return err
			}
			return res.Defer("profiles-card-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

// PurgeCaches clears the L1 profile-card cache after a live store binding switch.
func (s *PublicStore) PurgeCaches() {
	if s == nil {
		return
	}
	if s.Cache != nil {
		s.Cache.Purge()
	}
	if s.Broker != nil {
		if raw, err := json.Marshal(cardInvalidationMsg{PurgeAll: true}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node purge broadcast; local cache is already cleared.
			_ = s.Broker.Publish(pubCtx, cardInvalidationChannel, raw)
			cancel()
		}
	}
}

func (s *PublicStore) InvalidateCard(accountID string, uid int64) {
	if s == nil {
		return
	}
	if s.Cache != nil {
		if accountID != "" {
			s.Cache.Delete("aid:" + accountID)
		}
		if uid > 0 {
			s.Cache.Delete(fmt.Sprintf("uid:%d", uid))
		}
	}
	if s.Broker != nil && (accountID != "" || uid > 0) {
		if raw, err := json.Marshal(cardInvalidationMsg{AccountID: accountID, UID: uid}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node card invalidation; local cache is already evicted.
			_ = s.Broker.Publish(pubCtx, cardInvalidationChannel, raw)
			cancel()
		}
	}
}

func (s *PublicStore) BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.ProfileCard, error) {
	out := make(map[string]api.ProfileCard, len(accountIDs))
	fresh := hotcache.IsFreshRead(ctx)
	missing := make([]string, 0, len(accountIDs))
	for _, id := range accountIDs {
		if id == "" {
			continue
		}
		if _, seen := out[id]; seen {
			continue
		}
		if s.Cache != nil && !fresh {
			if raw, ok := s.Cache.Get(ctx, "aid:"+id); ok {
				if card, cast := raw.(api.ProfileCard); cast {
					out[id] = card
					continue
				}
			}
		}
		if !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	cacheEpoch := hotcache.Epoch(s.Cache)
	st, err := resolveStore(s.Handle)
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[infoDoc](ctx, st.Collection(colUserInfos), datastore.In("UUID", missing...))
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		card := toCard(doc)
		out[doc.UUID] = card
		if s.Cache != nil {
			hotcache.SetIfEpoch(ctx, s.Cache, "aid:"+doc.UUID, hotcache.Entry{Value: card, TTL: cardCacheTTL}, cacheEpoch)
			hotcache.SetIfEpoch(ctx, s.Cache, fmt.Sprintf("uid:%d", doc.UID), hotcache.Entry{Value: card, TTL: cardCacheTTL}, cacheEpoch)
		}
	}
	return out, nil
}

func (s *PublicStore) BatchByUIDs(ctx context.Context, uids []int64) (map[int64]api.ProfileCard, error) {
	out := make(map[int64]api.ProfileCard, len(uids))
	fresh := hotcache.IsFreshRead(ctx)
	missing := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if uid <= 0 {
			continue
		}
		if _, seen := out[uid]; seen {
			continue
		}
		if s.Cache != nil && !fresh {
			if raw, ok := s.Cache.Get(ctx, fmt.Sprintf("uid:%d", uid)); ok {
				if card, cast := raw.(api.ProfileCard); cast {
					out[uid] = card
					continue
				}
			}
		}
		if !slices.Contains(missing, uid) {
			missing = append(missing, uid)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	cacheEpoch := hotcache.Epoch(s.Cache)
	st, err := resolveStore(s.Handle)
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[infoDoc](ctx, st.Collection(colUserInfos), datastore.In("uid", missing...))
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		card := toCard(doc)
		out[doc.UID] = card
		if s.Cache != nil {
			hotcache.SetIfEpoch(ctx, s.Cache, "aid:"+doc.UUID, hotcache.Entry{Value: card, TTL: cardCacheTTL}, cacheEpoch)
			hotcache.SetIfEpoch(ctx, s.Cache, fmt.Sprintf("uid:%d", doc.UID), hotcache.Entry{Value: card, TTL: cardCacheTTL}, cacheEpoch)
		}
	}
	return out, nil
}

func (s *PublicStore) PreferencesByAccountID(ctx context.Context, accountID string) (api.UserPreferences, bool, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.UserPreferences{}, false, err
	}
	var doc settingsDoc
	found, err := st.Collection(colUserSettings).FindOne(ctx, datastore.Eq("UUID", accountID), &doc)
	if err != nil || !found {
		return api.UserPreferences{}, false, err
	}
	def := defaultSettings(doc)
	return api.UserPreferences{
		Locale:          def.Locale,
		Timezone:        def.Timezone,
		ThemeType:       def.ThemeType,
		ReducedMotion:   def.ReducedMotion,
		DefaultViewMode: def.DefaultViewMode,
		EditorMode:      def.EditorMode,
	}, true, nil
}

type OperationsStore struct {
	Handle        datastore.Handle
	Accounts      AccountsDirectory
	AccountStatus AccountStatusDirectory
	Invalidator   api.CardInvalidator
	Clock         clock.Source
}

func (s *OperationsStore) CountUsers(ctx context.Context) (int64, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return 0, err
	}
	return st.Collection(colUserInfos).Count(ctx, datastore.All())
}

func (s *OperationsStore) GetMe(ctx context.Context, accountID string) (api.Profile, api.Settings, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.Profile{}, api.Settings{}, err
	}
	var reads sync.WaitGroup
	startRead := reads.Go
	if st.InTx(ctx) {
		// Native transaction connections must be used sequentially.
		startRead = func(read func()) { read() }
	}
	var acct *AccountSummary
	if s.Accounts != nil {
		startRead(func() {
			if a, ok, err := s.Accounts.ByAccountID(ctx, accountID); err == nil && ok {
				acct = &a
			}
		})
	}
	var doc infoDoc
	var found bool
	var setDoc settingsDoc
	var profileErr error
	if _, ok := st.(datastore.ReadBatcher); ok {
		err = datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
			datastore.FindOneOp(colUserInfos, datastore.Eq("UUID", accountID), &doc, &found, datastore.WithOnePrimaryRead()),
			datastore.FindOneOp(colUserSettings, datastore.Eq("UUID", accountID), &setDoc, nil, datastore.WithOnePrimaryRead()),
		})
	} else {
		startRead(func() {
			found, profileErr = st.Collection(colUserInfos).FindOne(ctx, datastore.Eq("UUID", accountID), &doc, datastore.WithOnePrimaryRead())
		})
		_, err = st.Collection(colUserSettings).FindOne(ctx, datastore.Eq("UUID", accountID), &setDoc, datastore.WithOnePrimaryRead())
	}
	reads.Wait()
	if profileErr != nil {
		return api.Profile{}, api.Settings{}, profileErr
	}
	if err != nil {
		return api.Profile{}, api.Settings{}, err
	}
	if !found {
		return api.Profile{}, api.Settings{}, api.ErrNotFound
	}
	return toProfile(doc, acct), defaultSettings(setDoc), nil
}

func (s *OperationsStore) applyPatch(ctx context.Context, filter datastore.Filter, patch api.ProfilePatch) (api.Profile, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.Profile{}, err
	}
	upd := datastore.NewUpdate().Set("editDateTime", patch.EditedAt)
	if patch.Username != nil {
		normName := profile.NormalizeUsername(*patch.Username)
		upd = upd.Set("username", normName).Set("usernameLowerCase", strings.ToLower(normName))
	}
	if patch.Nickname != nil {
		upd = upd.Set("userNickname", *patch.Nickname)
	}
	if patch.Avatar != nil {
		upd = upd.Set("avatar", *patch.Avatar)
	}
	if patch.JobTitle != nil {
		upd = upd.Set("jobTitle", *patch.JobTitle)
	}
	if patch.Department != nil {
		upd = upd.Set("department", *patch.Department)
	}
	if patch.Signature != nil {
		upd = upd.Set("signature", *patch.Signature)
	}
	var updated infoDoc
	found, err := st.Collection(colUserInfos).FindOneAndUpdate(ctx, filter, upd, &updated, datastore.WithReturnAfter(true))
	if err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.Profile{}, api.ErrUsernameTaken
		}
		return api.Profile{}, err
	}
	if !found {
		return api.Profile{}, api.ErrNotFound
	}
	if s.Invalidator != nil {
		s.Invalidator.InvalidateCard(updated.UUID, updated.UID)
	}
	var acct *AccountSummary
	if s.Accounts != nil {
		if a, ok, err := s.Accounts.ByAccountID(ctx, updated.UUID); err == nil && ok {
			acct = &a
		}
	}
	return toProfile(updated, acct), nil
}

func (s *OperationsStore) UpdateProfile(ctx context.Context, accountID string, _ int64, patch api.ProfilePatch) (api.Profile, error) {
	return s.applyPatch(ctx, datastore.Eq("UUID", accountID), patch)
}

func (s *OperationsStore) AdminUpdateProfile(ctx context.Context, uid int64, patch api.ProfilePatch) (api.Profile, error) {
	return s.applyPatch(ctx, datastore.Eq("uid", uid), patch)
}

func (s *OperationsStore) GetSettings(ctx context.Context, accountID string) (api.Settings, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.Settings{}, err
	}
	var setDoc settingsDoc
	_, err = st.Collection(colUserSettings).FindOne(ctx, datastore.Eq("UUID", accountID), &setDoc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Settings{}, err
	}
	return defaultSettings(setDoc), nil
}

func (s *OperationsStore) UpdateSettings(ctx context.Context, accountID string, uid int64, fields map[string]any, now int64) (api.Settings, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.Settings{}, err
	}
	upd := datastore.NewUpdate().
		Set("editDateTime", now).
		SetOnInsert("UUID", accountID).
		SetOnInsert("uid", uid).
		SetOnInsert("createDateTime", now)
	for k, v := range fields {
		upd = upd.Set(k, v)
	}
	var updated settingsDoc
	_, err = st.Collection(colUserSettings).FindOneAndUpdate(
		ctx,
		datastore.Eq("UUID", accountID),
		upd,
		&updated,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Settings{}, err
	}
	return defaultSettings(updated), nil
}

func (s *OperationsStore) GetPublicProfile(ctx context.Context, uid int64) (api.Profile, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return api.Profile{}, err
	}
	var doc infoDoc
	found, err := st.Collection(colUserInfos).FindOne(ctx, datastore.Eq("uid", uid), &doc)
	if err != nil {
		return api.Profile{}, err
	}
	if !found {
		return api.Profile{}, api.ErrNotFound
	}
	return toProfile(doc, nil), nil
}

func (s *OperationsStore) SearchDirectory(ctx context.Context, q api.DirectoryQuery) ([]api.Profile, int64, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return nil, 0, err
	}
	nowMs := clock.Now(s.Clock).UnixMilli()
	var clauses []datastore.Filter
	if s.AccountStatus != nil {
		activeIDs, matchErr := s.AccountStatus.MatchAccountIDs(ctx, "", "active", nowMs)
		if matchErr != nil {
			return nil, 0, matchErr
		}
		if len(activeIDs) == 0 {
			return []api.Profile{}, 0, nil
		}
		clauses = append(clauses, datastore.In("UUID", activeIDs...))
	}
	if kw := strings.TrimSpace(q.Query); kw != "" {
		orClauses := []datastore.Filter{
			datastore.ContainsFold("username", kw),
			datastore.ContainsFold("userNickname", kw),
			datastore.ContainsFold("department", kw),
			datastore.ContainsFold("jobTitle", kw),
		}
		if q.IncludeEmail && s.AccountStatus != nil {
			if emailIDs, emailErr := s.AccountStatus.MatchAccountIDs(ctx, kw, "active", nowMs); emailErr == nil && len(emailIDs) > 0 {
				orClauses = append(orClauses, datastore.In("UUID", emailIDs...))
			}
		}
		clauses = append(clauses, datastore.Or(orClauses...))
	}
	filter := datastore.And(clauses...)
	skip := int64((q.Page - 1) * q.PageSize)
	var total int64
	var docs []infoDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colUserInfos, filter, &total),
		datastore.FindAllOp(colUserInfos, filter, &docs,
			datastore.WithSort(datastore.Asc("uid")),
			datastore.WithSkip(skip),
			datastore.WithLimit(int64(q.PageSize)),
		),
	}); err != nil {
		return nil, 0, err
	}
	var acctMap map[string]AccountSummary
	if q.IncludeEmail && s.Accounts != nil && len(docs) > 0 {
		ids := make([]string, 0, len(docs))
		for _, doc := range docs {
			ids = append(ids, doc.UUID)
		}
		if m, err := s.Accounts.BatchByAccountIDs(ctx, ids); err == nil {
			acctMap = m
		}
	}
	items := make([]api.Profile, 0, len(docs))
	for _, doc := range docs {
		prof := toProfile(doc, nil)
		if q.IncludeEmail {
			if acct, ok := acctMap[doc.UUID]; ok {
				prof.Email = acct.Email
			}
		}
		items = append(items, prof)
	}
	return items, total, nil
}

func (s *OperationsStore) AdminListUsers(ctx context.Context, q api.AdminUsersQuery) ([]api.Profile, int64, error) {
	st, err := resolveStore(s.Handle)
	if err != nil {
		return nil, 0, err
	}
	nowMs := clock.Now(s.Clock).UnixMilli()
	var clauses []datastore.Filter
	if q.UID != nil && *q.UID > 0 {
		clauses = append(clauses, datastore.Eq("uid", *q.UID))
	}
	statusFilter := strings.ToLower(strings.TrimSpace(q.Status))
	if statusFilter != "" && s.AccountStatus != nil {
		matchedStatusIDs, matchErr := s.AccountStatus.MatchAccountIDs(ctx, "", statusFilter, nowMs)
		if matchErr != nil {
			return nil, 0, matchErr
		}
		if len(matchedStatusIDs) == 0 {
			return []api.Profile{}, 0, nil
		}
		clauses = append(clauses, datastore.In("UUID", matchedStatusIDs...))
	}
	if kw := strings.TrimSpace(q.Query); kw != "" {
		orClauses := []datastore.Filter{
			datastore.ContainsFold("username", kw),
			datastore.ContainsFold("userNickname", kw),
			datastore.ContainsFold("department", kw),
			datastore.ContainsFold("jobTitle", kw),
		}
		if s.AccountStatus != nil {
			if emailIDs, emailErr := s.AccountStatus.MatchAccountIDs(ctx, kw, "", nowMs); emailErr == nil && len(emailIDs) > 0 {
				orClauses = append(orClauses, datastore.In("UUID", emailIDs...))
			}
		}
		clauses = append(clauses, datastore.Or(orClauses...))
	}
	filter := datastore.And(clauses...)
	skip := int64((q.Page - 1) * q.PageSize)
	var total int64
	var docs []infoDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colUserInfos, filter, &total),
		datastore.FindAllOp(colUserInfos, filter, &docs,
			datastore.WithSort(datastore.Asc("uid")),
			datastore.WithSkip(skip),
			datastore.WithLimit(int64(q.PageSize)),
			datastore.WithPrimaryRead(),
		),
	}); err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.UUID)
	}
	var acctMap map[string]AccountSummary
	var statusMap map[string]AccountAdminStatus
	var mfaMap map[string]string
	var acctErr, statusErr error
	if len(ids) > 0 {
		var wg sync.WaitGroup
		startRead := wg.Go
		if st.InTx(ctx) {
			startRead = func(fn func()) { fn() }
		}
		if s.Accounts != nil {
			startRead(func() {
				acctMap, acctErr = s.Accounts.BatchByAccountIDs(ctx, ids)
			})
		}
		if s.AccountStatus != nil {
			startRead(func() {
				statusMap, statusErr = s.AccountStatus.BatchStatusByAccountIDs(ctx, ids)
			})
			if mfaDir, ok := s.AccountStatus.(accountMFAStatusDirectory); ok {
				startRead(func() {
					// Best-effort MFA enrollment badge hydration for admin users table.
					mfaMap, _ = mfaDir.BatchMFAByAccountIDs(ctx, ids)
				})
			}
		}
		wg.Wait()
		if acctErr != nil {
			return nil, 0, acctErr
		}
		if statusErr != nil {
			return nil, 0, statusErr
		}
	}
	items := make([]api.Profile, 0, len(docs))
	for _, doc := range docs {
		var acct *AccountSummary
		if m, ok := acctMap[doc.UUID]; ok {
			copyAcct := m
			acct = &copyAcct
		}
		prof := toProfile(doc, acct)
		if stRow, ok := statusMap[doc.UUID]; ok {
			prof.RestrictionState = stRow.RestrictionState
			prof.MutedUntil = stRow.MutedUntil
			prof.BannedUntil = stRow.BannedUntil
			prof.RestrictionReason = stRow.RestrictionReason
			prof.LockedUntil = stRow.LockedUntil
			prof.FailedLoginCount = stRow.FailedLoginCount
			prof.LifecycleState = stRow.LifecycleState
		}
		if factor, ok := mfaMap[doc.UUID]; ok {
			prof.AuthenticatorType = factor
		}
		items = append(items, prof)
	}
	return items, total, nil
}

func (s *OperationsStore) TouchActiveRegion(ctx context.Context, accountID, countryCode, regionName string, nowMillis int64) error {
	if accountID == "" || (countryCode == "" && regionName == "") {
		return nil
	}
	st, err := resolveStore(s.Handle)
	if err != nil {
		return err
	}
	_, err = st.Collection(colUserInfos).UpdateOne(
		ctx,
		datastore.Eq("UUID", accountID),
		datastore.NewUpdate().Set("ipRegion", map[string]any{
			"countryCode": countryCode,
			"regionName":  regionName,
			"updatedAt":   nowMillis,
		}),
	)
	return err
}

type CleanupHook struct {
	Handle      datastore.Handle
	Invalidator api.CardInvalidator
	Clock       clock.Source
}

func (h CleanupHook) HookID() string { return "profiles" }

func (h CleanupHook) AnonymizeAccount(ctx context.Context, accountID string) error {
	st, err := resolveStore(h.Handle)
	if err != nil {
		return err
	}
	now := clock.Now(h.Clock).UnixMilli()
	var doc infoDoc
	_, _ = st.Collection(colUserInfos).FindOne(ctx, datastore.Eq("UUID", accountID), &doc)
	anonName := fmt.Sprintf("deleted_%s", accountID[:min(8, len(accountID))])
	_, err = st.Collection(colUserInfos).UpdateOne(
		ctx,
		datastore.Eq("UUID", accountID),
		datastore.NewUpdate().
			Set("username", anonName).
			Set("usernameLowerCase", strings.ToLower(anonName)).
			Set("userNickname", "Deleted User").
			Set("avatar", "").
			Set("jobTitle", "").
			Set("department", "").
			Set("signature", "").
			Set("editDateTime", now),
	)
	if err != nil {
		return err
	}
	_, _ = st.Collection(colUserSettings).DeleteOne(ctx, datastore.Eq("UUID", accountID))
	if h.Invalidator != nil {
		h.Invalidator.InvalidateCard(accountID, doc.UID)
	}
	return nil
}

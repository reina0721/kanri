package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/profile"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	colUserInfos    = "user-infos"
	colUserSettings = "user-settings"
	cardCacheTTL    = 60 * time.Second
)

type Source = dbconn.Connection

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

type infoDoc struct {
	UUID              string       `bson:"UUID"`
	UID               int64        `bson:"uid"`
	Username          string       `bson:"username"`
	UsernameLowerCase string       `bson:"usernameLowerCase,omitempty"`
	Nickname          string       `bson:"userNickname,omitempty"`
	Avatar            string       `bson:"avatar,omitempty"`
	JobTitle          string       `bson:"jobTitle,omitempty"`
	Department        string       `bson:"department,omitempty"`
	Signature         string       `bson:"signature,omitempty"`
	IPRegion          *ipRegionDoc `bson:"ipRegion,omitempty"`
	CreatedAt         int64        `bson:"createDateTime"`
	UpdatedAt         int64        `bson:"editDateTime"`
}

type ipRegionDoc struct {
	CountryCode string `bson:"countryCode,omitempty"`
	RegionName  string `bson:"regionName,omitempty"`
	UpdatedAt   int64  `bson:"updatedAt,omitempty"`
}

type settingsDoc struct {
	UUID            string `bson:"UUID"`
	UID             int64  `bson:"uid"`
	Locale          string `bson:"locale,omitempty"`
	Timezone        string `bson:"timezone,omitempty"`
	ThemeType       string `bson:"themeType,omitempty"`
	AccentColor     string `bson:"accentColor,omitempty"`
	ReducedMotion   bool   `bson:"reducedMotion,omitempty"`
	DefaultViewMode string `bson:"defaultViewMode,omitempty"`
	EditorMode      string `bson:"editorMode,omitempty"`
	UpdatedAt       int64  `bson:"editDateTime,omitempty"`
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

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{ID: "profiles", Order: 20, Suborder: 1, Ensure: func(ctx context.Context, connection dbconn.Connection) error {
		db := dbconn.Database(connection)
		indexes := dbconn.Adapters{}
		return Ensure(indexes)(ctx, db)
	}}
}

type Indexes interface {
	EnsureUniqueFields(context.Context, *mongo.Collection, ...string) error
}

func Ensure(indexes Indexes) func(context.Context, *mongo.Database) error {
	return func(ctx context.Context, db *mongo.Database) error {
		infos := db.Collection(colUserInfos)
		if err := indexes.EnsureUniqueFields(ctx, infos, "UUID", "uid", "username"); err != nil {
			return err
		}
		if _, err := infos.Indexes().CreateMany(ctx, []mongo.IndexModel{
			{
				Keys: bson.D{{Key: "usernameLowerCase", Value: 1}},
				Options: options.Index().
					SetName("usernameLowerCase_unique_partial").
					SetUnique(true).
					SetPartialFilterExpression(bson.M{
						"usernameLowerCase": bson.M{"$type": "string", "$gt": ""},
					}),
			},
			{
				Keys: bson.D{{Key: "editDateTime", Value: -1}, {Key: "UUID", Value: -1}},
			},
		}); err != nil {
			return err
		}
		return indexes.EnsureUniqueFields(ctx, db.Collection(colUserSettings), "UUID", "uid")
	}
}

type Registration struct{ Database Source }

func (Registration) NormalizeUsername(name string) string { return profile.NormalizeUsername(name) }

func (s Registration) Seed(tx context.Context, uuid string, uid int64, username string, nickname *string, created int64) error {
	db := dbconn.Database(s.Database)
	session := mongo.SessionFromContext(tx)
	if db == nil || session == nil || !session.TransactionRunning() || session.Client() != db.Client() {
		return errors.New("profile initialization requires the registration transaction")
	}
	normName := profile.NormalizeUsername(username)
	info := bson.M{
		"UUID":              uuid,
		"uid":               uid,
		"username":          normName,
		"usernameLowerCase": strings.ToLower(normName),
		"editDateTime":      created,
		"createDateTime":    created,
	}
	if nickname != nil {
		info["userNickname"] = *nickname
	}
	if _, err := db.Collection(colUserInfos).InsertOne(tx, info); err != nil {
		return err
	}
	_, err := db.Collection(colUserSettings).InsertOne(tx, bson.M{
		"UUID":            uuid,
		"uid":             uid,
		"locale":          "zh-Hans",
		"timezone":        "UTC",
		"themeType":       "system",
		"reducedMotion":   false,
		"defaultViewMode": "list",
		"editorMode":      "split",
		"editDateTime":    created,
		"createDateTime":  created,
	})
	return err
}

type NameStore struct{ Database Source }

func (s NameStore) NameAvailable(ctx context.Context, name, excludeUUID string) (bool, error) {
	normName := profile.NormalizeUsername(name)
	if !profile.ValidUsername(normName) {
		return false, nil
	}
	filter := bson.M{"usernameLowerCase": strings.ToLower(normName)}
	if excludeUUID != "" {
		filter["UUID"] = bson.M{"$ne": excludeUUID}
	}
	err := dbconn.Database(s.Database).Collection(colUserInfos).
		FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return true, nil
	}
	return false, err
}

func (s NameStore) ResolveByUsername(ctx context.Context, username string) (api.UsernameMatch, bool, error) {
	normName := strings.ToLower(profile.NormalizeUsername(username))
	if normName == "" {
		return api.UsernameMatch{}, false, nil
	}
	var doc infoDoc
	err := dbconn.Database(s.Database).Collection(colUserInfos).
		FindOne(ctx, bson.M{"usernameLowerCase": normName}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.UsernameMatch{}, false, nil
	}
	if err != nil {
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
	cur, err := dbconn.Database(s.Database).Collection(colUserInfos).Find(ctx, bson.M{"usernameLowerCase": bson.M{"$in": lowers}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var doc infoDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		out[strings.ToLower(doc.Username)] = api.UsernameMatch{AccountID: doc.UUID, UID: doc.UID, Username: doc.Username}
	}
	return out, cur.Err()
}

type PublicStore struct {
	Database Source
	Cache    hotcache.Namespace
	Clock    clock.Source
}

func NewPublicStore(db Source, factory hotcache.Factory, clk clock.Source) (*PublicStore, error) {
	ps := &PublicStore{Database: db, Clock: clk}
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

func (s *PublicStore) InvalidateCard(accountID string, uid int64) {
	if s == nil || s.Cache == nil {
		return
	}
	if accountID != "" {
		s.Cache.Delete("aid:" + accountID)
	}
	if uid > 0 {
		s.Cache.Delete(fmt.Sprintf("uid:%d", uid))
	}
}

func (s *PublicStore) BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.ProfileCard, error) {
	out := make(map[string]api.ProfileCard, len(accountIDs))
	missing := make([]string, 0, len(accountIDs))
	for _, id := range accountIDs {
		if id == "" {
			continue
		}
		if _, seen := out[id]; seen {
			continue
		}
		if s.Cache != nil {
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
	cur, err := dbconn.Database(s.Database).Collection(colUserInfos).Find(ctx, bson.M{"UUID": bson.M{"$in": missing}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var doc infoDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		card := toCard(doc)
		out[doc.UUID] = card
		if s.Cache != nil {
			s.Cache.Set(ctx, "aid:"+doc.UUID, hotcache.Entry{Value: card, TTL: cardCacheTTL})
			s.Cache.Set(ctx, fmt.Sprintf("uid:%d", doc.UID), hotcache.Entry{Value: card, TTL: cardCacheTTL})
		}
	}
	return out, cur.Err()
}

func (s *PublicStore) BatchByUIDs(ctx context.Context, uids []int64) (map[int64]api.ProfileCard, error) {
	out := make(map[int64]api.ProfileCard, len(uids))
	missing := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if uid <= 0 {
			continue
		}
		if _, seen := out[uid]; seen {
			continue
		}
		if s.Cache != nil {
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
	cur, err := dbconn.Database(s.Database).Collection(colUserInfos).Find(ctx, bson.M{"uid": bson.M{"$in": missing}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var doc infoDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		card := toCard(doc)
		out[doc.UID] = card
		if s.Cache != nil {
			s.Cache.Set(ctx, "aid:"+doc.UUID, hotcache.Entry{Value: card, TTL: cardCacheTTL})
			s.Cache.Set(ctx, fmt.Sprintf("uid:%d", doc.UID), hotcache.Entry{Value: card, TTL: cardCacheTTL})
		}
	}
	return out, cur.Err()
}

func (s *PublicStore) PreferencesByAccountID(ctx context.Context, accountID string) (api.UserPreferences, bool, error) {
	var doc settingsDoc
	err := dbconn.Database(s.Database).Collection(colUserSettings).FindOne(ctx, bson.M{"UUID": accountID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.UserPreferences{}, false, nil
	}
	if err != nil {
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
	Database    Source
	Accounts    AccountsDirectory
	Invalidator api.CardInvalidator
	Clock       clock.Source
}

func (s *OperationsStore) primaryInfos() *mongo.Collection {
	return dbconn.Database(s.Database).Collection(colUserInfos, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *OperationsStore) primarySettings() *mongo.Collection {
	return dbconn.Database(s.Database).Collection(colUserSettings, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *OperationsStore) GetMe(ctx context.Context, accountID string) (api.Profile, api.Settings, error) {
	var doc infoDoc
	if err := s.primaryInfos().FindOne(ctx, bson.M{"UUID": accountID}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Profile{}, api.Settings{}, api.ErrNotFound
		}
		return api.Profile{}, api.Settings{}, err
	}
	var acct *AccountSummary
	if s.Accounts != nil {
		if a, ok, err := s.Accounts.ByAccountID(ctx, accountID); err == nil && ok {
			acct = &a
		}
	}
	var setDoc settingsDoc
	err := s.primarySettings().FindOne(ctx, bson.M{"UUID": accountID}).Decode(&setDoc)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return api.Profile{}, api.Settings{}, err
	}
	return toProfile(doc, acct), defaultSettings(setDoc), nil
}

func (s *OperationsStore) applyPatch(ctx context.Context, filter bson.M, patch api.ProfilePatch) (api.Profile, error) {
	set := bson.M{"editDateTime": patch.EditedAt}
	if patch.Username != nil {
		normName := profile.NormalizeUsername(*patch.Username)
		set["username"] = normName
		set["usernameLowerCase"] = strings.ToLower(normName)
	}
	if patch.Nickname != nil {
		set["userNickname"] = *patch.Nickname
	}
	if patch.Avatar != nil {
		set["avatar"] = *patch.Avatar
	}
	if patch.JobTitle != nil {
		set["jobTitle"] = *patch.JobTitle
	}
	if patch.Department != nil {
		set["department"] = *patch.Department
	}
	if patch.Signature != nil {
		set["signature"] = *patch.Signature
	}
	var updated infoDoc
	err := s.primaryInfos().FindOneAndUpdate(
		ctx,
		filter,
		bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return api.Profile{}, api.ErrUsernameTaken
		}
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Profile{}, api.ErrNotFound
		}
		return api.Profile{}, err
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
	return s.applyPatch(ctx, bson.M{"UUID": accountID}, patch)
}

func (s *OperationsStore) AdminUpdateProfile(ctx context.Context, uid int64, patch api.ProfilePatch) (api.Profile, error) {
	return s.applyPatch(ctx, bson.M{"uid": uid}, patch)
}

func (s *OperationsStore) GetSettings(ctx context.Context, accountID string) (api.Settings, error) {
	var setDoc settingsDoc
	err := s.primarySettings().FindOne(ctx, bson.M{"UUID": accountID}).Decode(&setDoc)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return api.Settings{}, err
	}
	return defaultSettings(setDoc), nil
}

func (s *OperationsStore) UpdateSettings(ctx context.Context, accountID string, uid int64, fields map[string]any, now int64) (api.Settings, error) {
	set := bson.M{"editDateTime": now}
	for k, v := range fields {
		set[k] = v
	}
	var updated settingsDoc
	err := s.primarySettings().FindOneAndUpdate(
		ctx,
		bson.M{"UUID": accountID},
		bson.M{
			"$set": set,
			"$setOnInsert": bson.M{
				"UUID":           accountID,
				"uid":            uid,
				"createDateTime": now,
			},
		},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&updated)
	if err != nil {
		return api.Settings{}, err
	}
	return defaultSettings(updated), nil
}

func (s *OperationsStore) GetPublicProfile(ctx context.Context, uid int64) (api.Profile, error) {
	var doc infoDoc
	if err := dbconn.Database(s.Database).Collection(colUserInfos).FindOne(ctx, bson.M{"uid": uid}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Profile{}, api.ErrNotFound
		}
		return api.Profile{}, err
	}
	return toProfile(doc, nil), nil
}

func (s *OperationsStore) AdminListUsers(ctx context.Context, q api.AdminUsersQuery) ([]api.Profile, int64, error) {
	filter := bson.M{}
	if q.UID != nil && *q.UID > 0 {
		filter["uid"] = *q.UID
	}
	if kw := strings.TrimSpace(q.Query); kw != "" {
		esc := regexp.QuoteMeta(kw)
		rx := bson.M{"$regex": esc, "$options": "i"}
		filter["$or"] = bson.A{
			bson.M{"username": rx},
			bson.M{"userNickname": rx},
			bson.M{"department": rx},
			bson.M{"jobTitle": rx},
		}
	}
	col := s.primaryInfos()
	total, err := col.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((q.Page - 1) * q.PageSize)
	cur, err := col.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "uid", Value: 1}}).
		SetSkip(skip).
		SetLimit(int64(q.PageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var docs []infoDoc
	ids := make([]string, 0, q.PageSize)
	for cur.Next(ctx) {
		var doc infoDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, 0, err
		}
		docs = append(docs, doc)
		ids = append(ids, doc.UUID)
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
	}
	var acctMap map[string]AccountSummary
	if s.Accounts != nil && len(ids) > 0 {
		if m, err := s.Accounts.BatchByAccountIDs(ctx, ids); err == nil {
			acctMap = m
		}
	}
	items := make([]api.Profile, 0, len(docs))
	for _, doc := range docs {
		var acct *AccountSummary
		if m, ok := acctMap[doc.UUID]; ok {
			copyAcct := m
			acct = &copyAcct
		}
		items = append(items, toProfile(doc, acct))
	}
	return items, total, nil
}

func (s *OperationsStore) TouchActiveRegion(ctx context.Context, accountID, countryCode, regionName string, nowMillis int64) error {
	if accountID == "" || (countryCode == "" && regionName == "") {
		return nil
	}
	_, err := s.primaryInfos().UpdateOne(ctx, bson.M{"UUID": accountID}, bson.M{
		"$set": bson.M{
			"ipRegion": ipRegionDoc{
				CountryCode: countryCode,
				RegionName:  regionName,
				UpdatedAt:   nowMillis,
			},
		},
	})
	return err
}

type CleanupHook struct {
	Database    Source
	Invalidator api.CardInvalidator
	Clock       clock.Source
}

func (h CleanupHook) HookID() string { return "profiles" }

func (h CleanupHook) AnonymizeAccount(ctx context.Context, accountID string) error {
	now := clock.Now(h.Clock).UnixMilli()
	var doc infoDoc
	_ = dbconn.Database(h.Database).Collection(colUserInfos).FindOne(ctx, bson.M{"UUID": accountID}).Decode(&doc)
	anonName := fmt.Sprintf("deleted_%s", accountID[:min(8, len(accountID))])
	_, err := dbconn.Database(h.Database).Collection(colUserInfos).UpdateOne(
		ctx,
		bson.M{"UUID": accountID},
		bson.M{
			"$set": bson.M{
				"username":          anonName,
				"usernameLowerCase": strings.ToLower(anonName),
				"userNickname":      "Deleted User",
				"avatar":            "",
				"jobTitle":          "",
				"department":        "",
				"signature":         "",
				"editDateTime":      now,
			},
		},
	)
	if err != nil {
		return err
	}
	_, _ = dbconn.Database(h.Database).Collection(colUserSettings).DeleteOne(ctx, bson.M{"UUID": accountID})
	if h.Invalidator != nil {
		h.Invalidator.InvalidateCard(accountID, doc.UID)
	}
	return nil
}

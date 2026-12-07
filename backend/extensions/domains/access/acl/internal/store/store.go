package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/engine"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	colRules        = "acl_rules"
	colNodePolicies = "acl_node_policies"
	colPresets      = "acl_presets"
	colEpochs       = "acl_epochs"
	snapCacheTTL    = 20 * time.Second
)

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

// TeamsMembership structurally matches teams.membership@1.
type TeamsMembership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

type ruleDoc struct {
	RuleID            string   `bson:"ruleId"`
	SpaceID           string   `bson:"spaceId"`
	TargetKind        string   `bson:"targetKind"`
	TargetID          string   `bson:"targetId"`
	TargetAncestorIDs []string `bson:"targetAncestorIds"`
	PrincipalKind     string   `bson:"principalKind"`
	PrincipalID       string   `bson:"principalId,omitempty"`
	Effect            string   `bson:"effect"`
	Capabilities      []string `bson:"capabilities"`
	PresetKey         string   `bson:"presetKey,omitempty"`
	InheritToChildren bool     `bson:"inheritToChildren"`
	ExpiresAt         *int64   `bson:"expiresAt,omitempty"`
	Note              string   `bson:"note,omitempty"`
	CreatedBy         string   `bson:"createdBy"`
	CreatedAt         int64    `bson:"createdAt"`
	UpdatedAt         int64    `bson:"updatedAt"`
}

type nodePolicyDoc struct {
	SpaceID       string `bson:"spaceId"`
	NodeID        string `bson:"nodeId"`
	InheritParent bool   `bson:"inheritParent"`
	UpdatedBy     string `bson:"updatedBy,omitempty"`
	UpdatedAt     int64  `bson:"updatedAt"`
}

type presetDoc struct {
	PresetID          string   `bson:"presetId"`
	Key               string   `bson:"key"`
	Name              string   `bson:"name"`
	Description       string   `bson:"description,omitempty"`
	Builtin           bool     `bson:"builtin"`
	AllowCapabilities []string `bson:"allowCapabilities"`
	DenyCapabilities  []string `bson:"denyCapabilities"`
	CreatedAt         int64    `bson:"createdAt"`
	UpdatedAt         int64    `bson:"updatedAt"`
}

type epochDoc struct {
	SpaceID string `bson:"spaceId"`
	Epoch   int64  `bson:"epoch"`
}

func toRule(d ruleDoc) api.Rule {
	anc := d.TargetAncestorIDs
	if anc == nil {
		anc = []string{}
	}
	caps := d.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return api.Rule{
		RuleID:            d.RuleID,
		SpaceID:           d.SpaceID,
		TargetKind:        d.TargetKind,
		TargetID:          d.TargetID,
		TargetAncestorIDs: anc,
		PrincipalKind:     d.PrincipalKind,
		PrincipalID:       d.PrincipalID,
		Effect:            d.Effect,
		Capabilities:      caps,
		PresetKey:         d.PresetKey,
		InheritToChildren: d.InheritToChildren,
		ExpiresAt:         d.ExpiresAt,
		Note:              d.Note,
		CreatedBy:         d.CreatedBy,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func toPreset(d presetDoc) api.Preset {
	allow := d.AllowCapabilities
	if allow == nil {
		allow = []string{}
	}
	deny := d.DenyCapabilities
	if deny == nil {
		deny = []string{}
	}
	return api.Preset{
		PresetID:          d.PresetID,
		Key:               d.Key,
		Name:              d.Name,
		Description:       d.Description,
		Builtin:           d.Builtin,
		AllowCapabilities: allow,
		DenyCapabilities:  deny,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "acl",
		Order:    44,
		Suborder: 0,
		Ensure: func(ctx context.Context, conn dbconn.Connection) error {
			db := dbconn.Database(conn)
			if _, err := db.Collection(colRules).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "ruleId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "targetKind", Value: 1}, {Key: "targetId", Value: 1}}},
				{Keys: bson.D{{Key: "principalKind", Value: 1}, {Key: "principalId", Value: 1}, {Key: "spaceId", Value: 1}}},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colNodePolicies).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "nodeId", Value: 1}}, Options: options.Index().SetUnique(true)},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colPresets).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "presetId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colEpochs).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "spaceId", Value: 1}}, Options: options.Index().SetUnique(true)},
			}); err != nil {
				return err
			}
			// Idempotently seed built-in friendly presets.
			now := time.Now().UTC().UnixMilli()
			for _, p := range engine.BuiltinPresets(now) {
				allow := p.AllowCapabilities
				if allow == nil {
					allow = []string{}
				}
				deny := p.DenyCapabilities
				if deny == nil {
					deny = []string{}
				}
				if _, err := db.Collection(colPresets).UpdateOne(
					ctx,
					bson.M{"key": p.Key},
					bson.M{
						"$setOnInsert": bson.M{
							"presetId":          p.PresetID,
							"key":               p.Key,
							"name":              p.Name,
							"description":       p.Description,
							"builtin":           true,
							"allowCapabilities": allow,
							"denyCapabilities":  deny,
							"createdAt":         p.CreatedAt,
							"updatedAt":         p.UpdatedAt,
						},
					},
					options.UpdateOne().SetUpsert(true),
				); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

type Store struct {
	db       dbconn.Connection
	tx       transaction.Transactor
	teams    TeamsMembership
	cache    hotcache.Namespace
	realtime realtime.Publisher
	clock    clock.Source
}

func New(db dbconn.Connection, tx transaction.Transactor, teams TeamsMembership, factory hotcache.Factory, rt realtime.Publisher, clk clock.Source) (*Store, error) {
	s := &Store{db: db, tx: tx, teams: teams, realtime: rt, clock: clk}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "acl-space-snapshots",
			MaxEntries: 2048,
			DefaultTTL: snapCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		s.cache = ns
	}
	return s, nil
}

func (s *Store) rulesCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colRules, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) policiesCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colNodePolicies, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) presetsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colPresets, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) epochsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colEpochs, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) bumpSpaceEpoch(ctx context.Context, spaceID string) (int64, error) {
	var updated epochDoc
	err := s.epochsCol().FindOneAndUpdate(
		ctx,
		bson.M{"spaceId": spaceID},
		bson.M{"$inc": bson.M{"epoch": int64(1)}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&updated)
	return updated.Epoch, err
}

func (s *Store) invalidateSpace(ctx context.Context, spaceID string, newEpoch int64) {
	if s.cache != nil {
		s.cache.Delete("snap:" + spaceID)
		s.cache.Delete("epoch:" + spaceID)
	}
	if s.realtime != nil && spaceID != "" {
		payload, _ := json.Marshal(map[string]any{"spaceId": spaceID, "aclEpoch": newEpoch})
		_ = realtime.PublishRoom(ctx, s.realtime, "space:"+spaceID, "space.acl_changed", payload)
	}
}

func (s *Store) SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error) {
	spaceEp, err := hotcache.GetOrLoad(ctx, s.cache, "epoch:"+spaceID, func(loadCtx context.Context) (int64, error) {
		var d epochDoc
		err := s.epochsCol().FindOne(loadCtx, bson.M{"spaceId": spaceID}).Decode(&d)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 0, nil
		}
		return d.Epoch, err
	})
	if err != nil {
		return 0, err
	}
	var teamEp int64
	if s.teams != nil {
		if te, err := s.teams.MembershipEpoch(ctx); err == nil {
			teamEp = te
		}
	}
	return spaceEp*1_000_000 + teamEp, nil
}

func (s *Store) loadSpaceSnapshot(ctx context.Context, spaceID string) (engine.SpaceSnapshot, error) {
	return hotcache.GetOrLoad(ctx, s.cache, "snap:"+spaceID, func(loadCtx context.Context) (engine.SpaceSnapshot, error) {
		snap := engine.SpaceSnapshot{
			SpaceID:          spaceID,
			BreakInheritance: make(map[string]bool),
		}
		rcur, err := s.rulesCol().Find(loadCtx, bson.M{"spaceId": spaceID})
		if err != nil {
			return engine.SpaceSnapshot{}, err
		}
		defer rcur.Close(loadCtx)
		for rcur.Next(loadCtx) {
			var d ruleDoc
			if err := rcur.Decode(&d); err != nil {
				return engine.SpaceSnapshot{}, err
			}
			snap.Rules = append(snap.Rules, toRule(d))
		}
		if err := rcur.Err(); err != nil {
			return engine.SpaceSnapshot{}, err
		}
		pcur, err := s.policiesCol().Find(loadCtx, bson.M{"spaceId": spaceID, "inheritParent": false})
		if err != nil {
			return engine.SpaceSnapshot{}, err
		}
		defer pcur.Close(loadCtx)
		for pcur.Next(loadCtx) {
			var d nodePolicyDoc
			if err := pcur.Decode(&d); err != nil {
				return engine.SpaceSnapshot{}, err
			}
			snap.BreakInheritance[d.NodeID] = true
		}
		return snap, pcur.Err()
	})
}

func (s *Store) resolvePrincipals(ctx context.Context, accountID string) (engine.Principals, error) {
	var teamIDs []string
	if s.teams != nil && accountID != "" {
		_, eff, err := s.teams.ResolveAccountTeams(ctx, accountID)
		if err != nil {
			return engine.Principals{}, err
		}
		teamIDs = eff
	}
	return engine.NewPrincipals(accountID, teamIDs), nil
}

func (s *Store) Evaluate(ctx context.Context, in api.EvaluateInput) (api.Decision, error) {
	if in.SuperAdmin {
		return api.Decision{Capabilities: api.AllCapabilities(), TraverseOnly: false}, nil
	}
	snap, err := s.loadSpaceSnapshot(ctx, in.SpaceID)
	if err != nil {
		return api.Decision{}, err
	}
	princ, err := s.resolvePrincipals(ctx, in.AccountID)
	if err != nil {
		return api.Decision{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	traverse := engine.ComputeTraverseAncestors(snap, princ, now)
	return engine.EvaluateWithTraverse(snap, princ, in.NodeID, in.AncestorIDs, traverse, now, false), nil
}

func (s *Store) EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []api.NodeTarget) (map[string]api.Decision, error) {
	out := make(map[string]api.Decision, len(targets))
	if superAdmin {
		all := api.AllCapabilities()
		for _, t := range targets {
			out[t.NodeID] = api.Decision{Capabilities: slices.Clone(all), TraverseOnly: false}
		}
		return out, nil
	}
	snap, err := s.loadSpaceSnapshot(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	princ, err := s.resolvePrincipals(ctx, accountID)
	if err != nil {
		return nil, err
	}
	now := clock.Now(s.clock).UnixMilli()
	traverse := engine.ComputeTraverseAncestors(snap, princ, now)
	for _, t := range targets {
		out[t.NodeID] = engine.EvaluateWithTraverse(snap, princ, t.NodeID, t.AncestorIDs, traverse, now, false)
	}
	return out, nil
}

func (s *Store) Explain(ctx context.Context, in api.EvaluateInput) (api.ExplainResult, error) {
	snap, err := s.loadSpaceSnapshot(ctx, in.SpaceID)
	if err != nil {
		return api.ExplainResult{}, err
	}
	princ, err := s.resolvePrincipals(ctx, in.AccountID)
	if err != nil {
		return api.ExplainResult{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	res := engine.EvaluateNode(snap, princ, in.NodeID, in.AncestorIDs, now, in.SuperAdmin)
	if len(res.Effective) == 0 && !in.SuperAdmin && in.NodeID != "" {
		traverse := engine.ComputeTraverseAncestors(snap, princ, now)
		if _, ok := traverse[in.NodeID]; ok {
			res.TraverseOnly = true
		}
	}
	return res, nil
}

func (s *Store) AccessibleSpaceIDs(ctx context.Context, accountID string) ([]string, error) {
	if accountID == "" {
		return []string{}, nil
	}
	princ, err := s.resolvePrincipals(ctx, accountID)
	if err != nil {
		return nil, err
	}
	orClauses := bson.A{
		bson.M{"principalKind": api.PrincipalAllUsers},
		bson.M{"principalKind": api.PrincipalUser, "principalId": accountID},
	}
	if len(princ.TeamIDs) > 0 {
		tids := make([]string, 0, len(princ.TeamIDs))
		for id := range princ.TeamIDs {
			tids = append(tids, id)
		}
		orClauses = append(orClauses, bson.M{"principalKind": api.PrincipalTeam, "principalId": bson.M{"$in": tids}})
	}
	now := clock.Now(s.clock).UnixMilli()
	cur, err := s.rulesCol().Find(ctx, bson.M{
		"effect":       api.EffectAllow,
		"capabilities": api.CapBrowse,
		"$and": bson.A{
			bson.M{"$or": orClauses},
			bson.M{"$or": bson.A{
				bson.M{"expiresAt": bson.M{"$exists": false}},
				bson.M{"expiresAt": nil},
				bson.M{"expiresAt": bson.M{"$gt": now}},
			}},
		},
	}, options.Find().SetProjection(bson.M{"spaceId": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	seen := make(map[string]struct{})
	for cur.Next(ctx) {
		var row struct {
			SpaceID string `bson:"spaceId"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		if row.SpaceID != "" {
			seen[row.SpaceID] = struct{}{}
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for spaceID := range seen {
		// Verify caller actually retains browse on root or at least one deep descendant.
		snap, err := s.loadSpaceSnapshot(ctx, spaceID)
		if err != nil {
			continue
		}
		evRoot := engine.EvaluateNode(snap, princ, "", nil, now, false)
		if slices.Contains(evRoot.Effective, api.CapBrowse) {
			out = append(out, spaceID)
			continue
		}
		if len(engine.ComputeTraverseAncestors(snap, princ, now)) > 0 {
			out = append(out, spaceID)
			continue
		}
		// Check direct root-child node grants (whose ancestor list is empty!).
		for _, r := range snap.Rules {
			if r.TargetKind == api.TargetNode && r.Effect == api.EffectAllow && len(r.TargetAncestorIDs) == 0 && princ.Matches(r) && slices.Contains(r.Capabilities, api.CapBrowse) {
				evNode := engine.EvaluateNode(snap, princ, r.TargetID, nil, now, false)
				if slices.Contains(evNode.Effective, api.CapBrowse) {
					out = append(out, spaceID)
					break
				}
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *Store) InitSpaceOwner(ctx context.Context, spaceID, ownerAccountID string, now int64) error {
	ruleID, err := engine.NewID(time.UnixMilli(now))
	if err != nil {
		return err
	}
	doc := ruleDoc{
		RuleID:            ruleID,
		SpaceID:           spaceID,
		TargetKind:        api.TargetSpace,
		TargetID:          spaceID,
		TargetAncestorIDs: []string{},
		PrincipalKind:     api.PrincipalUser,
		PrincipalID:       ownerAccountID,
		Effect:            api.EffectAllow,
		Capabilities:      api.AllCapabilities(),
		PresetKey:         "manager",
		InheritToChildren: true,
		Note:              "Space owner initial full permission",
		CreatedBy:         ownerAccountID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if _, err := s.rulesCol().InsertOne(ctx, doc); err != nil {
		return err
	}
	ep, err := s.bumpSpaceEpoch(ctx, spaceID)
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) SyncNodeAncestors(ctx context.Context, spaceID string, nodeAncestors map[string][]string, now int64) error {
	if len(nodeAncestors) == 0 {
		return nil
	}
	for nodeID, anc := range nodeAncestors {
		cleanAnc := anc
		if cleanAnc == nil {
			cleanAnc = []string{}
		}
		if _, err := s.rulesCol().UpdateMany(ctx,
			bson.M{"spaceId": spaceID, "targetKind": api.TargetNode, "targetId": nodeID},
			bson.M{"$set": bson.M{"targetAncestorIds": cleanAnc, "updatedAt": now}},
		); err != nil {
			return err
		}
	}
	ep, err := s.bumpSpaceEpoch(ctx, spaceID)
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) PurgeNodeRules(ctx context.Context, spaceID string, nodeIDs []string, _ int64) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	if _, err := s.rulesCol().DeleteMany(ctx, bson.M{"spaceId": spaceID, "targetKind": api.TargetNode, "targetId": bson.M{"$in": nodeIDs}}); err != nil {
		return err
	}
	if _, err := s.policiesCol().DeleteMany(ctx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": nodeIDs}}); err != nil {
		return err
	}
	ep, err := s.bumpSpaceEpoch(ctx, spaceID)
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) PurgeSpaceRules(ctx context.Context, spaceID string) error {
	if _, err := s.rulesCol().DeleteMany(ctx, bson.M{"spaceId": spaceID}); err != nil {
		return err
	}
	if _, err := s.policiesCol().DeleteMany(ctx, bson.M{"spaceId": spaceID}); err != nil {
		return err
	}
	_, _ = s.epochsCol().DeleteOne(ctx, bson.M{"spaceId": spaceID})
	s.invalidateSpace(ctx, spaceID, 0)
	return nil
}

func (s *Store) ListPresets(ctx context.Context) ([]api.Preset, error) {
	cur, err := s.presetsCol().Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "builtin", Value: -1}, {Key: "key", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.Preset, 0)
	for cur.Next(ctx) {
		var d presetDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out = append(out, toPreset(d))
	}
	return out, cur.Err()
}

func (s *Store) GetPresetByKey(ctx context.Context, key string) (api.Preset, error) {
	var d presetDoc
	err := s.presetsCol().FindOne(ctx, bson.M{"key": strings.ToLower(strings.TrimSpace(key))}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.Preset{}, api.ErrNotFound
	}
	if err != nil {
		return api.Preset{}, err
	}
	return toPreset(d), nil
}

func (s *Store) CreatePreset(ctx context.Context, in api.CreatePresetInput) (api.Preset, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	name := strings.TrimSpace(in.Name)
	if !engine.ValidPresetKey(key) || name == "" {
		return api.Preset{}, api.ErrInvalidInput
	}
	allow, ok1 := engine.NormalizeCapabilities(in.AllowCapabilities)
	deny, ok2 := engine.NormalizeCapabilities(in.DenyCapabilities)
	if !ok1 || !ok2 || (len(allow) == 0 && len(deny) == 0) {
		return api.Preset{}, api.ErrInvalidInput
	}
	id, err := engine.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Preset{}, err
	}
	doc := presetDoc{
		PresetID:          id,
		Key:               key,
		Name:              name,
		Description:       strings.TrimSpace(in.Description),
		Builtin:           false,
		AllowCapabilities: allow,
		DenyCapabilities:  deny,
		CreatedAt:         in.Now,
		UpdatedAt:         in.Now,
	}
	if _, err := s.presetsCol().InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return api.Preset{}, api.ErrPresetKeyTaken
		}
		return api.Preset{}, err
	}
	return toPreset(doc), nil
}

func (s *Store) UpdatePreset(ctx context.Context, in api.UpdatePresetInput) (api.Preset, error) {
	set := bson.M{"updatedAt": in.Now}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return api.Preset{}, api.ErrInvalidInput
		}
		set["name"] = n
	}
	if in.Description != nil {
		set["description"] = strings.TrimSpace(*in.Description)
	}
	if in.HasAllow {
		allow, ok := engine.NormalizeCapabilities(in.AllowCapabilities)
		if !ok {
			return api.Preset{}, api.ErrInvalidInput
		}
		set["allowCapabilities"] = allow
	}
	if in.HasDeny {
		deny, ok := engine.NormalizeCapabilities(in.DenyCapabilities)
		if !ok {
			return api.Preset{}, api.ErrInvalidInput
		}
		set["denyCapabilities"] = deny
	}
	var updated presetDoc
	err := s.presetsCol().FindOneAndUpdate(
		ctx,
		bson.M{"presetId": in.PresetID},
		bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.Preset{}, api.ErrNotFound
	}
	if err != nil {
		return api.Preset{}, err
	}
	return toPreset(updated), nil
}

func (s *Store) DeletePreset(ctx context.Context, presetID string) error {
	var d presetDoc
	if err := s.presetsCol().FindOne(ctx, bson.M{"presetId": presetID}).Decode(&d); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrNotFound
		}
		return err
	}
	if d.Builtin {
		return api.ErrBuiltinProtected
	}
	_, err := s.presetsCol().DeleteOne(ctx, bson.M{"presetId": presetID})
	return err
}

func (s *Store) ListTargetRules(ctx context.Context, spaceID, targetKind, targetID string) ([]api.Rule, bool, error) {
	cur, err := s.rulesCol().Find(ctx, bson.M{
		"spaceId":    spaceID,
		"targetKind": targetKind,
		"targetId":   targetID,
	}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "ruleId", Value: 1}}))
	if err != nil {
		return nil, true, err
	}
	defer cur.Close(ctx)
	out := make([]api.Rule, 0)
	for cur.Next(ctx) {
		var d ruleDoc
		if err := cur.Decode(&d); err != nil {
			return nil, true, err
		}
		out = append(out, toRule(d))
	}
	if err := cur.Err(); err != nil {
		return nil, true, err
	}
	inheritParent := true
	if targetKind == api.TargetNode {
		var pol nodePolicyDoc
		err := s.policiesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": targetID}).Decode(&pol)
		if err == nil {
			inheritParent = pol.InheritParent
		} else if !errors.Is(err, mongo.ErrNoDocuments) {
			return nil, true, err
		}
	}
	return out, inheritParent, nil
}

func (s *Store) GetRule(ctx context.Context, spaceID, ruleID string) (api.Rule, error) {
	var d ruleDoc
	err := s.rulesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "ruleId": ruleID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.Rule{}, api.ErrNotFound
	}
	if err != nil {
		return api.Rule{}, err
	}
	return toRule(d), nil
}

func (s *Store) CreateRules(ctx context.Context, inputs []api.CreateRuleInput) ([]api.Rule, error) {
	if len(inputs) == 0 {
		return nil, api.ErrInvalidInput
	}
	spaceID := inputs[0].SpaceID
	var created []api.Rule
	var ep int64
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		created = make([]api.Rule, 0, len(inputs))
		for _, in := range inputs {
			if in.SpaceID != spaceID || !engine.ValidPrincipal(in.PrincipalKind, in.PrincipalID) || !engine.ValidEffect(in.Effect) || !engine.ValidNote(in.Note) {
				return api.ErrInvalidInput
			}
			caps, ok := engine.NormalizeCapabilities(in.Capabilities)
			if !ok || len(caps) == 0 {
				return api.ErrInvalidInput
			}
			id, err := engine.NewID(time.UnixMilli(in.Now))
			if err != nil {
				return err
			}
			anc := in.TargetAncestorIDs
			if anc == nil {
				anc = []string{}
			}
			principalID := strings.TrimSpace(in.PrincipalID)
			if in.PrincipalKind == api.PrincipalAllUsers {
				principalID = ""
			}
			doc := ruleDoc{
				RuleID:            id,
				SpaceID:           in.SpaceID,
				TargetKind:        in.TargetKind,
				TargetID:          in.TargetID,
				TargetAncestorIDs: anc,
				PrincipalKind:     in.PrincipalKind,
				PrincipalID:       principalID,
				Effect:            in.Effect,
				Capabilities:      caps,
				PresetKey:         strings.TrimSpace(in.PresetKey),
				InheritToChildren: in.InheritToChildren,
				ExpiresAt:         in.ExpiresAt,
				Note:              strings.TrimSpace(in.Note),
				CreatedBy:         in.ActorID,
				CreatedAt:         in.Now,
				UpdatedAt:         in.Now,
			}
			if _, err := s.rulesCol().InsertOne(txCtx, doc); err != nil {
				return err
			}
			created = append(created, toRule(doc))
		}
		var epErr error
		ep, epErr = s.bumpSpaceEpoch(txCtx, spaceID)
		return epErr
	})
	if err != nil {
		return nil, err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return created, nil
}

func (s *Store) UpdateRule(ctx context.Context, in api.UpdateRuleInput) (api.Rule, error) {
	var updated ruleDoc
	var ep int64
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		set := bson.M{"updatedAt": in.Now}
		unset := bson.M{}
		if in.Effect != nil {
			if !engine.ValidEffect(*in.Effect) {
				return api.ErrInvalidInput
			}
			set["effect"] = *in.Effect
		}
		if in.HasCapabilities {
			caps, ok := engine.NormalizeCapabilities(in.Capabilities)
			if !ok || len(caps) == 0 {
				return api.ErrInvalidInput
			}
			set["capabilities"] = caps
		}
		if in.InheritToChildren != nil {
			set["inheritToChildren"] = *in.InheritToChildren
		}
		if in.ClearExpiry {
			unset["expiresAt"] = ""
		} else if in.ExpiresAt != nil {
			set["expiresAt"] = *in.ExpiresAt
		}
		if in.Note != nil {
			if !engine.ValidNote(*in.Note) {
				return api.ErrInvalidInput
			}
			set["note"] = strings.TrimSpace(*in.Note)
		}
		update := bson.M{"$set": set}
		if len(unset) > 0 {
			update["$unset"] = unset
		}
		err := s.rulesCol().FindOneAndUpdate(
			txCtx,
			bson.M{"spaceId": in.SpaceID, "ruleId": in.RuleID},
			update,
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&updated)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		ep, err = s.bumpSpaceEpoch(txCtx, in.SpaceID)
		return err
	})
	if err != nil {
		return api.Rule{}, err
	}
	s.invalidateSpace(ctx, in.SpaceID, ep)
	return toRule(updated), nil
}

func (s *Store) DeleteRule(ctx context.Context, spaceID, ruleID string, _ int64) error {
	var ep int64
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		res, err := s.rulesCol().DeleteOne(txCtx, bson.M{"spaceId": spaceID, "ruleId": ruleID})
		if err != nil {
			return err
		}
		if res.DeletedCount == 0 {
			return api.ErrNotFound
		}
		ep, err = s.bumpSpaceEpoch(txCtx, spaceID)
		return err
	})
	if err != nil {
		return err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return nil
}

func (s *Store) SetNodeInheritance(ctx context.Context, spaceID, nodeID string, inheritParent bool, actorID string, now int64) (api.NodePolicy, error) {
	var ep int64
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		_, err := s.policiesCol().UpdateOne(
			txCtx,
			bson.M{"spaceId": spaceID, "nodeId": nodeID},
			bson.M{
				"$set": bson.M{
					"inheritParent": inheritParent,
					"updatedBy":     actorID,
					"updatedAt":     now,
				},
				"$setOnInsert": bson.M{
					"spaceId": spaceID,
					"nodeId":  nodeID,
				},
			},
			options.UpdateOne().SetUpsert(true),
		)
		if err != nil {
			return err
		}
		ep, err = s.bumpSpaceEpoch(txCtx, spaceID)
		return err
	})
	if err != nil {
		return api.NodePolicy{}, err
	}
	s.invalidateSpace(ctx, spaceID, ep)
	return api.NodePolicy{
		SpaceID:       spaceID,
		NodeID:        nodeID,
		InheritParent: inheritParent,
		UpdatedBy:     actorID,
		UpdatedAt:     now,
	}, nil
}

func (s *Store) ListDirectRulesForAccount(ctx context.Context, accountID string) ([]api.Rule, error) {
	cur, err := s.rulesCol().Find(ctx, bson.M{
		"principalKind": api.PrincipalUser,
		"principalId":   accountID,
	}, options.Find().SetSort(bson.D{{Key: "spaceId", Value: 1}, {Key: "createdAt", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.Rule, 0)
	for cur.Next(ctx) {
		var d ruleDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out = append(out, toRule(d))
	}
	return out, cur.Err()
}

func (s *Store) RevokeDirectRulesForAccount(ctx context.Context, accountID string, _ int64) (int64, error) {
	rules, err := s.ListDirectRulesForAccount(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if len(rules) == 0 {
		return 0, nil
	}
	spaces := make(map[string]struct{})
	for _, r := range rules {
		spaces[r.SpaceID] = struct{}{}
	}
	var deleted int64
	epochs := make(map[string]int64, len(spaces))
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		res, err := s.rulesCol().DeleteMany(txCtx, bson.M{
			"principalKind": api.PrincipalUser,
			"principalId":   accountID,
		})
		if err != nil {
			return err
		}
		deleted = res.DeletedCount
		for spaceID := range spaces {
			ep, err := s.bumpSpaceEpoch(txCtx, spaceID)
			if err != nil {
				return err
			}
			epochs[spaceID] = ep
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for spaceID, ep := range epochs {
		s.invalidateSpace(ctx, spaceID, ep)
	}
	return deleted, nil
}

// FormatDebugSummary helps internal tests verify snapshot counts.
func (s *Store) FormatDebugSummary(snap engine.SpaceSnapshot) string {
	return fmt.Sprintf("space=%s rules=%d breaks=%d", snap.SpaceID, len(snap.Rules), len(snap.BreakInheritance))
}

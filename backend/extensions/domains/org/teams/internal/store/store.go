package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/teams"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	colTeams       = "org_teams"
	colTeamMembers = "org_team_members"
	colTeamState   = "org_team_state"
	epochDocID     = "membership_epoch"
	cacheTTL       = 30 * time.Second
)

type teamDoc struct {
	TeamID          string   `bson:"teamId"`
	Slug            string   `bson:"slug"`
	Name            string   `bson:"name"`
	Description     string   `bson:"description,omitempty"`
	Kind            string   `bson:"kind"`
	ParentTeamID    string   `bson:"parentTeamId,omitempty"`
	AncestorTeamIDs []string `bson:"ancestorTeamIds"`
	MemberCount     int64    `bson:"memberCount"`
	CreatedBy       string   `bson:"createdBy"`
	CreatedAt       int64    `bson:"createdAt"`
	UpdatedAt       int64    `bson:"updatedAt"`
}

type memberDoc struct {
	TeamID    string `bson:"teamId"`
	AccountID string `bson:"accountId"`
	Role      string `bson:"role"`
	AddedBy   string `bson:"addedBy"`
	AddedAt   int64  `bson:"addedAt"`
}

type epochDoc struct {
	ID    string `bson:"_id"`
	Epoch int64  `bson:"epoch"`
}

type cachedMembership struct {
	Direct    []string
	Effective []string
}

func toTeam(d teamDoc) api.Team {
	anc := d.AncestorTeamIDs
	if anc == nil {
		anc = []string{}
	}
	return api.Team{
		TeamID:          d.TeamID,
		Slug:            d.Slug,
		Name:            d.Name,
		Description:     d.Description,
		Kind:            d.Kind,
		ParentTeamID:    d.ParentTeamID,
		AncestorTeamIDs: anc,
		MemberCount:     d.MemberCount,
		CreatedBy:       d.CreatedBy,
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
	}
}

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "teams",
		Order:    40,
		Suborder: 0,
		Ensure: func(ctx context.Context, conn dbconn.Connection) error {
			db := dbconn.Database(conn)
			if _, err := db.Collection(colTeams).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "teamId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "parentTeamId", Value: 1}, {Key: "name", Value: 1}}},
				{Keys: bson.D{{Key: "ancestorTeamIds", Value: 1}}},
			}); err != nil {
				return err
			}
			_, err := db.Collection(colTeamMembers).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "teamId", Value: 1}, {Key: "accountId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "accountId", Value: 1}, {Key: "teamId", Value: 1}}},
			})
			return err
		},
	}
}

type Store struct {
	db    dbconn.Connection
	tx    transaction.Transactor
	cache hotcache.Namespace
	clock clock.Source
}

func New(db dbconn.Connection, tx transaction.Transactor, factory hotcache.Factory, clk clock.Source) (*Store, error) {
	s := &Store{db: db, tx: tx, clock: clk}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "teams-membership",
			MaxEntries: 8192,
			DefaultTTL: cacheTTL,
		})
		if err != nil {
			return nil, err
		}
		s.cache = ns
	}
	return s, nil
}

func (s *Store) teamsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colTeams, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) membersCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colTeamMembers, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) stateCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colTeamState, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) bumpEpoch(ctx context.Context) error {
	_, err := s.stateCol().UpdateOne(
		ctx,
		bson.M{"_id": epochDocID},
		bson.M{"$inc": bson.M{"epoch": int64(1)}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

func (s *Store) invalidateCache(accountID string) {
	if s.cache == nil {
		return
	}
	if accountID == "" {
		s.cache.Purge()
		return
	}
	s.cache.Delete("m:" + accountID)
	s.cache.Delete("epoch")
}

func (s *Store) MembershipEpoch(ctx context.Context) (int64, error) {
	return hotcache.GetOrLoad(ctx, s.cache, "epoch", func(loadCtx context.Context) (int64, error) {
		var doc epochDoc
		err := s.stateCol().FindOne(loadCtx, bson.M{"_id": epochDocID}).Decode(&doc)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 0, nil
		}
		return doc.Epoch, err
	})
}

func (s *Store) CreateTeam(ctx context.Context, in api.CreateTeamInput) (api.Team, error) {
	slug := teams.NormalizeSlug(in.Slug)
	name := strings.TrimSpace(in.Name)
	desc := strings.TrimSpace(in.Description)
	kind := in.Kind
	if kind == "" {
		kind = api.KindDepartment
	}
	if !teams.ValidSlug(slug) || !teams.ValidName(name) || !teams.ValidDescription(desc) || !teams.ValidKind(kind) {
		return api.Team{}, api.ErrInvalidInput
	}
	id, err := teams.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Team{}, err
	}
	var created teamDoc
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		ancestors := []string{}
		parentID := strings.TrimSpace(in.ParentTeamID)
		if parentID != "" {
			var parent teamDoc
			if err := s.teamsCol().FindOne(txCtx, bson.M{"teamId": parentID}).Decode(&parent); err != nil {
				if errors.Is(err, mongo.ErrNoDocuments) {
					return api.ErrParentNotFound
				}
				return err
			}
			ancestors = append(ancestors, parent.AncestorTeamIDs...)
			ancestors = append(ancestors, parent.TeamID)
		}
		doc := teamDoc{
			TeamID:          id,
			Slug:            slug,
			Name:            name,
			Description:     desc,
			Kind:            kind,
			ParentTeamID:    parentID,
			AncestorTeamIDs: ancestors,
			MemberCount:     0,
			CreatedBy:       in.ActorID,
			CreatedAt:       in.Now,
			UpdatedAt:       in.Now,
		}
		if _, err := s.teamsCol().InsertOne(txCtx, doc); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return api.ErrSlugTaken
			}
			return err
		}
		if err := s.bumpEpoch(txCtx); err != nil {
			return err
		}
		created = doc
		return nil
	})
	if err != nil {
		return api.Team{}, err
	}
	s.invalidateCache("")
	return toTeam(created), nil
}

func (s *Store) GetTeam(ctx context.Context, teamID string) (api.Team, error) {
	var doc teamDoc
	if err := s.teamsCol().FindOne(ctx, bson.M{"teamId": teamID}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Team{}, api.ErrNotFound
		}
		return api.Team{}, err
	}
	return toTeam(doc), nil
}

func (s *Store) ListTeams(ctx context.Context, kind string, parentTeamID *string, page, pageSize int) ([]api.Team, int64, error) {
	filter := bson.M{}
	if kind != "" {
		filter["kind"] = kind
	}
	if parentTeamID != nil {
		filter["parentTeamId"] = *parentTeamID
	}
	col := s.teamsCol()
	total, err := col.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := col.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "teamId", Value: 1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.Team, 0, pageSize)
	for cur.Next(ctx) {
		var doc teamDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, 0, err
		}
		out = append(out, toTeam(doc))
	}
	return out, total, cur.Err()
}

func (s *Store) UpdateTeam(ctx context.Context, in api.UpdateTeamInput) (api.Team, error) {
	var updated teamDoc
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		var current teamDoc
		if err := s.teamsCol().FindOne(txCtx, bson.M{"teamId": in.TeamID}).Decode(&current); err != nil {
			if errors.Is(err, mongo.ErrNoDocuments) {
				return api.ErrNotFound
			}
			return err
		}
		set := bson.M{"updatedAt": in.Now}
		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if !teams.ValidName(n) {
				return api.ErrInvalidInput
			}
			set["name"] = n
		}
		if in.Description != nil {
			d := strings.TrimSpace(*in.Description)
			if !teams.ValidDescription(d) {
				return api.ErrInvalidInput
			}
			set["description"] = d
		}
		if in.Kind != nil {
			if !teams.ValidKind(*in.Kind) {
				return api.ErrInvalidInput
			}
			set["kind"] = *in.Kind
		}
		reparent := in.ClearParent || in.ParentTeamID != nil
		var newAncestors []string
		if reparent {
			newParentID := ""
			if !in.ClearParent && in.ParentTeamID != nil {
				newParentID = strings.TrimSpace(*in.ParentTeamID)
			}
			if newParentID == current.TeamID {
				return api.ErrHierarchyCycle
			}
			newAncestors = []string{}
			if newParentID != "" {
				var parent teamDoc
				if err := s.teamsCol().FindOne(txCtx, bson.M{"teamId": newParentID}).Decode(&parent); err != nil {
					if errors.Is(err, mongo.ErrNoDocuments) {
						return api.ErrParentNotFound
					}
					return err
				}
				if slices.Contains(parent.AncestorTeamIDs, current.TeamID) {
					return api.ErrHierarchyCycle
				}
				newAncestors = append(newAncestors, parent.AncestorTeamIDs...)
				newAncestors = append(newAncestors, parent.TeamID)
			}
			set["parentTeamId"] = newParentID
			set["ancestorTeamIds"] = newAncestors
		}
		err := s.teamsCol().FindOneAndUpdate(
			txCtx,
			bson.M{"teamId": in.TeamID},
			bson.M{"$set": set},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&updated)
		if err != nil {
			return err
		}
		if reparent {
			// Cascade ancestor chain updates to all descendant teams.
			cur, err := s.teamsCol().Find(txCtx, bson.M{"ancestorTeamIds": current.TeamID})
			if err != nil {
				return err
			}
			var descendants []teamDoc
			for cur.Next(txCtx) {
				var d teamDoc
				if err := cur.Decode(&d); err != nil {
					_ = cur.Close(txCtx) // best-effort release after read completes or aborts
					return err
				}
				descendants = append(descendants, d)
			}
			_ = cur.Close(txCtx) // best-effort release after read completes or aborts
			for _, d := range descendants {
				idx := slices.Index(d.AncestorTeamIDs, current.TeamID)
				if idx < 0 {
					continue
				}
				rebuilt := make([]string, 0, len(newAncestors)+len(d.AncestorTeamIDs)-idx)
				rebuilt = append(rebuilt, newAncestors...)
				rebuilt = append(rebuilt, d.AncestorTeamIDs[idx:]...)
				if _, err := s.teamsCol().UpdateOne(txCtx, bson.M{"teamId": d.TeamID}, bson.M{
					"$set": bson.M{"ancestorTeamIds": rebuilt, "updatedAt": in.Now},
				}); err != nil {
					return err
				}
			}
			if err := s.bumpEpoch(txCtx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.Team{}, err
	}
	s.invalidateCache("")
	return toTeam(updated), nil
}

func (s *Store) DeleteTeam(ctx context.Context, teamID string, _ int64) error {
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		var doc teamDoc
		if err := s.teamsCol().FindOne(txCtx, bson.M{"teamId": teamID}).Decode(&doc); err != nil {
			if errors.Is(err, mongo.ErrNoDocuments) {
				return api.ErrNotFound
			}
			return err
		}
		childCount, err := s.teamsCol().CountDocuments(txCtx, bson.M{"parentTeamId": teamID}, options.Count().SetLimit(1))
		if err != nil {
			return err
		}
		if childCount > 0 {
			return api.ErrHasChildTeams
		}
		if _, err := s.membersCol().DeleteMany(txCtx, bson.M{"teamId": teamID}); err != nil {
			return err
		}
		if _, err := s.teamsCol().DeleteOne(txCtx, bson.M{"teamId": teamID}); err != nil {
			return err
		}
		return s.bumpEpoch(txCtx)
	})
	if err != nil {
		return err
	}
	s.invalidateCache("")
	return nil
}

func (s *Store) UpsertMember(ctx context.Context, teamID, accountID, role, actorID string, now int64) (api.Member, error) {
	if role == "" {
		role = api.RoleMember
	}
	if !teams.ValidRole(role) || strings.TrimSpace(accountID) == "" {
		return api.Member{}, api.ErrInvalidInput
	}
	var out api.Member
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		if err := s.teamsCol().FindOne(txCtx, bson.M{"teamId": teamID}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err(); err != nil {
			if errors.Is(err, mongo.ErrNoDocuments) {
				return api.ErrNotFound
			}
			return err
		}
		res, err := s.membersCol().UpdateOne(
			txCtx,
			bson.M{"teamId": teamID, "accountId": accountID},
			bson.M{
				"$set": bson.M{"role": role, "addedBy": actorID, "addedAt": now},
				"$setOnInsert": bson.M{"teamId": teamID, "accountId": accountID},
			},
			options.UpdateOne().SetUpsert(true),
		)
		if err != nil {
			return err
		}
		if res.UpsertedCount > 0 {
			if _, err := s.teamsCol().UpdateOne(txCtx, bson.M{"teamId": teamID}, bson.M{
				"$inc": bson.M{"memberCount": int64(1)},
				"$set": bson.M{"updatedAt": now},
			}); err != nil {
				return err
			}
		}
		if err := s.bumpEpoch(txCtx); err != nil {
			return err
		}
		out = api.Member{
			TeamID:    teamID,
			AccountID: accountID,
			Role:      role,
			AddedBy:   actorID,
			AddedAt:   now,
		}
		return nil
	})
	if err != nil {
		return api.Member{}, err
	}
	s.invalidateCache(accountID)
	return out, nil
}

func (s *Store) RemoveMember(ctx context.Context, teamID, accountID string, now int64) error {
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		res, err := s.membersCol().DeleteOne(txCtx, bson.M{"teamId": teamID, "accountId": accountID})
		if err != nil {
			return err
		}
		if res.DeletedCount == 0 {
			return api.ErrMemberNotFound
		}
		if _, err := s.teamsCol().UpdateOne(txCtx, bson.M{"teamId": teamID}, bson.A{
			bson.M{"$set": bson.M{
				"memberCount": bson.M{"$max": bson.A{int64(0), bson.M{"$subtract": bson.A{"$memberCount", int64(1)}}}},
				"updatedAt":   now,
			}},
		}); err != nil {
			return err
		}
		return s.bumpEpoch(txCtx)
	})
	if err != nil {
		return err
	}
	s.invalidateCache(accountID)
	return nil
}

func (s *Store) ListMembers(ctx context.Context, teamID string, page, pageSize int) ([]api.Member, int64, error) {
	if err := s.teamsCol().FindOne(ctx, bson.M{"teamId": teamID}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err(); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, 0, api.ErrNotFound
		}
		return nil, 0, err
	}
	filter := bson.M{"teamId": teamID}
	total, err := s.membersCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := s.membersCol().Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "addedAt", Value: 1}, {Key: "accountId", Value: 1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.Member, 0, pageSize)
	for cur.Next(ctx) {
		var d memberDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		out = append(out, api.Member{
			TeamID:    d.TeamID,
			AccountID: d.AccountID,
			Role:      d.Role,
			AddedBy:   d.AddedBy,
			AddedAt:   d.AddedAt,
		})
	}
	return out, total, cur.Err()
}

func (s *Store) GetMemberRole(ctx context.Context, teamID, accountID string) (string, bool, error) {
	var d memberDoc
	err := s.membersCol().FindOne(ctx, bson.M{"teamId": teamID, "accountId": accountID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return d.Role, true, nil
}

func (s *Store) ListAccountTeams(ctx context.Context, accountID string) ([]api.Team, []api.Member, error) {
	cur, err := s.membersCol().Find(ctx, bson.M{"accountId": accountID})
	if err != nil {
		return nil, nil, err
	}
	defer cur.Close(ctx)
	var members []api.Member
	teamIDs := make([]string, 0)
	for cur.Next(ctx) {
		var d memberDoc
		if err := cur.Decode(&d); err != nil {
			return nil, nil, err
		}
		members = append(members, api.Member{
			TeamID:    d.TeamID,
			AccountID: d.AccountID,
			Role:      d.Role,
			AddedBy:   d.AddedBy,
			AddedAt:   d.AddedAt,
		})
		teamIDs = append(teamIDs, d.TeamID)
	}
	if err := cur.Err(); err != nil {
		return nil, nil, err
	}
	if len(teamIDs) == 0 {
		return []api.Team{}, []api.Member{}, nil
	}
	tcur, err := s.teamsCol().Find(ctx, bson.M{"teamId": bson.M{"$in": teamIDs}})
	if err != nil {
		return nil, nil, err
	}
	defer tcur.Close(ctx)
	out := make([]api.Team, 0, len(teamIDs))
	for tcur.Next(ctx) {
		var d teamDoc
		if err := tcur.Decode(&d); err != nil {
			return nil, nil, err
		}
		out = append(out, toTeam(d))
	}
	return out, members, tcur.Err()
}

func (s *Store) ResolveAccountTeams(ctx context.Context, accountID string) ([]string, []string, error) {
	if accountID == "" {
		return nil, nil, nil
	}
	res, err := hotcache.GetOrLoad(ctx, s.cache, "m:"+accountID, func(loadCtx context.Context) (cachedMembership, error) {
		cur, err := s.membersCol().Find(loadCtx, bson.M{"accountId": accountID}, options.Find().SetProjection(bson.M{"teamId": 1}))
		if err != nil {
			return cachedMembership{}, err
		}
		defer cur.Close(loadCtx)
		direct := make([]string, 0)
		for cur.Next(loadCtx) {
			var row struct {
				TeamID string `bson:"teamId"`
			}
			if err := cur.Decode(&row); err != nil {
				return cachedMembership{}, err
			}
			if row.TeamID != "" && !slices.Contains(direct, row.TeamID) {
				direct = append(direct, row.TeamID)
			}
		}
		if err := cur.Err(); err != nil {
			return cachedMembership{}, err
		}
		if len(direct) == 0 {
			return cachedMembership{}, nil
		}
		effectiveSet := make(map[string]struct{}, len(direct)*2)
		for _, id := range direct {
			effectiveSet[id] = struct{}{}
		}
		tcur, err := s.teamsCol().Find(loadCtx, bson.M{"teamId": bson.M{"$in": direct}}, options.Find().SetProjection(bson.M{"ancestorTeamIds": 1}))
		if err != nil {
			return cachedMembership{}, err
		}
		defer tcur.Close(loadCtx)
		for tcur.Next(loadCtx) {
			var row struct {
				Ancestors []string `bson:"ancestorTeamIds"`
			}
			if err := tcur.Decode(&row); err != nil {
				return cachedMembership{}, err
			}
			for _, anc := range row.Ancestors {
				if anc != "" {
					effectiveSet[anc] = struct{}{}
				}
			}
		}
		if err := tcur.Err(); err != nil {
			return cachedMembership{}, err
		}
		effective := make([]string, 0, len(effectiveSet))
		for id := range effectiveSet {
			effective = append(effective, id)
		}
		slices.Sort(direct)
		slices.Sort(effective)
		return cachedMembership{Direct: direct, Effective: effective}, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return slices.Clone(res.Direct), slices.Clone(res.Effective), nil
}

func (s *Store) BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]api.TeamSummary, error) {
	out := make(map[string]api.TeamSummary, len(teamIDs))
	uniq := make([]string, 0, len(teamIDs))
	for _, id := range teamIDs {
		if id != "" && !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return out, nil
	}
	cur, err := s.teamsCol().Find(ctx, bson.M{"teamId": bson.M{"$in": uniq}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var d teamDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out[d.TeamID] = api.TeamSummary{
			TeamID:          d.TeamID,
			Slug:            d.Slug,
			Name:            d.Name,
			Kind:            d.Kind,
			ParentTeamID:    d.ParentTeamID,
			AncestorTeamIDs: slices.Clone(d.AncestorTeamIDs),
			MemberCount:     d.MemberCount,
		}
	}
	return out, cur.Err()
}

func (s *Store) CleanupAccount(ctx context.Context, accountID string, now int64) error {
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		cur, err := s.membersCol().Find(txCtx, bson.M{"accountId": accountID}, options.Find().SetProjection(bson.M{"teamId": 1}))
		if err != nil {
			return err
		}
		var teamIDs []string
		for cur.Next(txCtx) {
			var row struct {
				TeamID string `bson:"teamId"`
			}
			if err := cur.Decode(&row); err == nil && row.TeamID != "" {
				teamIDs = append(teamIDs, row.TeamID)
			}
		}
		_ = cur.Close(txCtx) // best-effort release after read completes or aborts
		if len(teamIDs) == 0 {
			return nil
		}
		if _, err := s.membersCol().DeleteMany(txCtx, bson.M{"accountId": accountID}); err != nil {
			return err
		}
		for _, tid := range teamIDs {
			_, _ = s.teamsCol().UpdateOne(txCtx, bson.M{"teamId": tid}, bson.A{
				bson.M{"$set": bson.M{
					"memberCount": bson.M{"$max": bson.A{int64(0), bson.M{"$subtract": bson.A{"$memberCount", int64(1)}}}},
					"updatedAt":   now,
				}},
			})
		}
		return s.bumpEpoch(txCtx)
	})
	if err != nil {
		return err
	}
	s.invalidateCache(accountID)
	return nil
}

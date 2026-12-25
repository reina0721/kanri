package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/teams"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID                  = "domains.teams"
	colTeams                 = "org_teams"
	colTeamMembers           = "org_team_members"
	colTeamState             = "org_team_state"
	colReportingLines        = "org_reporting_lines"
	epochDocID               = "membership_epoch"
	cacheTTL                 = 30 * time.Second
	membershipInvalidChannel = "teams:membership-invalidated"
)

type membershipInvalidMsg struct {
	AccountID string `json:"accountId,omitempty"`
	PurgeAll  bool   `json:"purgeAll,omitempty"`
}

type teamDoc struct {
	TeamID                string   `ds:"teamId"`
	Slug                  string   `ds:"slug"`
	Name                  string   `ds:"name"`
	Description           string   `ds:"description,omitempty"`
	Kind                  string   `ds:"kind"`
	ParentTeamID          string   `ds:"parentTeamId"`
	AncestorTeamIDs       []string `ds:"ancestorTeamIds"`
	LeadAccountID         string   `ds:"leadAccountId,omitempty"`
	DeniedRBACPermissions []string `ds:"deniedRbacPermissions,omitempty"`
	MemberCount           int64    `ds:"memberCount"`
	ExternalID            string   `ds:"externalId,omitempty"`
	Source                string   `ds:"source,omitempty"`
	CreatedBy             string   `ds:"createdBy"`
	CreatedAt             int64    `ds:"createdAt"`
	UpdatedAt             int64    `ds:"updatedAt"`
}

type reportingLineDoc struct {
	AccountID          string   `ds:"accountId"`
	ManagerAccountID   string   `ds:"managerAccountId,omitempty"`
	AncestorManagerIDs []string `ds:"ancestorManagerIds"`
	PrimaryTeamID      string   `ds:"primaryTeamId,omitempty"`
	UpdatedBy          string   `ds:"updatedBy,omitempty"`
	UpdatedAt          int64    `ds:"updatedAt"`
}

type memberDoc struct {
	TeamID    string `ds:"teamId"`
	AccountID string `ds:"accountId"`
	Role      string `ds:"role"`
	AddedBy   string `ds:"addedBy"`
	AddedAt   int64  `ds:"addedAt"`
}

type epochDoc struct {
	ID    string `ds:"_id"`
	Epoch int64  `ds:"epoch"`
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
	denied := d.DeniedRBACPermissions
	if denied == nil {
		denied = []string{}
	}
	return api.Team{
		TeamID:                d.TeamID,
		Slug:                  d.Slug,
		Name:                  d.Name,
		Description:           d.Description,
		Kind:                  d.Kind,
		ParentTeamID:          d.ParentTeamID,
		AncestorTeamIDs:       anc,
		LeadAccountID:         d.LeadAccountID,
		DeniedRBACPermissions: denied,
		MemberCount:           d.MemberCount,
		CreatedBy:             d.CreatedBy,
		CreatedAt:             d.CreatedAt,
		UpdatedAt:             d.UpdatedAt,
	}
}

// Schemas declares all collections and indexes owned by domains.teams.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colTeams,
			Indexes: []datastore.IndexSpec{
				{Name: "teamId_unique", Keys: []datastore.IndexKey{{Field: "teamId"}}, Unique: true},
				{Name: "slug_unique", Keys: []datastore.IndexKey{{Field: "slug"}}, Unique: true},
				{Name: "parent_name", Keys: []datastore.IndexKey{{Field: "parentTeamId"}, {Field: "name"}}},
				{Name: "ancestor_team_ids", Keys: []datastore.IndexKey{{Field: "ancestorTeamIds"}}, Multikey: true},
				{Name: "lead_account_id", Keys: []datastore.IndexKey{{Field: "leadAccountId"}}},
			},
		},
		{
			Collection: colTeamMembers,
			Indexes: []datastore.IndexSpec{
				{Name: "team_account_unique", Keys: []datastore.IndexKey{{Field: "teamId"}, {Field: "accountId"}}, Unique: true},
				{Name: "account_team", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "teamId"}}},
			},
		},
		{
			Collection: colReportingLines,
			Indexes: []datastore.IndexSpec{
				{Name: "reporting_account_unique", Keys: []datastore.IndexKey{{Field: "accountId"}}, Unique: true},
				{Name: "reporting_manager_idx", Keys: []datastore.IndexKey{{Field: "managerAccountId"}}},
				{Name: "reporting_ancestors_multikey", Keys: []datastore.IndexKey{{Field: "ancestorManagerIds"}}, Multikey: true},
				{Name: "reporting_primary_team_idx", Keys: []datastore.IndexKey{{Field: "primaryTeamId"}}},
			},
		},
		{
			Collection: colTeamState,
		},
	}
}

// Descriptor registers domains.teams on the default Data datastore role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "org",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colTeams, colTeamMembers, colReportingLines, colTeamState},
		Order:       40,
	}.WithSchemas(Schemas(), nil)
}

type Store struct {
	handle datastore.Handle
	cache  hotcache.Namespace
	clock  clock.Source
	broker realtime.Broker
}

func New(handle datastore.Handle, factory hotcache.Factory, clk clock.Source) (*Store, error) {
	return NewWithBroker(handle, factory, clk, nil)
}

func NewWithBroker(handle datastore.Handle, factory hotcache.Factory, clk clock.Source, broker realtime.Broker) (*Store, error) {
	s := &Store{handle: handle, clock: clk, broker: broker}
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

// Unit subscribes to cross-node team membership invalidations so ACL evaluation
// across replicas observes membership changes immediately instead of waiting 30s.
func (s *Store) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if s == nil || s.broker == nil {
				return nil
			}
			unsub, err := s.broker.Subscribe(ctx, membershipInvalidChannel, func(_ context.Context, payload []byte) {
				if s.cache == nil {
					return
				}
				var msg membershipInvalidMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll || msg.AccountID == "" {
					s.cache.Purge()
					return
				}
				s.cache.Delete("m:" + msg.AccountID)
				s.cache.Delete("orgctx:" + msg.AccountID)
				s.cache.Delete("epoch")
			})
			if err != nil {
				return err
			}
			return res.Defer("teams-membership-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

func (s *Store) bumpEpoch(ctx context.Context, st datastore.Store) error {
	_, err := st.Collection(colTeamState).UpdateOne(
		ctx,
		datastore.Eq("_id", epochDocID),
		datastore.NewUpdate().Inc("epoch", int64(1)),
		datastore.WithUpsert(true),
	)
	return err
}

func (s *Store) decrementMemberCount(ctx context.Context, st datastore.Store, teamID string, now int64) error {
	col := st.Collection(colTeams)
	matched, err := col.UpdateOne(
		ctx,
		datastore.And(datastore.Eq("teamId", teamID), datastore.Gt("memberCount", int64(0))),
		datastore.NewUpdate().Inc("memberCount", int64(-1)).Set("updatedAt", now),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		_, err = col.UpdateOne(
			ctx,
			datastore.Eq("teamId", teamID),
			datastore.NewUpdate().Set("memberCount", int64(0)).Set("updatedAt", now),
		)
	}
	return err
}

// PurgeCaches clears all cached membership and epoch entries (e.g. on live store switch).
func (s *Store) PurgeCaches() {
	s.invalidateCache("")
}

func (s *Store) invalidateCache(accountID string) {
	if s.cache != nil {
		if accountID == "" {
			s.cache.Purge()
		} else {
			s.cache.Delete("m:" + accountID)
			s.cache.Delete("orgctx:" + accountID)
			s.cache.Delete("epoch")
		}
	}
	if s.broker != nil {
		msg := membershipInvalidMsg{AccountID: accountID, PurgeAll: accountID == ""}
		if raw, err := json.Marshal(msg); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node team membership invalidation; local cache is already evicted.
			_ = s.broker.Publish(pubCtx, membershipInvalidChannel, raw)
			cancel()
		}
	}
}

func (s *Store) MembershipEpoch(ctx context.Context) (int64, error) {
	return hotcache.GetOrLoad(ctx, s.cache, "epoch", func(loadCtx context.Context) (int64, error) {
		st, err := s.store()
		if err != nil {
			return 0, err
		}
		var doc epochDoc
		found, err := st.Collection(colTeamState).FindOne(loadCtx, datastore.Eq("_id", epochDocID), &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return 0, err
		}
		if !found {
			return 0, nil
		}
		return doc.Epoch, nil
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
	deniedPerms, ok := teams.NormalizeDeniedPermissions(in.DeniedRBACPermissions)
	if !ok {
		return api.Team{}, api.ErrInvalidInput
	}
	leadAccountID := strings.TrimSpace(in.LeadAccountID)
	id, err := teams.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Team{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Team{}, err
	}
	var created teamDoc
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		teamsCol := st.Collection(colTeams)
		ancestors := []string{}
		parentID := strings.TrimSpace(in.ParentTeamID)
		if parentID != "" {
			var parent teamDoc
			found, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", parentID), &parent, datastore.WithOnePrimaryRead())
			if err != nil {
				return err
			}
			if !found {
				return api.ErrParentNotFound
			}
			ancestors = append(ancestors, parent.AncestorTeamIDs...)
			ancestors = append(ancestors, parent.TeamID)
		}
		if in.MaxDepth > 0 && len(ancestors)+1 > in.MaxDepth {
			return api.ErrHierarchyDepth
		}
		memberCount := int64(0)
		if leadAccountID != "" {
			memberCount = 1
		}
		doc := teamDoc{
			TeamID:                id,
			Slug:                  slug,
			Name:                  name,
			Description:           desc,
			Kind:                  kind,
			ParentTeamID:          parentID,
			AncestorTeamIDs:       ancestors,
			LeadAccountID:         leadAccountID,
			DeniedRBACPermissions: deniedPerms,
			MemberCount:           memberCount,
			CreatedBy:             in.ActorID,
			CreatedAt:             in.Now,
			UpdatedAt:             in.Now,
		}
		if err := teamsCol.Insert(txCtx, doc); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ErrSlugTaken
			}
			return err
		}
		if leadAccountID != "" {
			if err := st.Collection(colTeamMembers).Insert(txCtx, memberDoc{
				TeamID:    id,
				AccountID: leadAccountID,
				Role:      api.RoleOwner,
				AddedBy:   in.ActorID,
				AddedAt:   in.Now,
			}); err != nil {
				return err
			}
		}
		if err := s.bumpEpoch(txCtx, st); err != nil {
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
	st, err := s.store()
	if err != nil {
		return api.Team{}, err
	}
	var doc teamDoc
	found, err := st.Collection(colTeams).FindOne(ctx, datastore.Eq("teamId", teamID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Team{}, err
	}
	if !found {
		return api.Team{}, api.ErrNotFound
	}
	return toTeam(doc), nil
}

func (s *Store) ListTeams(ctx context.Context, kind string, parentTeamID *string, page, pageSize int) ([]api.Team, int64, error) {
	return s.SearchTeams(ctx, api.TeamSearchFilter{
		Kind:         kind,
		ParentTeamID: parentTeamID,
		Page:         page,
		PageSize:     pageSize,
	})
}

func (s *Store) SearchTeams(ctx context.Context, f api.TeamSearchFilter) ([]api.Team, int64, error) {
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	var filters []datastore.Filter
	if f.Kind != "" {
		filters = append(filters, datastore.Eq("kind", f.Kind))
	}
	if f.ParentTeamID != nil {
		if *f.ParentTeamID == "" {
			filters = append(filters, datastore.Or(
				datastore.Eq("parentTeamId", ""),
				datastore.Exists("parentTeamId", false),
			))
		} else {
			filters = append(filters, datastore.Eq("parentTeamId", *f.ParentTeamID))
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		filters = append(filters, datastore.Or(
			datastore.ContainsFold("name", q),
			datastore.ContainsFold("slug", q),
			datastore.ContainsFold("description", q),
		))
	}
	filter := datastore.And(filters...)
	col := st.Collection(colTeams)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[teamDoc](ctx, col, filter,
		datastore.WithSort(datastore.Asc("name"), datastore.Asc("teamId")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.Team, 0, len(docs))
	for _, doc := range docs {
		out = append(out, toTeam(doc))
	}
	return out, total, nil
}

func (s *Store) UpdateTeam(ctx context.Context, in api.UpdateTeamInput) (api.Team, error) {
	st, err := s.store()
	if err != nil {
		return api.Team{}, err
	}
	var updated teamDoc
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		teamsCol := st.Collection(colTeams)
		var current teamDoc
		found, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", in.TeamID), &current, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		upd := datastore.NewUpdate().Set("updatedAt", in.Now)
		if in.Slug != nil {
			sl := teams.NormalizeSlug(*in.Slug)
			if !teams.ValidSlug(sl) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("slug", sl)
		}
		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if !teams.ValidName(n) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("name", n)
		}
		if in.Description != nil {
			d := strings.TrimSpace(*in.Description)
			if !teams.ValidDescription(d) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("description", d)
		}
		if in.Kind != nil {
			if !teams.ValidKind(*in.Kind) {
				return api.ErrInvalidInput
			}
			upd = upd.Set("kind", *in.Kind)
		}
		var newLeadID string
		setLead := false
		if in.ClearLead {
			upd = upd.Set("leadAccountId", "")
		} else if in.LeadAccountID != nil {
			newLeadID = strings.TrimSpace(*in.LeadAccountID)
			upd = upd.Set("leadAccountId", newLeadID)
			if newLeadID != "" {
				setLead = true
			}
		}
		ceilingChanged := false
		if in.HasDeniedRBACPermissions {
			normDenied, ok := teams.NormalizeDeniedPermissions(in.DeniedRBACPermissions)
			if !ok {
				return api.ErrInvalidInput
			}
			upd = upd.Set("deniedRbacPermissions", normDenied)
			ceilingChanged = true
		}
		reparent := in.ClearParent || in.ParentTeamID != nil
		var newAncestors []string
		var descendants []teamDoc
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
				pFound, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", newParentID), &parent, datastore.WithOnePrimaryRead())
				if err != nil {
					return err
				}
				if !pFound {
					return api.ErrParentNotFound
				}
				if slices.Contains(parent.AncestorTeamIDs, current.TeamID) {
					return api.ErrHierarchyCycle
				}
				newAncestors = append(newAncestors, parent.AncestorTeamIDs...)
				newAncestors = append(newAncestors, parent.TeamID)
			}
			descendants, err = datastore.FindAll[teamDoc](
				txCtx,
				teamsCol,
				datastore.ArrayContains("ancestorTeamIds", current.TeamID),
				datastore.WithPrimaryRead(),
			)
			if err != nil {
				return err
			}
			if in.MaxDepth > 0 {
				if len(newAncestors)+1 > in.MaxDepth {
					return api.ErrHierarchyDepth
				}
				for _, d := range descendants {
					idx := slices.Index(d.AncestorTeamIDs, current.TeamID)
					if idx < 0 {
						continue
					}
					if len(newAncestors)+(len(d.AncestorTeamIDs)-idx)+1 > in.MaxDepth {
						return api.ErrHierarchyDepth
					}
				}
			}
			upd = upd.Set("parentTeamId", newParentID).Set("ancestorTeamIds", newAncestors)
		}
		found, err = teamsCol.FindOneAndUpdate(
			txCtx,
			datastore.Eq("teamId", in.TeamID),
			upd,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ErrSlugTaken
			}
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		if setLead {
			membersCol := st.Collection(colTeamMembers)
			mFilter := datastore.And(datastore.Eq("teamId", in.TeamID), datastore.Eq("accountId", newLeadID))
			matched, mErr := membersCol.UpdateOne(txCtx, mFilter, datastore.NewUpdate().Set("role", api.RoleOwner))
			if mErr != nil {
				return mErr
			}
			if matched == 0 {
				if mErr := membersCol.Insert(txCtx, memberDoc{
					TeamID:    in.TeamID,
					AccountID: newLeadID,
					Role:      api.RoleOwner,
					AddedAt:   in.Now,
				}); mErr != nil {
					return mErr
				}
				if _, mErr := teamsCol.UpdateOne(txCtx, datastore.Eq("teamId", in.TeamID), datastore.NewUpdate().Inc("memberCount", int64(1))); mErr != nil {
					return mErr
				}
				updated.MemberCount++
			}
		}
		if reparent {
			// Cascade ancestor chain updates to all descendant teams.
			for _, d := range descendants {
				idx := slices.Index(d.AncestorTeamIDs, current.TeamID)
				if idx < 0 {
					continue
				}
				rebuilt := make([]string, 0, len(newAncestors)+len(d.AncestorTeamIDs)-idx)
				rebuilt = append(rebuilt, newAncestors...)
				rebuilt = append(rebuilt, d.AncestorTeamIDs[idx:]...)
				// rtt-guard:bounded per-descendant ancestor path rewrite on team reparent
				if _, err := teamsCol.UpdateOne(
					txCtx,
					datastore.Eq("teamId", d.TeamID),
					datastore.NewUpdate().Set("ancestorTeamIds", rebuilt).Set("updatedAt", in.Now),
				); err != nil {
					return err
				}
			}
		}
		if reparent || ceilingChanged || setLead || in.ClearLead {
			if err := s.bumpEpoch(txCtx, st); err != nil {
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

func (s *Store) CountTeams(ctx context.Context) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colTeams).Count(ctx, datastore.All())
}

func (s *Store) DeleteTeam(ctx context.Context, teamID string, _ int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		teamsCol := st.Collection(colTeams)
		membersCol := st.Collection(colTeamMembers)
		var doc teamDoc
		found, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", teamID), &doc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		childCount, err := teamsCol.Count(txCtx, datastore.Eq("parentTeamId", teamID))
		if err != nil {
			return err
		}
		if childCount > 0 {
			return api.ErrHasChildTeams
		}
		if _, err := membersCol.DeleteMany(txCtx, datastore.Eq("teamId", teamID)); err != nil {
			return err
		}
		if _, err := teamsCol.DeleteOne(txCtx, datastore.Eq("teamId", teamID)); err != nil {
			return err
		}
		return s.bumpEpoch(txCtx, st)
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
	st, err := s.store()
	if err != nil {
		return api.Member{}, err
	}
	var out api.Member
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		teamsCol := st.Collection(colTeams)
		membersCol := st.Collection(colTeamMembers)
		var existingTeam teamDoc
		found, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", teamID), &existingTeam, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		memberFilter := datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("accountId", accountID))
		var existingMember memberDoc
		hadMember, fErr := membersCol.FindOne(txCtx, memberFilter, &existingMember, datastore.WithOnePrimaryRead())
		if fErr != nil {
			return fErr
		}
		if hadMember && existingMember.Role == api.RoleOwner && role != api.RoleOwner {
			ownerCount, cErr := membersCol.Count(txCtx, datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("role", api.RoleOwner)))
			if cErr != nil {
				return cErr
			}
			totalCount, tErr := membersCol.Count(txCtx, datastore.Eq("teamId", teamID))
			if tErr != nil {
				return tErr
			}
			if ownerCount <= 1 && totalCount > 1 {
				return api.ErrLastOwnerProtected
			}
		}
		matched, err := membersCol.UpdateOne(
			txCtx,
			memberFilter,
			datastore.NewUpdate().Set("role", role).Set("addedBy", actorID).Set("addedAt", now),
		)
		if err != nil {
			return err
		}
		if matched > 0 && role == api.RoleMember && existingTeam.LeadAccountID == accountID {
			// Clear stale leadAccountId when the team lead is demoted to a regular member.
			_, _ = teamsCol.UpdateOne(
				txCtx,
				datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("leadAccountId", accountID)),
				datastore.NewUpdate().Set("leadAccountId", "").Set("updatedAt", now),
			)
		}
		if matched == 0 {
			if err := membersCol.Insert(txCtx, memberDoc{
				TeamID:    teamID,
				AccountID: accountID,
				Role:      role,
				AddedBy:   actorID,
				AddedAt:   now,
			}); err != nil {
				return err
			}
			if _, err := teamsCol.UpdateOne(
				txCtx,
				datastore.Eq("teamId", teamID),
				datastore.NewUpdate().Inc("memberCount", int64(1)).Set("updatedAt", now),
			); err != nil {
				return err
			}
		}
		if err := s.bumpEpoch(txCtx, st); err != nil {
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
	st, err := s.store()
	if err != nil {
		return err
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		memberFilter := datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("accountId", accountID))
		var existingMember memberDoc
		hadMember, fErr := st.Collection(colTeamMembers).FindOne(txCtx, memberFilter, &existingMember, datastore.WithOnePrimaryRead())
		if fErr != nil {
			return fErr
		}
		if !hadMember {
			return api.ErrMemberNotFound
		}
		if existingMember.Role == api.RoleOwner {
			ownerCount, cErr := st.Collection(colTeamMembers).Count(txCtx, datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("role", api.RoleOwner)))
			if cErr != nil {
				return cErr
			}
			totalCount, tErr := st.Collection(colTeamMembers).Count(txCtx, datastore.Eq("teamId", teamID))
			if tErr != nil {
				return tErr
			}
			if ownerCount <= 1 && totalCount > 1 {
				return api.ErrLastOwnerProtected
			}
		}
		deleted, err := st.Collection(colTeamMembers).DeleteOne(
			txCtx,
			memberFilter,
		)
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrMemberNotFound
		}
		if err := s.decrementMemberCount(txCtx, st, teamID, now); err != nil {
			return err
		}
		// Keep org_teams.leadAccountId consistent when the department lead is removed from membership.
		_, _ = st.Collection(colTeams).UpdateOne(
			txCtx,
			datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("leadAccountId", accountID)),
			datastore.NewUpdate().Set("leadAccountId", "").Set("updatedAt", now),
		)
		return s.bumpEpoch(txCtx, st)
	})
	if err != nil {
		return err
	}
	s.invalidateCache(accountID)
	return nil
}

func (s *Store) ListMembers(ctx context.Context, teamID string, page, pageSize int) ([]api.Member, int64, error) {
	return s.SearchMembers(ctx, teamID, "", page, pageSize)
}

func (s *Store) SearchMembers(ctx context.Context, teamID, query string, page, pageSize int) ([]api.Member, int64, error) {
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	var existing teamDoc
	found, err := st.Collection(colTeams).FindOne(ctx, datastore.Eq("teamId", teamID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return nil, 0, err
	}
	if !found {
		return nil, 0, api.ErrNotFound
	}
	col := st.Collection(colTeamMembers)
	clauses := []datastore.Filter{datastore.Eq("teamId", teamID)}
	if q := strings.TrimSpace(query); q != "" {
		clauses = append(clauses, datastore.Or(
			datastore.ContainsFold("accountId", q),
			datastore.ContainsFold("role", q),
		))
	}
	filter := datastore.And(clauses...)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[memberDoc](ctx, col, filter,
		datastore.WithSort(datastore.Asc("addedAt"), datastore.Asc("accountId")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.Member, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.Member{
			TeamID:    d.TeamID,
			AccountID: d.AccountID,
			Role:      d.Role,
			AddedBy:   d.AddedBy,
			AddedAt:   d.AddedAt,
		})
	}
	return out, total, nil
}

func (s *Store) GetMemberRole(ctx context.Context, teamID, accountID string) (string, bool, error) {
	st, err := s.store()
	if err != nil {
		return "", false, err
	}
	var d memberDoc
	found, err := st.Collection(colTeamMembers).FindOne(
		ctx,
		datastore.And(datastore.Eq("teamId", teamID), datastore.Eq("accountId", accountID)),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return "", false, err
	}
	return d.Role, true, nil
}

func (s *Store) ListAccountTeams(ctx context.Context, accountID string) ([]api.Team, []api.Member, error) {
	st, err := s.store()
	if err != nil {
		return nil, nil, err
	}
	memberDocs, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.Eq("accountId", accountID),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, nil, err
	}
	members := make([]api.Member, 0, len(memberDocs))
	teamIDs := make([]string, 0, len(memberDocs))
	for _, d := range memberDocs {
		members = append(members, api.Member{
			TeamID:    d.TeamID,
			AccountID: d.AccountID,
			Role:      d.Role,
			AddedBy:   d.AddedBy,
			AddedAt:   d.AddedAt,
		})
		teamIDs = append(teamIDs, d.TeamID)
	}
	if len(teamIDs) == 0 {
		return []api.Team{}, []api.Member{}, nil
	}
	teamDocs, err := datastore.FindAll[teamDoc](
		ctx,
		st.Collection(colTeams),
		datastore.In("teamId", teamIDs...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, nil, err
	}
	out := make([]api.Team, 0, len(teamDocs))
	for _, d := range teamDocs {
		out = append(out, toTeam(d))
	}
	return out, members, nil
}

func (s *Store) ResolveAccountTeams(ctx context.Context, accountID string) ([]string, []string, error) {
	if accountID == "" {
		return nil, nil, nil
	}
	res, err := hotcache.GetOrLoad(ctx, s.cache, "m:"+accountID, func(loadCtx context.Context) (cachedMembership, error) {
		st, err := s.store()
		if err != nil {
			return cachedMembership{}, err
		}
		rows, err := datastore.FindAll[struct {
			TeamID string `json:"teamId"`
		}](
			loadCtx,
			st.Collection(colTeamMembers),
			datastore.Eq("accountId", accountID),
			datastore.WithProjection("teamId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return cachedMembership{}, err
		}
		direct := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.TeamID != "" && !slices.Contains(direct, row.TeamID) {
				direct = append(direct, row.TeamID)
			}
		}
		if len(direct) == 0 {
			return cachedMembership{}, nil
		}
		effectiveSet := make(map[string]struct{}, len(direct)*2)
		for _, id := range direct {
			effectiveSet[id] = struct{}{}
		}
		ancRows, err := datastore.FindAll[struct {
			Ancestors []string `json:"ancestorTeamIds"`
		}](
			loadCtx,
			st.Collection(colTeams),
			datastore.In("teamId", direct...),
			datastore.WithProjection("ancestorTeamIds"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return cachedMembership{}, err
		}
		for _, row := range ancRows {
			for _, anc := range row.Ancestors {
				if anc != "" {
					effectiveSet[anc] = struct{}{}
				}
			}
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
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[teamDoc](
		ctx,
		st.Collection(colTeams),
		datastore.In("teamId", uniq...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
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
	return out, nil
}

// BatchAccountTeams resolves direct organization/department/group summaries for a batch of accounts
// using two bounded IN queries (zero N+1 lookups).
func (s *Store) BatchAccountTeams(ctx context.Context, accountIDs []string) (map[string][]api.TeamSummary, error) {
	out := make(map[string][]api.TeamSummary, len(accountIDs))
	uniqAccounts := make([]string, 0, len(accountIDs))
	for _, id := range accountIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(uniqAccounts, id) {
			uniqAccounts = append(uniqAccounts, id)
		}
	}
	if len(uniqAccounts) == 0 {
		return out, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		TeamID    string `json:"teamId"`
		AccountID string `json:"accountId"`
	}](
		ctx,
		st.Collection(colTeamMembers),
		datastore.In("accountId", uniqAccounts...),
		datastore.WithProjection("teamId", "accountId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return out, nil
	}
	teamIDs := make([]string, 0, len(rows))
	byAccount := make(map[string][]string, len(uniqAccounts))
	for _, r := range rows {
		if r.TeamID == "" || r.AccountID == "" {
			continue
		}
		if !slices.Contains(teamIDs, r.TeamID) {
			teamIDs = append(teamIDs, r.TeamID)
		}
		if !slices.Contains(byAccount[r.AccountID], r.TeamID) {
			byAccount[r.AccountID] = append(byAccount[r.AccountID], r.TeamID)
		}
	}
	summaries, err := s.BatchTeamSummaries(ctx, teamIDs)
	if err != nil {
		return nil, err
	}
	for aid, tids := range byAccount {
		list := make([]api.TeamSummary, 0, len(tids))
		for _, tid := range tids {
			if sum, ok := summaries[tid]; ok {
				list = append(list, sum)
			}
		}
		slices.SortFunc(list, func(a, b api.TeamSummary) int {
			if c := strings.Compare(a.Name, b.Name); c != 0 {
				return c
			}
			return strings.Compare(a.TeamID, b.TeamID)
		})
		out[aid] = list
	}
	return out, nil
}

// ValidateTeamsExist normalizes teamIDs and verifies every requested organization/department/group exists.
func (s *Store) ValidateTeamsExist(ctx context.Context, teamIDs []string) ([]string, error) {
	uniq := make([]string, 0, len(teamIDs))
	for _, raw := range teamIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return nil, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		TeamID string `ds:"teamId"`
	}](
		ctx,
		st.Collection(colTeams),
		datastore.In("teamId", uniq...),
		datastore.WithProjection("teamId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(uniq) {
		return nil, api.ErrNotFound
	}
	return uniq, nil
}

// AssignAccountTeams idempotently assigns accountID to all specified teams in a single transaction,
// updating member counts and bumping the global membership epoch without loop queries.
func (s *Store) AssignAccountTeams(ctx context.Context, accountID string, teamIDs []string, role, actorID string, now int64) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return api.ErrInvalidInput
	}
	if role == "" {
		role = api.RoleMember
	}
	if !teams.ValidRole(role) {
		return api.ErrInvalidInput
	}
	uniq := make([]string, 0, len(teamIDs))
	for _, raw := range teamIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		teamsCol := st.Collection(colTeams)
		membersCol := st.Collection(colTeamMembers)
		foundTeams, err := datastore.FindAll[struct {
			TeamID string `ds:"teamId"`
		}](
			txCtx,
			teamsCol,
			datastore.In("teamId", uniq...),
			datastore.WithProjection("teamId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		if len(foundTeams) != len(uniq) {
			return api.ErrNotFound
		}
		existingRows, err := datastore.FindAll[memberDoc](
			txCtx,
			membersCol,
			datastore.And(datastore.Eq("accountId", accountID), datastore.In("teamId", uniq...)),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		existingSet := make(map[string]struct{}, len(existingRows))
		for _, row := range existingRows {
			existingSet[row.TeamID] = struct{}{}
		}
		addedIDs := make([]string, 0, len(uniq))
		existingIDs := make([]string, 0, len(existingRows))
		toInsert := make([]any, 0, len(uniq))
		for _, tid := range uniq {
			if _, ok := existingSet[tid]; ok {
				existingIDs = append(existingIDs, tid)
				continue
			}
			addedIDs = append(addedIDs, tid)
			toInsert = append(toInsert, memberDoc{
				TeamID:    tid,
				AccountID: accountID,
				Role:      role,
				AddedBy:   actorID,
				AddedAt:   now,
			})
		}
		if len(existingIDs) > 0 {
			if _, err := membersCol.UpdateMany(
				txCtx,
				datastore.And(datastore.Eq("accountId", accountID), datastore.In("teamId", existingIDs...)),
				datastore.NewUpdate().Set("role", role).Set("addedBy", actorID).Set("addedAt", now),
			); err != nil {
				return err
			}
		}
		if len(toInsert) > 0 {
			if err := datastore.InsertBatch(txCtx, st, colTeamMembers, toInsert); err != nil {
				return err
			}
			if _, err := teamsCol.UpdateMany(
				txCtx,
				datastore.In("teamId", addedIDs...),
				datastore.NewUpdate().Inc("memberCount", int64(1)).Set("updatedAt", now),
			); err != nil {
				return err
			}
		}
		return s.bumpEpoch(txCtx, st)
	})
	if err != nil {
		return err
	}
	s.invalidateCache(accountID)
	return nil
}

func (s *Store) CleanupAccount(ctx context.Context, accountID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	changed := false
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		membersCol := st.Collection(colTeamMembers)
		rows, err := datastore.FindAll[struct {
			TeamID string `ds:"teamId"`
		}](
			txCtx,
			membersCol,
			datastore.Eq("accountId", accountID),
			datastore.WithProjection("teamId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		var teamIDs []string
		for _, row := range rows {
			if row.TeamID != "" {
				teamIDs = append(teamIDs, row.TeamID)
			}
		}
		if len(teamIDs) > 0 {
			if _, err := membersCol.DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
				return err
			}
			for _, tid := range teamIDs {
				_ = s.decrementMemberCount(txCtx, st, tid, now)
			}
			changed = true
		}
		// Clear leadAccountId on any teams led by this account.
		if matched, lErr := st.Collection(colTeams).UpdateMany(
			txCtx,
			datastore.Eq("leadAccountId", accountID),
			datastore.NewUpdate().Set("leadAccountId", "").Set("updatedAt", now),
		); lErr == nil && matched > 0 {
			changed = true
		}
		// Reassign direct reports to the departing manager's manager (or clear) and remove own reporting record.
		rlChanged, rlErr := s.cleanupAccountReportingLineTx(txCtx, st, accountID, now)
		if rlErr != nil {
			return rlErr
		}
		if rlChanged {
			changed = true
		}
		if changed {
			return s.bumpEpoch(txCtx, st)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if changed {
		s.invalidateCache("")
	}
	return nil
}

// ListTeamMemberAccountIDs returns deduplicated account IDs belonging to teamID
// (and optionally all descendant teams via ancestorTeamIds).
func (s *Store) ListTeamMemberAccountIDs(ctx context.Context, teamID string, includeDescendants bool) ([]string, error) {
	tid := strings.TrimSpace(teamID)
	if tid == "" {
		return nil, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	targetTeamIDs := []string{tid}
	if includeDescendants {
		descRows, err := datastore.FindAll[struct {
			TeamID string `ds:"teamId"`
		}](
			ctx,
			st.Collection(colTeams),
			datastore.ArrayContains("ancestorTeamIds", tid),
			datastore.WithProjection("teamId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, err
		}
		for _, r := range descRows {
			if r.TeamID != "" && !slices.Contains(targetTeamIDs, r.TeamID) {
				targetTeamIDs = append(targetTeamIDs, r.TeamID)
			}
		}
	}
	memberRows, err := datastore.FindAll[struct {
		AccountID string `ds:"accountId"`
	}](
		ctx,
		st.Collection(colTeamMembers),
		datastore.In("teamId", targetTeamIDs...),
		datastore.WithProjection("accountId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(memberRows))
	out := make([]string, 0, len(memberRows))
	for _, r := range memberRows {
		if r.AccountID == "" {
			continue
		}
		if _, dup := seen[r.AccountID]; dup {
			continue
		}
		seen[r.AccountID] = struct{}{}
		out = append(out, r.AccountID)
	}
	return out, nil
}

// CountAccountTeams returns the number of direct team/department/organization memberships for an account.
func (s *Store) CountAccountTeams(ctx context.Context, accountID string) (int64, error) {
	if strings.TrimSpace(accountID) == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colTeamMembers).Count(ctx, datastore.Eq("accountId", accountID))
}

// BulkMutateUsersTeams applies add/remove/replace team membership updates across a bounded list of accounts.
func (s *Store) BulkMutateUsersTeams(ctx context.Context, in api.BulkUsersTeamsInput) (api.BulkUsersTeamsResult, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	switch mode {
	case "add", "remove", "replace":
	default:
		return api.BulkUsersTeamsResult{}, api.ErrInvalidInput
	}
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role == "" {
		role = api.RoleMember
	}
	if !teams.ValidRole(role) {
		return api.BulkUsersTeamsResult{}, api.ErrInvalidInput
	}
	accounts := make([]string, 0, len(in.AccountIDs))
	for _, raw := range in.AccountIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(accounts, id) {
			accounts = append(accounts, id)
		}
	}
	if len(accounts) == 0 || len(accounts) > 200 {
		return api.BulkUsersTeamsResult{}, api.ErrInvalidInput
	}
	teamIDs := make([]string, 0, len(in.TeamIDs))
	for _, raw := range in.TeamIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(teamIDs, id) {
			teamIDs = append(teamIDs, id)
		}
	}
	if (mode != "replace" && len(teamIDs) == 0) || len(teamIDs) > 50 {
		return api.BulkUsersTeamsResult{}, api.ErrInvalidInput
	}
	if len(teamIDs) > 0 {
		validated, err := s.ValidateTeamsExist(ctx, teamIDs)
		if err != nil {
			return api.BulkUsersTeamsResult{}, err
		}
		teamIDs = validated
	}
	st, err := s.store()
	if err != nil {
		return api.BulkUsersTeamsResult{}, err
	}
	res := api.BulkUsersTeamsResult{
		SucceededAccountIDs: make([]string, 0, len(accounts)),
		Failed:              []api.BulkUsersTeamsFailure{},
	}
	wantSet := make(map[string]struct{}, len(teamIDs))
	for _, tid := range teamIDs {
		wantSet[tid] = struct{}{}
	}
	txErr := st.WithinTx(ctx, func(txCtx context.Context) error {
		membersCol := st.Collection(colTeamMembers)
		teamsCol := st.Collection(colTeams)
		existing, err := datastore.FindAll[memberDoc](
			txCtx,
			membersCol,
			datastore.In("accountId", accounts...),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		existingByAcc := make(map[string]map[string]struct{}, len(accounts))
		for _, m := range existing {
			if existingByAcc[m.AccountID] == nil {
				existingByAcc[m.AccountID] = make(map[string]struct{})
			}
			existingByAcc[m.AccountID][m.TeamID] = struct{}{}
		}

		teamDelta := make(map[string]int64)
		switch mode {
		case "add":
			var toInsert []any
			for _, accID := range accounts {
				have := existingByAcc[accID]
				for _, tid := range teamIDs {
					if _, ok := have[tid]; ok {
						continue
					}
					toInsert = append(toInsert, memberDoc{
						TeamID:    tid,
						AccountID: accID,
						Role:      role,
						AddedBy:   in.ActorID,
						AddedAt:   in.Now,
					})
					teamDelta[tid]++
				}
			}
			if len(toInsert) > 0 {
				if err := datastore.InsertBatch(txCtx, st, colTeamMembers, toInsert); err != nil {
					return err
				}
			}
		case "remove":
			hasAny := false
			for _, m := range existing {
				if _, match := wantSet[m.TeamID]; match {
					teamDelta[m.TeamID]--
					hasAny = true
				}
			}
			if hasAny {
				if _, err := membersCol.DeleteMany(
					txCtx,
					datastore.And(datastore.In("accountId", accounts...), datastore.In("teamId", teamIDs...)),
				); err != nil {
					return err
				}
			}
		case "replace":
			hasDeletes := false
			for _, m := range existing {
				if _, keep := wantSet[m.TeamID]; !keep {
					teamDelta[m.TeamID]--
					hasDeletes = true
				}
			}
			if hasDeletes {
				delFilter := datastore.In("accountId", accounts...)
				if len(teamIDs) > 0 {
					delFilter = datastore.And(delFilter, datastore.Nin("teamId", teamIDs...))
				}
				if _, err := membersCol.DeleteMany(txCtx, delFilter); err != nil {
					return err
				}
			}
			var toInsert []any
			for _, accID := range accounts {
				have := existingByAcc[accID]
				for _, tid := range teamIDs {
					if _, ok := have[tid]; ok {
						continue
					}
					toInsert = append(toInsert, memberDoc{
						TeamID:    tid,
						AccountID: accID,
						Role:      role,
						AddedBy:   in.ActorID,
						AddedAt:   in.Now,
					})
					teamDelta[tid]++
				}
			}
			if len(toInsert) > 0 {
				if err := datastore.InsertBatch(txCtx, st, colTeamMembers, toInsert); err != nil {
					return err
				}
			}
		}

		// Group teams by identical non-zero delta so memberCount updates stay bounded by distinct deltas.
		byDelta := make(map[int64][]string)
		for tid, delta := range teamDelta {
			if delta != 0 {
				byDelta[delta] = append(byDelta[delta], tid)
			}
		}
		for delta, tids := range byDelta {
			// rtt-guard:bounded distinct non-zero deltas <= min(len(teamIDs), 50)
			if _, err := teamsCol.UpdateMany(
				txCtx,
				datastore.In("teamId", tids...),
				datastore.NewUpdate().Inc("memberCount", delta).Set("updatedAt", in.Now),
			); err != nil {
				return err
			}
		}
		if len(byDelta) > 0 {
			// Clamp any negative counter defensively in one query.
			_, _ = teamsCol.UpdateMany(
				txCtx,
				datastore.Lt("memberCount", int64(0)),
				datastore.NewUpdate().Set("memberCount", int64(0)),
			)
		}
		return s.bumpEpoch(txCtx, st)
	})
	if txErr != nil {
		for _, accountID := range accounts {
			res.Failed = append(res.Failed, api.BulkUsersTeamsFailure{
				AccountID: accountID,
				Code:      "teams.unavailable",
				Message:   "failed to update team memberships",
			})
		}
		return res, nil
	}
	for _, accountID := range accounts {
		s.invalidateCache(accountID)
		res.SucceededAccountIDs = append(res.SucceededAccountIDs, accountID)
	}
	return res, nil
}

// RemoveAllMembershipsForAccount removes an employee from all teams atomically, clears their
// stale department leadAccountId references, promotes direct reports, and returns how many memberships were removed.
func (s *Store) RemoveAllMembershipsForAccount(ctx context.Context, accountID string, now int64) (int64, error) {
	return s.RemoveAllMembershipsForAccountWithPolicy(ctx, accountID, true, now)
}

// RemoveAllMembershipsForAccountWithPolicy removes all team memberships for accountID and optionally
// clears department leadAccountId and re-parents direct reports in the same transaction.
func (s *Store) RemoveAllMembershipsForAccountWithPolicy(ctx context.Context, accountID string, clearLeadAndReports bool, now int64) (int64, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return 0, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var removed int64
	changed := false
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		membersCol := st.Collection(colTeamMembers)
		rows, err := datastore.FindAll[struct {
			TeamID string `ds:"teamId"`
		}](
			txCtx,
			membersCol,
			datastore.Eq("accountId", accountID),
			datastore.WithProjection("teamId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		var teamIDs []string
		for _, row := range rows {
			if row.TeamID != "" {
				teamIDs = append(teamIDs, row.TeamID)
			}
		}
		if len(teamIDs) > 0 {
			delCount, err := membersCol.DeleteMany(txCtx, datastore.Eq("accountId", accountID))
			if err != nil {
				return err
			}
			removed = delCount
			for _, tid := range teamIDs {
				_ = s.decrementMemberCount(txCtx, st, tid, now)
			}
			changed = true
		}
		if clearLeadAndReports {
			if matched, lErr := st.Collection(colTeams).UpdateMany(
				txCtx,
				datastore.Eq("leadAccountId", accountID),
				datastore.NewUpdate().Set("leadAccountId", "").Set("updatedAt", now),
			); lErr == nil && matched > 0 {
				changed = true
			}
			rlChanged, rlErr := s.cleanupAccountReportingLineTx(txCtx, st, accountID, now)
			if rlErr != nil {
				return rlErr
			}
			if rlChanged {
				changed = true
			}
		}
		if changed {
			return s.bumpEpoch(txCtx, st)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if changed {
		s.invalidateCache("")
	}
	return removed, nil
}

// ListAllTeamSummaries returns summaries for all active teams sorted by name (capped at 1000)
// for super-admin space creation pickers and governance views.
func (s *Store) ListAllTeamSummaries(ctx context.Context) ([]api.TeamSummary, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[teamDoc](
		ctx,
		st.Collection(colTeams),
		datastore.All(),
		datastore.WithSort(datastore.Asc("name"), datastore.Asc("teamId")),
		datastore.WithLimit(1000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.TeamSummary, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.TeamSummary{
			TeamID:          d.TeamID,
			Slug:            d.Slug,
			Name:            d.Name,
			Kind:            d.Kind,
			ParentTeamID:    d.ParentTeamID,
			AncestorTeamIDs: slices.Clone(d.AncestorTeamIDs),
			MemberCount:     d.MemberCount,
		})
	}
	return out, nil
}

// BatchTeamOwnerCounts returns the number of active owner-role members per teamID in one query.
func (s *Store) BatchTeamOwnerCounts(ctx context.Context, teamIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(teamIDs))
	uniq := make([]string, 0, len(teamIDs))
	for _, raw := range teamIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return out, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		TeamID string `ds:"teamId"`
	}](
		ctx,
		st.Collection(colTeamMembers),
		datastore.And(datastore.In("teamId", uniq...), datastore.Eq("role", api.RoleOwner)),
		datastore.WithProjection("teamId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.TeamID != "" {
			out[r.TeamID]++
		}
	}
	return out, nil
}

// CountSoleOwnerTeams counts how many teams have accountID as their sole owner-role member.
func (s *Store) CountSoleOwnerTeams(ctx context.Context, accountID string) (int64, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	rows, err := datastore.FindAll[struct {
		TeamID string `ds:"teamId"`
	}](
		ctx,
		st.Collection(colTeamMembers),
		datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("role", api.RoleOwner)),
		datastore.WithProjection("teamId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	tids := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.TeamID != "" && !slices.Contains(tids, r.TeamID) {
			tids = append(tids, r.TeamID)
		}
	}
	counts, err := s.BatchTeamOwnerCounts(ctx, tids)
	if err != nil {
		return 0, err
	}
	var sole int64
	for _, tid := range tids {
		if counts[tid] <= 1 {
			sole++
		}
	}
	return sole, nil
}

// BatchMutateMembers adds/updates and removes multiple members of a team in one transaction.
func (s *Store) BatchMutateMembers(ctx context.Context, teamID string, add []api.BatchMemberEntry, remove []string, actorID string, now int64) (int, int, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return 0, 0, api.ErrInvalidInput
	}
	for _, entry := range add {
		role := entry.Role
		if role == "" {
			role = api.RoleMember
		}
		if strings.TrimSpace(entry.AccountID) == "" || !teams.ValidRole(role) {
			return 0, 0, api.ErrInvalidInput
		}
	}
	st, err := s.store()
	if err != nil {
		return 0, 0, err
	}
	var addedCount, removedCount int
	touched := make([]string, 0, len(add)+len(remove))
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		addedCount = 0
		removedCount = 0
		touched = touched[:0]
		teamsCol := st.Collection(colTeams)
		membersCol := st.Collection(colTeamMembers)
		var tDoc teamDoc
		found, err := teamsCol.FindOne(txCtx, datastore.Eq("teamId", teamID), &tDoc, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		var memberDelta int64
		if len(add) > 0 {
			addByID := make(map[string]string, len(add))
			addOrder := make([]string, 0, len(add))
			for _, entry := range add {
				aid := strings.TrimSpace(entry.AccountID)
				if aid == "" {
					continue
				}
				role := entry.Role
				if role == "" {
					role = api.RoleMember
				}
				if _, seen := addByID[aid]; !seen {
					addOrder = append(addOrder, aid)
				}
				addByID[aid] = role
			}
			existingRows, err := datastore.FindAll[memberDoc](
				txCtx,
				membersCol,
				datastore.And(datastore.Eq("teamId", teamID), datastore.In("accountId", addOrder...)),
				datastore.WithPrimaryRead(),
			)
			if err != nil {
				return err
			}
			existingMap := make(map[string]memberDoc, len(existingRows))
			for _, row := range existingRows {
				existingMap[row.AccountID] = row
			}
			toInsert := make([]any, 0, len(addOrder))
			roleUpdates := map[string][]string{}
			for _, aid := range addOrder {
				role := addByID[aid]
				if _, existed := existingMap[aid]; existed {
					roleUpdates[role] = append(roleUpdates[role], aid)
				} else {
					toInsert = append(toInsert, memberDoc{
						TeamID:    teamID,
						AccountID: aid,
						Role:      role,
						AddedBy:   actorID,
						AddedAt:   now,
					})
				}
				addedCount++
				touched = append(touched, aid)
			}
			if len(toInsert) > 0 {
				if err := datastore.InsertBatch(txCtx, st, colTeamMembers, toInsert); err != nil {
					return err
				}
				memberDelta += int64(len(toInsert))
			}
			// rtt-guard:bounded grouped by distinct team role enum (at most 2-3 roles)
			for role, ids := range roleUpdates {
				if _, err := membersCol.UpdateMany(
					txCtx,
					datastore.And(datastore.Eq("teamId", teamID), datastore.In("accountId", ids...)),
					datastore.NewUpdate().Set("role", role),
				); err != nil {
					return err
				}
			}
		}
		if len(remove) > 0 {
			removeIDs := make([]string, 0, len(remove))
			for _, rawID := range remove {
				aid := strings.TrimSpace(rawID)
				if aid != "" && !slices.Contains(removeIDs, aid) {
					removeIDs = append(removeIDs, aid)
				}
			}
			if len(removeIDs) > 0 {
				deleted, err := membersCol.DeleteMany(
					txCtx,
					datastore.And(datastore.Eq("teamId", teamID), datastore.In("accountId", removeIDs...)),
				)
				if err != nil {
					return err
				}
				if deleted > 0 {
					removedCount += int(deleted)
					memberDelta -= deleted
					touched = append(touched, removeIDs...)
				}
			}
		}
		if memberDelta > 0 {
			if _, err := teamsCol.UpdateOne(
				txCtx,
				datastore.Eq("teamId", teamID),
				datastore.NewUpdate().Inc("memberCount", memberDelta).Set("updatedAt", now),
			); err != nil {
				return err
			}
		} else if memberDelta < 0 {
			matched, err := teamsCol.UpdateOne(
				txCtx,
				datastore.And(datastore.Eq("teamId", teamID), datastore.Gte("memberCount", -memberDelta)),
				datastore.NewUpdate().Inc("memberCount", memberDelta).Set("updatedAt", now),
			)
			if err != nil {
				return err
			}
			if matched == 0 {
				if _, err := teamsCol.UpdateOne(
					txCtx,
					datastore.Eq("teamId", teamID),
					datastore.NewUpdate().Set("memberCount", int64(0)).Set("updatedAt", now),
				); err != nil {
					return err
				}
			}
		}
		if addedCount > 0 || removedCount > 0 {
			return s.bumpEpoch(txCtx, st)
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	for _, aid := range touched {
		s.invalidateCache(aid)
	}
	return addedCount, removedCount, nil
}

// ResolveAccountManagers returns deduplicated owner/manager account IDs across the
// teams that accountID belongs to directly (excluding accountID itself).
func (s *Store) ResolveAccountManagers(ctx context.Context, accountID string) ([]string, error) {
	uid := strings.TrimSpace(accountID)
	if s == nil || uid == "" {
		return nil, nil
	}
	direct, _, err := s.ResolveAccountTeams(ctx, uid)
	if err != nil || len(direct) == 0 {
		return nil, err
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[memberDoc](ctx, st.Collection(colTeamMembers),
		datastore.And(
			datastore.In("teamId", direct...),
			datastore.In("role", api.RoleOwner, api.RoleManager),
		),
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		mid := strings.TrimSpace(r.AccountID)
		if mid == "" || mid == uid {
			continue
		}
		if _, dup := seen[mid]; dup {
			continue
		}
		seen[mid] = struct{}{}
		out = append(out, mid)
	}
	return out, nil
}

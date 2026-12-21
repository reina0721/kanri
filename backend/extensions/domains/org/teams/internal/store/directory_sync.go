package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

func slugifyExternal(source, externalID, name string) string {
	raw := strings.ToLower(strings.TrimSpace(source + "-" + externalID))
	if raw == "-" {
		raw = strings.ToLower(strings.TrimSpace(name))
	}
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 56 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "synced-team"
	}
	return s
}

func (s *Store) UpsertExternalTeam(ctx context.Context, in api.ExternalTeamInput) (string, error) {
	st, err := s.handle.Store()
	if err != nil {
		return "", err
	}
	extID := strings.TrimSpace(in.ExternalID)
	src := strings.TrimSpace(in.Source)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", api.ErrInvalidInput
	}
	kind := strings.TrimSpace(in.Kind)
	if kind != api.KindOrganization && kind != api.KindDepartment && kind != api.KindGroup {
		kind = api.KindDepartment
	}

	col := st.Collection(colTeams)
	if extID != "" && src != "" {
		existing, qErr := datastore.FindAll[teamDoc](ctx, col, datastore.And(datastore.Eq("source", src), datastore.Eq("externalId", extID)), datastore.WithLimit(1))
		if qErr == nil && len(existing) > 0 {
			doc := existing[0]
			if doc.Name != name || doc.Description != in.Description {
				_, _ = col.UpdateOne(ctx, datastore.Eq("teamId", doc.TeamID), datastore.NewUpdate().Set("name", name).Set("description", in.Description).Set("updatedAt", in.Now))
			}
			return doc.TeamID, nil
		}
	}

	slug := slugifyExternal(src, extID, name)
	created, err := s.CreateTeam(ctx, api.CreateTeamInput{
		Slug:        slug,
		Name:        name,
		Description: in.Description,
		Kind:        kind,
		ActorID:     in.ActorID,
		Now:         in.Now,
	})
	if err != nil {
		// Fall back to existing team with the same slug if already created earlier.
		existing, qErr := datastore.FindAll[teamDoc](ctx, col, datastore.Eq("slug", slug), datastore.WithLimit(1))
		if qErr == nil && len(existing) > 0 {
			_, _ = col.UpdateOne(ctx, datastore.Eq("teamId", existing[0].TeamID), datastore.NewUpdate().Set("externalId", extID).Set("source", src).Set("name", name).Set("updatedAt", in.Now))
			return existing[0].TeamID, nil
		}
		return "", err
	}
	if extID != "" || src != "" {
		_, _ = col.UpdateOne(ctx, datastore.Eq("teamId", created.TeamID), datastore.NewUpdate().Set("externalId", extID).Set("source", src))
	}
	return created.TeamID, nil
}

func (s *Store) SyncExternalMembers(ctx context.Context, teamID string, accountIDs []string, actorID string, now int64) error {
	desired := make(map[string]struct{}, len(accountIDs))
	for _, aid := range accountIDs {
		if trimmed := strings.TrimSpace(aid); trimmed != "" {
			desired[trimmed] = struct{}{}
			_, _ = s.UpsertMember(ctx, teamID, trimmed, api.RoleMember, actorID, now)
		}
	}
	// Reconcile removed members on the synced team across all pages (full group sync only).
	// Collect stale members before deleting so pagination offsets do not shift mid-iteration.
	// Use pageSize=100 to match ListMembers/SearchMembers upper bound without silent clamping.
	const pageSize = 100
	var toRemove []string
	var seen int64
	for page := 1; ; page++ {
		existing, total, err := s.ListMembers(ctx, teamID, page, pageSize)
		if err != nil {
			return err
		}
		if len(existing) == 0 {
			break
		}
		for _, m := range existing {
			if _, keep := desired[m.AccountID]; !keep {
				toRemove = append(toRemove, m.AccountID)
			}
		}
		seen += int64(len(existing))
		if seen >= total || len(existing) < pageSize {
			break
		}
	}
	for _, aid := range toRemove {
		// Best-effort member removal during reconciliation; concurrent removals are benign.
		_ = s.RemoveMember(ctx, teamID, aid, now)
	}
	return nil
}

// EnsureExternalMember idempotently adds accountID to teamID without touching peer members
// (preserves existing role if already a member; safe for single-user interactive SSO/LDAP login).
func (s *Store) EnsureExternalMember(ctx context.Context, teamID, accountID, actorID string, now int64) error {
	teamID = strings.TrimSpace(teamID)
	accountID = strings.TrimSpace(accountID)
	if teamID == "" || accountID == "" {
		return api.ErrInvalidInput
	}
	if _, exists, err := s.GetMemberRole(ctx, teamID, accountID); err == nil && exists {
		return nil
	}
	_, err := s.UpsertMember(ctx, teamID, accountID, api.RoleMember, actorID, now)
	return err
}

// SyncReportingManager updates an employee's direct manager from external directory sync (SCIM/LDAP),
// preserving existing primaryTeamId and enforcing cycle protection.
func (s *Store) SyncReportingManager(ctx context.Context, accountID, managerAccountID, actorID string, now int64) error {
	accountID = strings.TrimSpace(accountID)
	managerAccountID = strings.TrimSpace(managerAccountID)
	if accountID == "" {
		return api.ErrInvalidInput
	}
	cur, err := s.GetReportingLine(ctx, accountID)
	if err != nil {
		return err
	}
	_, err = s.SetReportingLine(ctx, accountID, managerAccountID, cur.PrimaryTeamID, actorID, 12, now)
	return err
}

func (s *Store) RemoveAccountFromSource(ctx context.Context, accountID, source string, now int64) error {
	st, err := s.handle.Store()
	if err != nil {
		return err
	}
	docs, err := datastore.FindAll[teamDoc](ctx, st.Collection(colTeams), datastore.Eq("source", strings.TrimSpace(source)))
	if err != nil {
		return err
	}
	for _, d := range docs {
		// Best-effort membership removal during offboarding; missing memberships are benign.
		_ = s.RemoveMember(ctx, d.TeamID, accountID, now)
	}
	return nil
}

// ListExternalTeams returns a deterministic paginated list of teams for SCIM 2.0 /Groups listing.
func (s *Store) ListExternalTeams(ctx context.Context, source string, startIndex, count int) ([]api.ExternalTeamSummary, int64, error) {
	st, err := s.handle.Store()
	if err != nil {
		return nil, 0, err
	}
	if startIndex < 1 {
		startIndex = 1
	}
	if count <= 0 {
		count = 100
	}
	if count > 200 {
		count = 200
	}
	var filter datastore.Filter
	if src := strings.TrimSpace(source); src != "" {
		filter = datastore.Eq("source", src)
	}
	col := st.Collection(colTeams)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[teamDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.SortKey{Field: "createdAt"}),
		datastore.WithSkip(int64(startIndex-1)),
		datastore.WithLimit(int64(count)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.ExternalTeamSummary, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.ExternalTeamSummary{
			TeamID:     d.TeamID,
			ExternalID: d.ExternalID,
			Source:     d.Source,
			Name:       d.Name,
			Kind:       d.Kind,
		})
	}
	return out, total, nil
}

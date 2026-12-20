package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/teams"
)

func toReportingLine(d reportingLineDoc) api.ReportingLine {
	anc := d.AncestorManagerIDs
	if anc == nil {
		anc = []string{}
	}
	return api.ReportingLine{
		AccountID:          d.AccountID,
		ManagerAccountID:   d.ManagerAccountID,
		AncestorManagerIDs: anc,
		PrimaryTeamID:      d.PrimaryTeamID,
		UpdatedBy:          d.UpdatedBy,
		UpdatedAt:          d.UpdatedAt,
	}
}

// GetReportingLine returns an account's reporting-line document (zero-value with AccountID when unset).
func (s *Store) GetReportingLine(ctx context.Context, accountID string) (api.ReportingLine, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return api.ReportingLine{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.ReportingLine{}, err
	}
	var doc reportingLineDoc
	found, err := st.Collection(colReportingLines).FindOne(ctx, datastore.Eq("accountId", accountID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.ReportingLine{}, err
	}
	if !found {
		return api.ReportingLine{AccountID: accountID, AncestorManagerIDs: []string{}}, nil
	}
	return toReportingLine(doc), nil
}

// BatchReportingLines hydrates reporting lines for a batch of accounts in one bounded IN query.
func (s *Store) BatchReportingLines(ctx context.Context, accountIDs []string) (map[string]api.ReportingLine, error) {
	out := make(map[string]api.ReportingLine, len(accountIDs))
	uniq := make([]string, 0, len(accountIDs))
	for _, raw := range accountIDs {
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
	docs, err := datastore.FindAll[reportingLineDoc](ctx, st.Collection(colReportingLines), datastore.In("accountId", uniq...), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		out[d.AccountID] = toReportingLine(d)
	}
	return out, nil
}

// SetReportingLine updates an employee's direct manager and/or primary department with O(1) cycle detection,
// configurable reporting depth guard, and transactional cascade to all indirect subordinates.
func (s *Store) SetReportingLine(ctx context.Context, accountID, managerAccountID, primaryTeamID, actorID string, maxDepth int, now int64) (api.ReportingLine, error) {
	accountID = strings.TrimSpace(accountID)
	managerAccountID = strings.TrimSpace(managerAccountID)
	primaryTeamID = strings.TrimSpace(primaryTeamID)
	if accountID == "" {
		return api.ReportingLine{}, api.ErrInvalidInput
	}
	if managerAccountID == accountID {
		return api.ReportingLine{}, api.ErrReportingCycle
	}
	st, err := s.store()
	if err != nil {
		return api.ReportingLine{}, err
	}
	var saved reportingLineDoc
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if primaryTeamID != "" {
			var tDoc teamDoc
			found, tErr := st.Collection(colTeams).FindOne(txCtx, datastore.Eq("teamId", primaryTeamID), &tDoc, datastore.WithOnePrimaryRead())
			if tErr != nil {
				return tErr
			}
			if !found {
				return api.ErrNotFound
			}
		}
		col := st.Collection(colReportingLines)
		newAncestors := []string{}
		if managerAccountID != "" {
			var mgrDoc reportingLineDoc
			found, mErr := col.FindOne(txCtx, datastore.Eq("accountId", managerAccountID), &mgrDoc, datastore.WithOnePrimaryRead())
			if mErr != nil {
				return mErr
			}
			if found {
				if slices.Contains(mgrDoc.AncestorManagerIDs, accountID) {
					return api.ErrReportingCycle
				}
				newAncestors = append(newAncestors, mgrDoc.AncestorManagerIDs...)
			}
			newAncestors = append(newAncestors, managerAccountID)
		}

		subordinates, err := datastore.FindAll[reportingLineDoc](
			txCtx,
			col,
			datastore.ArrayContains("ancestorManagerIds", accountID),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		if maxDepth > 0 {
			if len(newAncestors)+1 > maxDepth {
				return api.ErrReportingDepth
			}
			for _, sub := range subordinates {
				idx := slices.Index(sub.AncestorManagerIDs, accountID)
				if idx < 0 {
					continue
				}
				if len(newAncestors)+(len(sub.AncestorManagerIDs)-idx)+1 > maxDepth {
					return api.ErrReportingDepth
				}
			}
		}

		saved = reportingLineDoc{
			AccountID:          accountID,
			ManagerAccountID:   managerAccountID,
			AncestorManagerIDs: newAncestors,
			PrimaryTeamID:      primaryTeamID,
			UpdatedBy:          actorID,
			UpdatedAt:          now,
		}
		matched, err := col.UpdateOne(
			txCtx,
			datastore.Eq("accountId", accountID),
			datastore.NewUpdate().
				Set("managerAccountId", managerAccountID).
				Set("ancestorManagerIds", newAncestors).
				Set("primaryTeamId", primaryTeamID).
				Set("updatedBy", actorID).
				Set("updatedAt", now),
		)
		if err != nil {
			return err
		}
		if matched == 0 {
			if err := col.Insert(txCtx, saved); err != nil {
				return err
			}
		}

		for _, sub := range subordinates {
			idx := slices.Index(sub.AncestorManagerIDs, accountID)
			if idx < 0 {
				continue
			}
			rebuilt := make([]string, 0, len(newAncestors)+len(sub.AncestorManagerIDs)-idx)
			rebuilt = append(rebuilt, newAncestors...)
			rebuilt = append(rebuilt, sub.AncestorManagerIDs[idx:]...)
			// rtt-guard:bounded per-subordinate reporting-chain rewrite on manager reassignment
			if _, err := col.UpdateOne(
				txCtx,
				datastore.Eq("accountId", sub.AccountID),
				datastore.NewUpdate().Set("ancestorManagerIds", rebuilt).Set("updatedAt", now),
			); err != nil {
				return err
			}
		}
		return s.bumpEpoch(txCtx, st)
	})
	if err != nil {
		return api.ReportingLine{}, err
	}
	s.invalidateCache("")
	return toReportingLine(saved), nil
}

// TransferDirectReports atomically reassigns all direct reports of fromManagerID to toManagerID
// (empty toManagerID detaches them to top-level), enforcing cycle and depth safety.
func (s *Store) TransferDirectReports(ctx context.Context, fromManagerID, toManagerID, actorID string, maxDepth int, now int64) (int64, error) {
	fromManagerID = strings.TrimSpace(fromManagerID)
	toManagerID = strings.TrimSpace(toManagerID)
	if fromManagerID == "" || fromManagerID == toManagerID {
		return 0, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	var count int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		col := st.Collection(colReportingLines)
		directReports, err := datastore.FindAll[reportingLineDoc](txCtx, col, datastore.Eq("managerAccountId", fromManagerID), datastore.WithPrimaryRead())
		if err != nil {
			return err
		}
		if len(directReports) == 0 {
			return nil
		}
		newAncestors := []string{}
		if toManagerID != "" {
			var toDoc reportingLineDoc
			found, mErr := col.FindOne(txCtx, datastore.Eq("accountId", toManagerID), &toDoc, datastore.WithOnePrimaryRead())
			if mErr != nil {
				return mErr
			}
			for _, dr := range directReports {
				if dr.AccountID == toManagerID || (found && slices.Contains(toDoc.AncestorManagerIDs, dr.AccountID)) {
					return api.ErrReportingCycle
				}
			}
			if found {
				newAncestors = append(newAncestors, toDoc.AncestorManagerIDs...)
			}
			newAncestors = append(newAncestors, toManagerID)
		}

		// Load all indirect reports under fromManagerID once so we can validate depth and rewrite chains.
		allSubs, err := datastore.FindAll[reportingLineDoc](txCtx, col, datastore.ArrayContains("ancestorManagerIds", fromManagerID), datastore.WithPrimaryRead())
		if err != nil {
			return err
		}
		if maxDepth > 0 {
			for _, sub := range allSubs {
				idx := slices.Index(sub.AncestorManagerIDs, fromManagerID)
				if idx < 0 {
					continue
				}
				suffix := sub.AncestorManagerIDs[idx+1:]
				if len(newAncestors)+len(suffix)+1 > maxDepth {
					return api.ErrReportingDepth
				}
			}
		}

		for _, sub := range allSubs {
			idx := slices.Index(sub.AncestorManagerIDs, fromManagerID)
			if idx < 0 {
				continue
			}
			rebuilt := make([]string, 0, len(newAncestors)+len(sub.AncestorManagerIDs)-idx-1)
			rebuilt = append(rebuilt, newAncestors...)
			rebuilt = append(rebuilt, sub.AncestorManagerIDs[idx+1:]...)
			upd := datastore.NewUpdate().Set("ancestorManagerIds", rebuilt).Set("updatedBy", actorID).Set("updatedAt", now)
			if sub.ManagerAccountID == fromManagerID {
				upd = upd.Set("managerAccountId", toManagerID)
				count++
			}
			// rtt-guard:bounded per-subordinate reporting-chain rewrite on manager handover
			if _, err := col.UpdateOne(txCtx, datastore.Eq("accountId", sub.AccountID), upd); err != nil {
				return err
			}
		}
		return s.bumpEpoch(txCtx, st)
	})
	if err != nil {
		return 0, err
	}
	if count > 0 {
		s.invalidateCache("")
	}
	return count, nil
}

func (s *Store) cleanupAccountReportingLineTx(txCtx context.Context, st datastore.Store, accountID string, now int64) (bool, error) {
	col := st.Collection(colReportingLines)
	var self reportingLineDoc
	hasSelf, err := col.FindOne(txCtx, datastore.Eq("accountId", accountID), &self, datastore.WithOnePrimaryRead())
	if err != nil {
		return false, err
	}
	// Promote direct reports up to self.ManagerAccountID (or detach to empty).
	subs, err := datastore.FindAll[reportingLineDoc](txCtx, col, datastore.ArrayContains("ancestorManagerIds", accountID), datastore.WithPrimaryRead())
	if err != nil {
		return false, err
	}
	changed := false
	for _, sub := range subs {
		idx := slices.Index(sub.AncestorManagerIDs, accountID)
		if idx < 0 {
			continue
		}
		rebuilt := make([]string, 0, len(sub.AncestorManagerIDs)-1)
		rebuilt = append(rebuilt, sub.AncestorManagerIDs[:idx]...)
		rebuilt = append(rebuilt, sub.AncestorManagerIDs[idx+1:]...)
		upd := datastore.NewUpdate().Set("ancestorManagerIds", rebuilt).Set("updatedAt", now)
		if sub.ManagerAccountID == accountID {
			upd = upd.Set("managerAccountId", self.ManagerAccountID)
		}
		// rtt-guard:bounded per-subordinate reporting-chain promotion on manager offboarding
		if _, err := col.UpdateOne(txCtx, datastore.Eq("accountId", sub.AccountID), upd); err != nil {
			return false, err
		}
		changed = true
	}
	if hasSelf {
		if _, err := col.DeleteOne(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// ListSubordinateAccountIDs returns direct (or all recursive) subordinate account IDs of managerAccountID.
func (s *Store) ListSubordinateAccountIDs(ctx context.Context, managerAccountID string, directOnly bool) ([]string, error) {
	managerAccountID = strings.TrimSpace(managerAccountID)
	if managerAccountID == "" {
		return nil, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	var filter datastore.Filter
	if directOnly {
		filter = datastore.Eq("managerAccountId", managerAccountID)
	} else {
		filter = datastore.ArrayContains("ancestorManagerIds", managerAccountID)
	}
	rows, err := datastore.FindAll[struct {
		AccountID string `ds:"accountId"`
	}](ctx, st.Collection(colReportingLines), filter, datastore.WithProjection("accountId"), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.AccountID != "" && !slices.Contains(out, r.AccountID) {
			out = append(out, r.AccountID)
		}
	}
	slices.Sort(out)
	return out, nil
}

// IsSupervisorOf returns true when supervisorID is a direct or ancestor manager of targetID.
func (s *Store) IsSupervisorOf(ctx context.Context, supervisorID, targetID string) (bool, error) {
	supervisorID = strings.TrimSpace(supervisorID)
	targetID = strings.TrimSpace(targetID)
	if supervisorID == "" || targetID == "" || supervisorID == targetID {
		return false, nil
	}
	rl, err := s.GetReportingLine(ctx, targetID)
	if err != nil {
		return false, err
	}
	return rl.ManagerAccountID == supervisorID || slices.Contains(rl.AncestorManagerIDs, supervisorID), nil
}

// CountDirectReports returns the count of direct reports managed by accountID.
func (s *Store) CountDirectReports(ctx context.Context, accountID string) (int64, error) {
	if strings.TrimSpace(accountID) == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colReportingLines).Count(ctx, datastore.Eq("managerAccountId", accountID))
}

// CountLeadTeams returns how many organizational units designate accountID as primary lead.
func (s *Store) CountLeadTeams(ctx context.Context, accountID string) (int64, error) {
	if strings.TrimSpace(accountID) == "" {
		return 0, nil
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colTeams).Count(ctx, datastore.Eq("leadAccountId", accountID))
}

// CountTeamOwners returns the number of owners in teamID (optionally excluding excludeAccountID).
func (s *Store) CountTeamOwners(ctx context.Context, teamID, excludeAccountID string) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	clauses := []datastore.Filter{
		datastore.Eq("teamId", teamID),
		datastore.Eq("role", api.RoleOwner),
	}
	if excludeAccountID != "" {
		clauses = append(clauses, datastore.Ne("accountId", excludeAccountID))
	}
	return st.Collection(colTeamMembers).Count(ctx, datastore.And(clauses...))
}

// ResolveActorTeamAuthority returns the actor's direct role on teamID and highest role held on any ancestor team.
func (s *Store) ResolveActorTeamAuthority(ctx context.Context, teamID, actorAccountID string) (directRole string, highestAncestorRole string, teamDocOut api.Team, err error) {
	t, err := s.GetTeam(ctx, teamID)
	if err != nil {
		return "", "", api.Team{}, err
	}
	st, err := s.store()
	if err != nil {
		return "", "", api.Team{}, err
	}
	checkIDs := make([]string, 0, len(t.AncestorTeamIDs)+1)
	checkIDs = append(checkIDs, t.TeamID)
	checkIDs = append(checkIDs, t.AncestorTeamIDs...)
	rows, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.And(datastore.Eq("accountId", actorAccountID), datastore.In("teamId", checkIDs...)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return "", "", api.Team{}, err
	}
	bestAncRank := 0
	for _, r := range rows {
		if r.TeamID == t.TeamID {
			directRole = r.Role
			continue
		}
		if rk := teams.RoleRank(r.Role); rk > bestAncRank {
			bestAncRank = rk
			highestAncestorRole = r.Role
		}
	}
	return directRole, highestAncestorRole, t, nil
}

func cloneAccountOrgContext(in api.AccountOrgContext) api.AccountOrgContext {
	direct := make([]api.TeamMembershipEntry, len(in.DirectTeams))
	for i, dt := range in.DirectTeams {
		dt.AncestorTeamIDs = slices.Clone(dt.AncestorTeamIDs)
		direct[i] = dt
	}
	ceils := make([]api.OrgCeilingEntry, len(in.OrgCeilings))
	for i, c := range in.OrgCeilings {
		c.DeniedPermissions = slices.Clone(c.DeniedPermissions)
		ceils[i] = c
	}
	return api.AccountOrgContext{
		DirectTeams:      direct,
		EffectiveTeamIDs: slices.Clone(in.EffectiveTeamIDs),
		ManagedTeamIDs:   slices.Clone(in.ManagedTeamIDs),
		OrgCeilings:      ceils,
		ManagerAccountID: in.ManagerAccountID,
		AncestorManagers: slices.Clone(in.AncestorManagers),
		PrimaryTeamID:    in.PrimaryTeamID,
	}
}

func cloneTeamOwnerRefs(in []api.TeamOwnerRef) []api.TeamOwnerRef {
	if in == nil {
		return nil
	}
	out := make([]api.TeamOwnerRef, len(in))
	for i, ref := range in {
		ref.OwnerAccountIDs = slices.Clone(ref.OwnerAccountIDs)
		out[i] = ref
	}
	return out
}

// ResolveDescendantTeamIDs returns rootTeamIDs unioned with all descendant team IDs.
func (s *Store) ResolveDescendantTeamIDs(ctx context.Context, rootTeamIDs []string) ([]string, error) {
	roots := make([]string, 0, len(rootTeamIDs))
	for _, raw := range rootTeamIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(roots, id) {
			roots = append(roots, id)
		}
	}
	if len(roots) == 0 {
		return nil, nil
	}
	slices.Sort(roots)
	if s.cache != nil {
		if ep, err := s.MembershipEpoch(ctx); err == nil {
			key := fmt.Sprintf("desc:%d:%s", ep, strings.Join(roots, ","))
			cached, lErr := hotcache.GetOrLoad(ctx, s.cache, key, func(loadCtx context.Context) ([]string, error) {
				return s.loadDescendantTeamIDs(loadCtx, roots)
			})
			if lErr == nil {
				return slices.Clone(cached), nil
			}
			return nil, lErr
		}
	}
	return s.loadDescendantTeamIDs(ctx, roots)
}

func (s *Store) loadDescendantTeamIDs(ctx context.Context, roots []string) ([]string, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(roots)*2)
	for _, r := range roots {
		set[r] = struct{}{}
	}
	descRows, err := datastore.FindAll[struct {
		TeamID string `ds:"teamId"`
	}](
		ctx,
		st.Collection(colTeams),
		datastore.ArrayContainsAny("ancestorTeamIds", roots...),
		datastore.WithProjection("teamId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range descRows {
		if row.TeamID != "" {
			set[row.TeamID] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

// ResolveAccountOrgContext computes an account's complete org context (direct memberships + roles,
// ancestor teams, managed subtrees, org permission ceilings / SCP, reporting line, and primary team)
// in bounded batch queries for RBAC evaluation and Explain diagnostics.
func (s *Store) ResolveAccountOrgContext(ctx context.Context, accountID string) (api.AccountOrgContext, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return api.AccountOrgContext{}, nil
	}
	if s.cache != nil {
		cached, err := hotcache.GetOrLoad(ctx, s.cache, "orgctx:"+accountID, func(loadCtx context.Context) (api.AccountOrgContext, error) {
			return s.loadAccountOrgContext(loadCtx, accountID)
		})
		if err != nil {
			return api.AccountOrgContext{}, err
		}
		return cloneAccountOrgContext(cached), nil
	}
	return s.loadAccountOrgContext(ctx, accountID)
}

func (s *Store) loadAccountOrgContext(ctx context.Context, accountID string) (api.AccountOrgContext, error) {
	st, err := s.store()
	if err != nil {
		return api.AccountOrgContext{}, err
	}
	out := api.AccountOrgContext{
		DirectTeams:      []api.TeamMembershipEntry{},
		EffectiveTeamIDs: []string{},
		ManagedTeamIDs:   []string{},
		OrgCeilings:      []api.OrgCeilingEntry{},
		AncestorManagers: []string{},
	}

	// 1. Direct memberships.
	memberRows, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.Eq("accountId", accountID),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.AccountOrgContext{}, err
	}

	directTeamIDs := make([]string, 0, len(memberRows))
	roleByTeam := make(map[string]string, len(memberRows))
	managedRoots := make([]string, 0)
	for _, m := range memberRows {
		if m.TeamID == "" {
			continue
		}
		if _, dup := roleByTeam[m.TeamID]; !dup {
			directTeamIDs = append(directTeamIDs, m.TeamID)
		}
		roleByTeam[m.TeamID] = m.Role
		if teams.CanManageMembers(m.Role) && !slices.Contains(managedRoots, m.TeamID) {
			managedRoots = append(managedRoots, m.TeamID)
		}
	}

	effectiveSet := make(map[string]struct{}, len(directTeamIDs)*2)
	allRelevantTeamIDs := make([]string, 0, len(directTeamIDs)*2)
	if len(directTeamIDs) > 0 {
		directDocs, err := datastore.FindAll[teamDoc](
			ctx,
			st.Collection(colTeams),
			datastore.In("teamId", directTeamIDs...),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return api.AccountOrgContext{}, err
		}
		for _, td := range directDocs {
			effectiveSet[td.TeamID] = struct{}{}
			out.DirectTeams = append(out.DirectTeams, api.TeamMembershipEntry{
				TeamID:          td.TeamID,
				TeamName:        td.Name,
				Role:            roleByTeam[td.TeamID],
				AncestorTeamIDs: slices.Clone(td.AncestorTeamIDs),
			})
			for _, anc := range td.AncestorTeamIDs {
				if anc != "" {
					effectiveSet[anc] = struct{}{}
				}
			}
		}
		for id := range effectiveSet {
			allRelevantTeamIDs = append(allRelevantTeamIDs, id)
		}
		slices.Sort(allRelevantTeamIDs)
		out.EffectiveTeamIDs = allRelevantTeamIDs

		// Fetch all effective teams (direct + ancestors) to collect org permission ceilings (SCP).
		effDocs, err := datastore.FindAll[teamDoc](
			ctx,
			st.Collection(colTeams),
			datastore.In("teamId", allRelevantTeamIDs...),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return api.AccountOrgContext{}, err
		}
		for _, td := range effDocs {
			if len(td.DeniedRBACPermissions) > 0 {
				out.OrgCeilings = append(out.OrgCeilings, api.OrgCeilingEntry{
					TeamID:            td.TeamID,
					TeamName:          td.Name,
					DeniedPermissions: slices.Clone(td.DeniedRBACPermissions),
				})
			}
		}
	}

	if len(managedRoots) > 0 {
		managed, err := s.ResolveDescendantTeamIDs(ctx, managedRoots)
		if err != nil {
			return api.AccountOrgContext{}, err
		}
		out.ManagedTeamIDs = managed
	}

	// 2. Reporting line.
	var rl reportingLineDoc
	if found, rlErr := st.Collection(colReportingLines).FindOne(ctx, datastore.Eq("accountId", accountID), &rl, datastore.WithOnePrimaryRead()); rlErr == nil && found {
		out.ManagerAccountID = rl.ManagerAccountID
		out.AncestorManagers = slices.Clone(rl.AncestorManagerIDs)
		out.PrimaryTeamID = rl.PrimaryTeamID
	}
	return out, nil
}

// ResolveAccountOwnedTeamIDs returns teams (plus descendants) where accountID is a direct
// owner-role member or active department lead (excluding manager-only memberships).
func (s *Store) ResolveAccountOwnedTeamIDs(ctx context.Context, accountID string) ([]string, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return []string{}, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	memberRows, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("role", api.RoleOwner)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	ownedRoots := make([]string, 0, len(memberRows))
	for _, m := range memberRows {
		if m.TeamID != "" && !slices.Contains(ownedRoots, m.TeamID) {
			ownedRoots = append(ownedRoots, m.TeamID)
		}
	}
	if len(ownedRoots) == 0 {
		return []string{}, nil
	}
	return s.ResolveDescendantTeamIDs(ctx, ownedRoots)
}

// ResolveTeamOwners resolves the primary lead and owner account IDs for teamID (and optionally
// ordered ancestor teams from nearest parent to root) for org-aware approval routing & escalation.
func (s *Store) ResolveTeamOwners(ctx context.Context, teamID string, includeAncestors bool) ([]api.TeamOwnerRef, error) {
	return s.ResolveTeamStewards(ctx, teamID, includeAncestors, false)
}

// ResolveTeamStewards resolves active owner (and optionally manager) account IDs for teamID
// and ordered ancestor teams from nearest parent to root.
func (s *Store) ResolveTeamStewards(ctx context.Context, teamID string, includeAncestors, includeManagers bool) ([]api.TeamOwnerRef, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return nil, nil
	}
	if s.cache != nil {
		if ep, err := s.MembershipEpoch(ctx); err == nil {
			key := fmt.Sprintf("stewards:%d:%s:%t:%t", ep, teamID, includeAncestors, includeManagers)
			cached, lErr := hotcache.GetOrLoad(ctx, s.cache, key, func(loadCtx context.Context) ([]api.TeamOwnerRef, error) {
				return s.loadTeamStewards(loadCtx, teamID, includeAncestors, includeManagers)
			})
			if lErr == nil {
				return cloneTeamOwnerRefs(cached), nil
			}
			return nil, lErr
		}
	}
	return s.loadTeamStewards(ctx, teamID, includeAncestors, includeManagers)
}

func (s *Store) loadTeamStewards(ctx context.Context, teamID string, includeAncestors, includeManagers bool) ([]api.TeamOwnerRef, error) {
	t, err := s.GetTeam(ctx, teamID)
	if err != nil {
		return nil, err
	}
	// Ordered nearest-first: [teamID, parent, grandparent, ..., root]
	orderedIDs := []string{t.TeamID}
	if includeAncestors && len(t.AncestorTeamIDs) > 0 {
		for i := len(t.AncestorTeamIDs) - 1; i >= 0; i-- {
			if anc := strings.TrimSpace(t.AncestorTeamIDs[i]); anc != "" {
				orderedIDs = append(orderedIDs, anc)
			}
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	tDocs, err := datastore.FindAll[teamDoc](ctx, st.Collection(colTeams), datastore.In("teamId", orderedIDs...), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	byID := make(map[string]teamDoc, len(tDocs))
	for _, d := range tDocs {
		byID[d.TeamID] = d
	}
	roleFilter := datastore.Eq("role", api.RoleOwner)
	if includeManagers {
		roleFilter = datastore.In("role", api.RoleOwner, api.RoleManager)
	}
	ownerRows, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.And(datastore.In("teamId", orderedIDs...), roleFilter),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	ownersByTeam := make(map[string][]string, len(orderedIDs))
	memberInTeam := make(map[string]map[string]struct{}, len(orderedIDs))
	for _, m := range ownerRows {
		if m.AccountID == "" {
			continue
		}
		if !slices.Contains(ownersByTeam[m.TeamID], m.AccountID) {
			ownersByTeam[m.TeamID] = append(ownersByTeam[m.TeamID], m.AccountID)
		}
		if memberInTeam[m.TeamID] == nil {
			memberInTeam[m.TeamID] = make(map[string]struct{})
		}
		memberInTeam[m.TeamID][m.AccountID] = struct{}{}
	}
	out := make([]api.TeamOwnerRef, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		d, ok := byID[id]
		if !ok {
			continue
		}
		owners := ownersByTeam[id]
		effectiveLead := ""
		if d.LeadAccountID != "" {
			if _, okMember := memberInTeam[id][d.LeadAccountID]; okMember {
				effectiveLead = d.LeadAccountID
				if !slices.Contains(owners, effectiveLead) {
					owners = append([]string{effectiveLead}, owners...)
				}
			}
		}
		if owners == nil {
			owners = []string{}
		}
		out = append(out, api.TeamOwnerRef{
			TeamID:          d.TeamID,
			TeamName:        d.Name,
			LeadAccountID:   effectiveLead,
			OwnerAccountIDs: owners,
		})
	}
	return out, nil
}

// ListTeamMemberAccountIDsByRoles returns deduplicated member account IDs matching optional memberRoles
// in teamID (and optionally descendant teams).
func (s *Store) ListTeamMemberAccountIDsByRoles(ctx context.Context, teamID string, includeDescendants bool, memberRoles []string) ([]string, error) {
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
		descIDs, err := s.ResolveDescendantTeamIDs(ctx, []string{tid})
		if err != nil {
			return nil, err
		}
		targetTeamIDs = descIDs
	}
	clauses := []datastore.Filter{datastore.In("teamId", targetTeamIDs...)}
	cleanRoles := make([]string, 0, len(memberRoles))
	for _, r := range memberRoles {
		if rr := strings.ToLower(strings.TrimSpace(r)); rr != "" && !slices.Contains(cleanRoles, rr) {
			cleanRoles = append(cleanRoles, rr)
		}
	}
	if len(cleanRoles) > 0 {
		clauses = append(clauses, datastore.In("role", cleanRoles...))
	}
	rows, err := datastore.FindAll[struct {
		AccountID string `ds:"accountId"`
	}](ctx, st.Collection(colTeamMembers), datastore.And(clauses...), datastore.WithProjection("accountId"), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.AccountID == "" {
			continue
		}
		if _, dup := seen[r.AccountID]; dup {
			continue
		}
		seen[r.AccountID] = struct{}{}
		out = append(out, r.AccountID)
	}
	slices.Sort(out)
	return out, nil
}

// ListMembersAcrossTeams returns all member records for teamID and (when includeSubteams is true)
// all descendant teams, along with team name mapping for UI provenance.
func (s *Store) ListMembersAcrossTeams(ctx context.Context, teamID string, includeSubteams bool) ([]api.Member, map[string]string, error) {
	t, err := s.GetTeam(ctx, teamID)
	if err != nil {
		return nil, nil, err
	}
	st, err := s.store()
	if err != nil {
		return nil, nil, err
	}
	targetIDs := []string{t.TeamID}
	names := map[string]string{t.TeamID: t.Name}
	if includeSubteams {
		descDocs, err := datastore.FindAll[teamDoc](ctx, st.Collection(colTeams), datastore.ArrayContains("ancestorTeamIds", t.TeamID), datastore.WithPrimaryRead())
		if err != nil {
			return nil, nil, err
		}
		for _, d := range descDocs {
			targetIDs = append(targetIDs, d.TeamID)
			names[d.TeamID] = d.Name
		}
	}
	docs, err := datastore.FindAll[memberDoc](
		ctx,
		st.Collection(colTeamMembers),
		datastore.In("teamId", targetIDs...),
		datastore.WithSort(datastore.Asc("addedAt"), datastore.Asc("accountId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, nil, err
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
	return out, names, nil
}

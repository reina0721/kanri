package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/gobwas/glob"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
)

var (
	ErrRoleCycle = errors.New("role inheritance cycle detected")
	ErrRoleDepth = errors.New("role inheritance depth exceeded")
)

const (
	ScopeGlobal       = "global"
	ScopeTeam         = "team"
	ScopeManagedTeams = "managed_teams"
	ScopeSubordinates = "subordinates"
)

func NormalizeScopeKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ScopeGlobal:
		return ScopeGlobal
	case ScopeTeam:
		return ScopeTeam
	case ScopeManagedTeams:
		return ScopeManagedTeams
	case ScopeSubordinates:
		return ScopeSubordinates
	default:
		return ""
	}
}

// RoleDef is the pure-domain view of an RBAC role for DAG expansion and evaluation.
type RoleDef struct {
	RoleID        string
	Name          string
	Permissions   []string
	ParentRoleIDs []string
}

type DirectGrant struct {
	RoleID      string
	RoleName    string
	ScopeKind   string
	ScopeTeamID string
	ExpiresAt   *int64
	Note        string
}

type TeamBinding struct {
	BindingID       string
	TeamID          string
	TeamName        string
	RoleID          string
	RoleName        string
	IncludeSubteams bool
	MemberRoles     []string
	ScopeKind       string
	ScopeTeamID     string
	ExpiresAt       *int64
	Note            string
}

type DirectTeamMembership struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeiling struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type EvalInput struct {
	AccountID                  string
	NowMillis                  int64
	MaxInheritanceDepth        int
	Roles                      []RoleDef
	DirectGrants               []DirectGrant
	TeamBindings               []TeamBinding
	DirectTeams                []DirectTeamMembership
	OrgCeilings                []OrgCeiling
	MutuallyExclusiveRolePairs []string
}

type PermissionScopeGrant struct {
	ScopeKind   string
	ScopeTeamID string
}

type EvalOutput struct {
	AccountID           string
	IsSuperAdmin        bool
	DirectRoles         []api.ExplainRoleGrant
	InheritedTeamRoles  []api.ExplainTeamRoleGrant
	InheritedRoleChain  []api.ExplainRoleInheritance
	EffectiveRoleNames  []string
	EffectivePerms      []string
	PermissionSources   map[string][]api.PermissionSource
	PermissionScopes    map[string][]PermissionScopeGrant
	DeniedByOrgCeiling  []api.ExplainOrgCeilingDeny
	ExpiredGrants       []api.ExplainExpiredGrant
	SoDConflicts        []api.ExplainSoDConflict
}

func compileGlob(pattern string) (glob.Glob, error) {
	return glob.Compile(pattern, '.')
}

// MatchPermission checks whether a granted permission code/pattern satisfies target.
// Supports exact match (O(1)), wildcard "*", gobwas/glob hierarchical wildcards (e.g. "admin.teams.*"),
// and built-in RBAC coarse implications ("admin.rbac.read" -> sub-read perms, "admin.rbac.write" -> sub-read/write perms).
func MatchPermission(grantedPattern, target string) bool {
	if grantedPattern == "" || target == "" {
		return false
	}
	if grantedPattern == "*" || grantedPattern == target {
		return true
	}
	// Coarse RBAC implications so admin.rbac.read / admin.rbac.write work intuitively.
	if grantedPattern == "admin.rbac.read" {
		switch target {
		case "admin.rbac.permissions.read", "admin.rbac.roles.read", "admin.rbac.users.read":
			return true
		}
	}
	if grantedPattern == "admin.rbac.write" {
		switch target {
		case "admin.rbac.read",
			"admin.rbac.permissions.read", "admin.rbac.permissions.write",
			"admin.rbac.roles.read", "admin.rbac.roles.write",
			"admin.rbac.users.read", "admin.rbac.users.write":
			return true
		}
	}
	if strings.ContainsAny(grantedPattern, "*?[") {
		if g, err := compileGlob(grantedPattern); err == nil {
			return g.Match(target)
		}
	}
	return false
}

// MatchAnyPermission returns true when any granted permission pattern satisfies target.
func MatchAnyPermission(granted []string, target string) bool {
	for _, g := range granted {
		if MatchPermission(g, target) {
			return true
		}
	}
	return false
}

// ValidateRoleDAG verifies adding/updating roleID's parentRoleIDs introduces no cycle and stays within maxDepth.
func ValidateRoleDAG(roles []RoleDef, targetRoleID string, nextParentIDs []string, maxDepth int) error {
	if maxDepth <= 0 {
		maxDepth = 5
	}
	byID := make(map[string]RoleDef, len(roles)+1)
	for _, r := range roles {
		byID[r.RoleID] = r
	}
	cur := byID[targetRoleID]
	cur.RoleID = targetRoleID
	cur.ParentRoleIDs = slices.Clone(nextParentIDs)
	byID[targetRoleID] = cur

	// Check every parent exists and DFS from every node to verify DAG & depth.
	for _, pid := range nextParentIDs {
		if pid == targetRoleID {
			return ErrRoleCycle
		}
		if _, exists := byID[pid]; !exists {
			return api.ErrRBACReference
		}
	}

	visiting := make(map[string]bool, len(byID))
	memoDepth := make(map[string]int, len(byID))

	var dfs func(id string) (int, error)
	dfs = func(id string) (int, error) {
		if d, ok := memoDepth[id]; ok {
			return d, nil
		}
		if visiting[id] {
			return 0, ErrRoleCycle
		}
		visiting[id] = true
		best := 0
		r := byID[id]
		for _, pid := range r.ParentRoleIDs {
			if _, exists := byID[pid]; !exists {
				continue
			}
			d, err := dfs(pid)
			if err != nil {
				return 0, err
			}
			if d+1 > best {
				best = d + 1
			}
		}
		visiting[id] = false
		if best > maxDepth {
			return 0, ErrRoleDepth
		}
		memoDepth[id] = best
		return best, nil
	}

	for id := range byID {
		if _, err := dfs(id); err != nil {
			return err
		}
	}
	return nil
}

// ExpandRolePermissions computes own + transitively inherited permissions for every role.
func ExpandRolePermissions(roles []RoleDef, maxDepth int) map[string][]string {
	if maxDepth <= 0 {
		maxDepth = 5
	}
	byID := make(map[string]RoleDef, len(roles))
	for _, r := range roles {
		byID[r.RoleID] = r
	}
	out := make(map[string][]string, len(roles))
	for _, r := range roles {
		seenPerm := make(map[string]struct{}, len(r.Permissions))
		visited := make(map[string]bool)
		var walk func(id string, depth int)
		walk = func(id string, depth int) {
			if depth > maxDepth || visited[id] {
				return
			}
			visited[id] = true
			rd, ok := byID[id]
			if !ok {
				return
			}
			for _, p := range rd.Permissions {
				if p != "" {
					seenPerm[p] = struct{}{}
				}
			}
			for _, pid := range rd.ParentRoleIDs {
				walk(pid, depth+1)
			}
		}
		walk(r.RoleID, 0)
		list := make([]string, 0, len(seenPerm))
		for p := range seenPerm {
			list = append(list, p)
		}
		slices.Sort(list)
		out[r.RoleID] = list
	}
	return out
}

func isExpired(expiresAt *int64, nowMillis int64) bool {
	return expiresAt != nil && *expiresAt > 0 && nowMillis > 0 && *expiresAt <= nowMillis
}

// CheckSoDConflicts finds all configured mutually-exclusive role pairs present in roleNames.
func CheckSoDConflicts(roleNames []string, pairs []string) []api.ExplainSoDConflict {
	if len(roleNames) < 2 || len(pairs) == 0 {
		return nil
	}
	have := make(map[string]struct{}, len(roleNames))
	for _, n := range roleNames {
		have[n] = struct{}{}
	}
	var conflicts []api.ExplainSoDConflict
	for _, raw := range pairs {
		parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
		if len(parts) != 2 {
			continue
		}
		a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if a == "" || b == "" || a == b {
			continue
		}
		_, hasA := have[a]
		_, hasB := have[b]
		if hasA && hasB {
			conflicts = append(conflicts, api.ExplainSoDConflict{
				RoleA: a,
				RoleB: b,
				Rule:  raw,
			})
		}
	}
	return conflicts
}

// Evaluate deterministically computes an account's effective roles, permissions, scopes,
// org ceiling denials (Explicit Deny Wins), SoD conflicts, and full Explain provenance.
func Evaluate(in EvalInput) EvalOutput {
	out := EvalOutput{
		AccountID:          in.AccountID,
		DirectRoles:        []api.ExplainRoleGrant{},
		InheritedTeamRoles: []api.ExplainTeamRoleGrant{},
		InheritedRoleChain: []api.ExplainRoleInheritance{},
		EffectiveRoleNames: []string{},
		EffectivePerms:     []string{},
		PermissionSources:  make(map[string][]api.PermissionSource),
		PermissionScopes:   make(map[string][]PermissionScopeGrant),
		DeniedByOrgCeiling: []api.ExplainOrgCeilingDeny{},
		ExpiredGrants:      []api.ExplainExpiredGrant{},
		SoDConflicts:       []api.ExplainSoDConflict{},
	}

	maxDepth := in.MaxInheritanceDepth
	if maxDepth <= 0 {
		maxDepth = 5
	}

	roleByID := make(map[string]RoleDef, len(in.Roles))
	roleByName := make(map[string]RoleDef, len(in.Roles))
	for _, r := range in.Roles {
		roleByID[r.RoleID] = r
		roleByName[r.Name] = r
	}

	type activeRoleRoot struct {
		role        RoleDef
		sourceKind  string // "direct" | "team_direct" | "team_inherited"
		teamID      string
		teamName    string
		viaTeamID   string
		viaTeamName string
		memberRole  string
		bindingID   string
		scopeKind   string
		scopeTeamID string
		expiresAt   *int64
	}

	var roots []activeRoleRoot
	effectiveRoleSet := make(map[string]struct{})

	// 1. Direct user role assignments.
	for _, g := range in.DirectGrants {
		if isExpired(g.ExpiresAt, in.NowMillis) {
			out.ExpiredGrants = append(out.ExpiredGrants, api.ExplainExpiredGrant{
				SourceKind: "direct",
				RoleName:   g.RoleName,
				ExpiresAt:  *g.ExpiresAt,
			})
			continue
		}
		rd, ok := roleByID[g.RoleID]
		if !ok {
			rd, ok = roleByName[g.RoleName]
		}
		if !ok {
			rd = RoleDef{RoleID: g.RoleID, Name: g.RoleName}
		}
		sk := NormalizeScopeKind(g.ScopeKind)
		if sk == "" {
			sk = ScopeGlobal
		}
		out.DirectRoles = append(out.DirectRoles, api.ExplainRoleGrant{
			RoleID:      rd.RoleID,
			RoleName:    rd.Name,
			ScopeKind:   sk,
			ScopeTeamID: g.ScopeTeamID,
			ExpiresAt:   g.ExpiresAt,
			Note:        g.Note,
		})
		effectiveRoleSet[rd.Name] = struct{}{}
		roots = append(roots, activeRoleRoot{
			role:        rd,
			sourceKind:  "direct",
			scopeKind:   sk,
			scopeTeamID: g.ScopeTeamID,
			expiresAt:   g.ExpiresAt,
		})
	}

	// 2. Team-to-role bindings (direct team + ancestor teams when IncludeSubteams=true).
	for _, b := range in.TeamBindings {
		if isExpired(b.ExpiresAt, in.NowMillis) {
			out.ExpiredGrants = append(out.ExpiredGrants, api.ExplainExpiredGrant{
				SourceKind: "team_binding",
				RoleName:   b.RoleName,
				TeamID:     b.TeamID,
				TeamName:   b.TeamName,
				BindingID:  b.BindingID,
				ExpiresAt:  *b.ExpiresAt,
			})
			continue
		}
		for _, dm := range in.DirectTeams {
			isDirect := dm.TeamID == b.TeamID
			isInherited := !isDirect && b.IncludeSubteams && slices.Contains(dm.AncestorTeamIDs, b.TeamID)
			if !isDirect && !isInherited {
				continue
			}
			if len(b.MemberRoles) > 0 && !slices.Contains(b.MemberRoles, dm.Role) {
				continue
			}
			rd, ok := roleByID[b.RoleID]
			if !ok {
				rd, ok = roleByName[b.RoleName]
			}
			if !ok {
				continue
			}
			sk := NormalizeScopeKind(b.ScopeKind)
			if sk == "" {
				sk = ScopeGlobal
			}
			scopeTeamID := b.ScopeTeamID
			if sk == ScopeTeam && scopeTeamID == "" {
				scopeTeamID = b.TeamID
			}
			srcKind := "team_direct"
			if isInherited {
				srcKind = "team_inherited"
			}
			out.InheritedTeamRoles = append(out.InheritedTeamRoles, api.ExplainTeamRoleGrant{
				BindingID:         b.BindingID,
				TeamID:            b.TeamID,
				TeamName:          b.TeamName,
				ViaDirectTeamID:   dm.TeamID,
				ViaDirectTeamName: dm.TeamName,
				Inherited:         isInherited,
				MatchedMemberRole: dm.Role,
				RoleID:            rd.RoleID,
				RoleName:          rd.Name,
				ScopeKind:         sk,
				ScopeTeamID:       scopeTeamID,
				ExpiresAt:         b.ExpiresAt,
				Note:              b.Note,
			})
			effectiveRoleSet[rd.Name] = struct{}{}
			roots = append(roots, activeRoleRoot{
				role:        rd,
				sourceKind:  srcKind,
				teamID:      b.TeamID,
				teamName:    b.TeamName,
				viaTeamID:   dm.TeamID,
				viaTeamName: dm.TeamName,
				memberRole:  dm.Role,
				bindingID:   b.BindingID,
				scopeKind:   sk,
				scopeTeamID: scopeTeamID,
				expiresAt:   b.ExpiresAt,
			})
			break // one match per binding is sufficient (avoid duplicate provenance when member is in two sibling subteams)
		}
	}

	// 3. Expand Role Hierarchy DAG for each active root role.
	seenInheritance := make(map[string]struct{})
	rawPermSet := make(map[string]struct{})

	for _, root := range roots {
		visited := make(map[string]bool)
		var walk func(cur RoleDef, fromRole string, depth int)
		walk = func(cur RoleDef, fromRole string, depth int) {
			if depth > maxDepth || visited[cur.RoleID] {
				return
			}
			visited[cur.RoleID] = true
			effectiveRoleSet[cur.Name] = struct{}{}
			if cur.Name == builtin.SuperAdminName {
				out.IsSuperAdmin = true
			}
			if fromRole != "" {
				key := fromRole + "->" + cur.Name
				if _, dup := seenInheritance[key]; !dup {
					seenInheritance[key] = struct{}{}
					out.InheritedRoleChain = append(out.InheritedRoleChain, api.ExplainRoleInheritance{
						ChildRoleName:  fromRole,
						ParentRoleName: cur.Name,
						ParentRoleID:   cur.RoleID,
					})
				}
			}
			for _, perm := range cur.Permissions {
				if perm == "" {
					continue
				}
				if perm == "*" {
					out.IsSuperAdmin = true
				}
				rawPermSet[perm] = struct{}{}
				srcKind := root.sourceKind
				if fromRole != "" {
					srcKind = "role_inherited"
				}
				out.PermissionSources[perm] = append(out.PermissionSources[perm], api.PermissionSource{
					SourceKind:        srcKind,
					RoleName:          cur.Name,
					ViaRoleName:       fromRole,
					TeamID:            root.teamID,
					TeamName:          root.teamName,
					ViaDirectTeamName: root.viaTeamName,
					MatchedMemberRole: root.memberRole,
					BindingID:         root.bindingID,
					ScopeKind:         root.scopeKind,
					ScopeTeamID:       root.scopeTeamID,
					ExpiresAt:         root.expiresAt,
				})
				out.PermissionScopes[perm] = append(out.PermissionScopes[perm], PermissionScopeGrant{
					ScopeKind:   root.scopeKind,
					ScopeTeamID: root.scopeTeamID,
				})
			}
			for _, pid := range cur.ParentRoleIDs {
				if parent, ok := roleByID[pid]; ok {
					walk(parent, cur.Name, depth+1)
				}
			}
		}
		walk(root.role, "", 0)
	}

	// 4. Apply Org Policy Ceilings (SCP — Explicit Deny Wins for non-super_admin).
	for perm := range rawPermSet {
		if !out.IsSuperAdmin {
			blocked := false
			for _, c := range in.OrgCeilings {
				for _, denyPat := range c.DeniedPermissions {
					if MatchPermission(denyPat, perm) {
						out.DeniedByOrgCeiling = append(out.DeniedByOrgCeiling, api.ExplainOrgCeilingDeny{
							TeamID:     c.TeamID,
							TeamName:   c.TeamName,
							Pattern:    denyPat,
							Permission: perm,
						})
						blocked = true
					}
				}
			}
			if blocked {
				delete(out.PermissionSources, perm)
				delete(out.PermissionScopes, perm)
				continue
			}
		}
		out.EffectivePerms = append(out.EffectivePerms, perm)
	}

	for rn := range effectiveRoleSet {
		out.EffectiveRoleNames = append(out.EffectiveRoleNames, rn)
	}
	slices.Sort(out.EffectiveRoleNames)
	slices.Sort(out.EffectivePerms)

	// 5. Separation of Duties (SoD) conflict check.
	out.SoDConflicts = CheckSoDConflicts(out.EffectiveRoleNames, in.MutuallyExclusiveRolePairs)
	if out.SoDConflicts == nil {
		out.SoDConflicts = []api.ExplainSoDConflict{}
	}

	return out
}

// IsDeniedByOrgCeiling checks if targetPermission is explicitly blocked by any org ceiling
// (used when a granted wildcard like "admin.*" is checked against a specific target code).
func IsDeniedByOrgCeiling(isSuperAdmin bool, ceilings []OrgCeiling, targetPermission string) (bool, OrgCeiling, string) {
	if isSuperAdmin || len(ceilings) == 0 || targetPermission == "" {
		return false, OrgCeiling{}, ""
	}
	for _, c := range ceilings {
		for _, pat := range c.DeniedPermissions {
			if MatchPermission(pat, targetPermission) {
				return true, c, pat
			}
		}
	}
	return false, OrgCeiling{}, ""
}

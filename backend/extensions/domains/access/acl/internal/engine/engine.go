package engine

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gobwas/glob"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

var presetKeyExpr = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)

func ValidPresetKey(key string) bool {
	return presetKeyExpr.MatchString(strings.ToLower(strings.TrimSpace(key)))
}

func ValidCapability(cap string) bool {
	switch cap {
	case api.CapBrowse, api.CapPreview, api.CapDownload,
		api.CapCreate, api.CapEdit, api.CapRenameMove, api.CapDelete,
		api.CapHistoryView, api.CapHistoryRestore,
		api.CapSyncPush, api.CapShare, api.CapManageACL:
		return true
	default:
		return false
	}
}

func NormalizeCapabilities(caps []string) ([]string, bool) {
	out := make([]string, 0, len(caps))
	for _, raw := range caps {
		c := strings.TrimSpace(raw)
		if !ValidCapability(c) {
			return nil, false
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out, true
}

// NormalizePrincipalKind maps legacy aliases ("authenticated") to canonical principal kinds.
func NormalizePrincipalKind(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "authenticated" {
		return api.PrincipalAllUsers
	}
	return k
}

func ValidPrincipal(kind, id string) bool {
	switch NormalizePrincipalKind(kind) {
	case api.PrincipalUser, api.PrincipalTeam, api.PrincipalRole:
		return strings.TrimSpace(id) != "" && len(id) <= 128
	case api.PrincipalAllUsers:
		return true
	default:
		return false
	}
}

func NormalizeTeamRoleScope(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", api.TeamRoleScopeAny:
		return api.TeamRoleScopeAny, true
	case api.TeamRoleScopeManagerAndAbove:
		return api.TeamRoleScopeManagerAndAbove, true
	case api.TeamRoleScopeOwnerOnly:
		return api.TeamRoleScopeOwnerOnly, true
	default:
		return "", false
	}
}

func teamRoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 3
	case "manager", "admin":
		return 2
	case "member":
		return 1
	default:
		return 0
	}
}

func teamRoleMatchesScope(memberRole, scope string) bool {
	r := teamRoleRank(memberRole)
	if r <= 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", api.TeamRoleScopeAny:
		return true
	case api.TeamRoleScopeManagerAndAbove:
		return r >= 2
	case api.TeamRoleScopeOwnerOnly:
		return r >= 3
	default:
		return false
	}
}

func ValidEffect(effect string) bool {
	return effect == api.EffectAllow || effect == api.EffectDeny
}

func ValidNote(note string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(note)) <= 300
}

// SpaceSnapshot holds all rules and node policies for one space,
// loaded once and cached per (spaceId, aclEpoch) for O(rules) in-memory evaluation.
type SpaceSnapshot struct {
	SpaceID          string
	Rules            []api.Rule
	BreakInheritance map[string]bool           // nodeId -> true when inheritParent == false
	Policies         map[string]api.NodePolicy // nodeId -> explicit node policy document
}

// NormalizeAllowedCIDRs validates and canonicalizes CIDR prefixes or bare IP addresses.
func NormalizeAllowedCIDRs(raw []string) ([]string, bool) {
	if len(raw) == 0 {
		return []string{}, true
	}
	if len(raw) > 64 {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		s := strings.TrimSpace(entry)
		if s == "" {
			continue
		}
		var norm string
		if strings.Contains(s, "/") {
			pfx, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, false
			}
			norm = pfx.Masked().String()
		} else {
			addr, err := netip.ParseAddr(s)
			if err != nil {
				return nil, false
			}
			norm = addr.Unmap().String()
		}
		if !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out, true
}

// EvaluateNodePolicy computes effective inherited security & workflow policies along
// the ancestor chain down to nodeID. Security requirements (RequireStepUp2FA and
// ApprovalRequired) are monotonically inherited (OR), while nearest non-empty
// AllowedCIDRs narrows or defines network restrictions for the subtree.
func EvaluateNodePolicy(snap SpaceSnapshot, nodeID string, ancestorIDs []string) api.EffectiveNodePolicy {
	out := api.EffectiveNodePolicy{
		InheritParent: true,
		AllowedCIDRs:  []string{},
	}
	if nodeID != "" && snap.BreakInheritance[nodeID] {
		out.InheritParent = false
	}
	apply := func(id string) {
		if id == "" {
			return
		}
		pol, ok := snap.Policies[id]
		if !ok {
			return
		}
		if pol.RequireStepUp2FA {
			out.RequireStepUp2FA = true
		}
		if pol.ApprovalRequired {
			out.ApprovalRequired = true
		}
		if len(pol.AllowedCIDRs) > 0 {
			out.AllowedCIDRs = slices.Clone(pol.AllowedCIDRs)
		}
	}
	for _, anc := range ancestorIDs {
		apply(anc)
	}
	apply(nodeID)
	return out
}

// OrgCeiling holds one organizational node's SCP deny patterns evaluated over ACL capabilities.
type OrgCeiling struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

// Principals identifies the caller's resolved three-plane identity set.
type Principals struct {
	AccountID               string
	TeamIDs                 map[string]struct{} // direct + inherited ancestor teams
	DirectTeamRoles         map[string]string   // direct teamId -> member role ("owner"|"manager"|"member")
	EffectiveTeamRoles      map[string]string   // direct + ancestor teamId -> effective matching role
	EffectiveRoles          map[string]struct{} // effective RBAC role names (direct + team-inherited + role-DAG)
	OrgCeilings             []OrgCeiling        // active org SCP ceilings along the account's org chain
	EnableRolePrincipals         bool
	EnableOrgCeilings            bool
	IsExternalGuest              bool
	AllowedSpaceIDs              map[string]struct{}
	OwnerTeamImplicitManage      bool // true when account is steward of space's owning/co-owning team (or ancestor)
	OwnerTeamImplicitFullManager bool // true when implicit steward continuity grants full manager capabilities
}

func NewPrincipals(accountID string, teamIDs []string) Principals {
	m := make(map[string]struct{}, len(teamIDs))
	effRoles := make(map[string]string, len(teamIDs))
	for _, t := range teamIDs {
		if t != "" {
			m[t] = struct{}{}
			effRoles[t] = "member"
		}
	}
	return Principals{
		AccountID:            accountID,
		TeamIDs:              m,
		DirectTeamRoles:      mapsCloneOrEmpty(effRoles),
		EffectiveTeamRoles:   effRoles,
		EffectiveRoles:       map[string]struct{}{},
		EnableRolePrincipals: true,
		EnableOrgCeilings:    true,
	}
}

func mapsCloneOrEmpty(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (p Principals) Matches(rule api.Rule) bool {
	switch NormalizePrincipalKind(rule.PrincipalKind) {
	case api.PrincipalAllUsers:
		return p.AccountID != "" && !p.IsExternalGuest
	case api.PrincipalUser:
		return p.AccountID != "" && rule.PrincipalID == p.AccountID
	case api.PrincipalRole:
		if !p.EnableRolePrincipals || p.AccountID == "" {
			return false
		}
		_, ok := p.EffectiveRoles[rule.PrincipalID]
		return ok
	case api.PrincipalTeam:
		if p.AccountID == "" || rule.PrincipalID == "" {
			return false
		}
		if len(p.DirectTeamRoles) == 0 && len(p.EffectiveTeamRoles) == 0 {
			// Legacy callers using plain TeamIDs set without role breakdown.
			if _, ok := p.TeamIDs[rule.PrincipalID]; !ok {
				return false
			}
			return teamRoleMatchesScope("member", rule.TeamRoleScope)
		}
		var memberRole string
		var ok bool
		if rule.IncludeSubteams {
			memberRole, ok = p.EffectiveTeamRoles[rule.PrincipalID]
		} else {
			memberRole, ok = p.DirectTeamRoles[rule.PrincipalID]
		}
		if !ok {
			return false
		}
		return teamRoleMatchesScope(memberRole, rule.TeamRoleScope)
	default:
		return false
	}
}

// MatchACLCeilingPattern matches an Org SCP deny pattern against an ACL capability.
// Supports "acl:<cap>" (e.g. "acl:download", "acl:share"), "acl:*", and global wildcard "*".
func MatchACLCeilingPattern(pattern, capability string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return false
	}
	target := "acl:" + capability
	if pat == "*" || pat == "acl:*" || pat == target {
		return true
	}
	if !strings.HasPrefix(pat, "acl:") && !strings.ContainsAny(pat, "*?") {
		return false
	}
	g, err := glob.Compile(pat, ':')
	if err != nil {
		return false
	}
	return g.Match(target)
}

// CheckDelegationSuperset verifies that non-super-admin actors only grant allow capabilities
// they themselves effectively hold on the target resource.
func CheckDelegationSuperset(actorEffective []string, effect string, targetCaps []string) bool {
	if effect != api.EffectAllow {
		return true
	}
	held := make(map[string]struct{}, len(actorEffective))
	for _, c := range actorEffective {
		held[c] = struct{}{}
	}
	for _, c := range targetCaps {
		if _, ok := held[c]; !ok {
			return false
		}
	}
	return true
}

// CountOtherActiveSpaceManagers counts remaining active space-level allow rules granting manage_acl
// excluding excludeRuleID, used for anti-lockout protection.
func CountOtherActiveSpaceManagers(snap SpaceSnapshot, excludeRuleID string, nowMillis int64) int {
	count := 0
	for _, r := range snap.Rules {
		if r.RuleID == excludeRuleID {
			continue
		}
		if r.TargetKind != api.TargetSpace || r.Effect != api.EffectAllow || ruleExpired(r, nowMillis) {
			continue
		}
		if slices.Contains(r.Capabilities, api.CapManageACL) {
			count++
		}
	}
	return count
}

// IsHierarchyProtectedTarget returns true when targetPrincipal is a protected superior
// (space owner, caller's reporting-line ancestor manager, or owning department owner)
// whom a non-super-admin caller cannot revoke or explicitly deny.
func IsHierarchyProtectedTarget(
	actorAccountID string,
	spaceOwnerAccountID string,
	actorAncestorManagers map[string]struct{},
	ownerTeamOwnerIDs map[string]struct{},
	targetPrincipalKind string,
	targetPrincipalID string,
) bool {
	if NormalizePrincipalKind(targetPrincipalKind) != api.PrincipalUser || targetPrincipalID == "" {
		return false
	}
	if targetPrincipalID == actorAccountID {
		return false
	}
	if spaceOwnerAccountID != "" && targetPrincipalID == spaceOwnerAccountID {
		return true
	}
	if _, isMgr := actorAncestorManagers[targetPrincipalID]; isMgr {
		return true
	}
	if _, isDeptOwner := ownerTeamOwnerIDs[targetPrincipalID]; isDeptOwner {
		return true
	}
	return false
}

type scopeEntry struct {
	kind string
	id   string
}

func ruleExpired(r api.Rule, nowMillis int64) bool {
	return r.ExpiresAt != nil && *r.ExpiresAt > 0 && *r.ExpiresAt <= nowMillis
}

// EvaluateNode deterministically computes effective capabilities and detailed Explain
// metadata for one space root (nodeID == "") or arbitrary directory/file node.
func EvaluateNode(snap SpaceSnapshot, p Principals, nodeID string, ancestorIDs []string, nowMillis int64, superAdmin bool) api.ExplainResult {
	res := api.ExplainResult{
		SpaceID:       snap.SpaceID,
		NodeID:        nodeID,
		AccountID:     p.AccountID,
		InheritParent: true,
	}
	if nodeID != "" && snap.BreakInheritance[nodeID] {
		res.InheritParent = false
	}
	if superAdmin {
		res.Effective = api.AllCapabilities()
		res.SuperAdminOverride = true
		return res
	}
	// External guests are strictly isolated to their explicitly authorized space allowlist.
	if p.IsExternalGuest {
		if _, ok := p.AllowedSpaceIDs[snap.SpaceID]; !ok {
			return res
		}
	}

	chain := make([]scopeEntry, 0, len(ancestorIDs)+2)
	chain = append(chain, scopeEntry{kind: api.TargetSpace, id: snap.SpaceID})
	for _, anc := range ancestorIDs {
		if anc != "" {
			chain = append(chain, scopeEntry{kind: api.TargetNode, id: anc})
		}
	}
	if nodeID != "" {
		chain = append(chain, scopeEntry{kind: api.TargetNode, id: nodeID})
	}

	// Locate nearest break-inheritance barrier along the chain.
	startIdx := 0
	for i := len(chain) - 1; i >= 1; i-- {
		if chain[i].kind == api.TargetNode && snap.BreakInheritance[chain[i].id] {
			startIdx = i
			res.InheritanceBrokenAt = chain[i].id
			break
		}
	}

	scopePos := make(map[scopeEntry]int, len(chain))
	for i, s := range chain {
		scopePos[s] = i
	}
	targetIdx := len(chain) - 1

	allowSet := make(map[string]struct{}, 12)
	denySet := make(map[string]struct{}, 12)

	for _, r := range snap.Rules {
		if ruleExpired(r, nowMillis) || !p.Matches(r) {
			continue
		}
		pos, onChain := scopePos[scopeEntry{kind: r.TargetKind, id: r.TargetID}]
		if !onChain {
			continue
		}
		isTarget := pos == targetIdx
		if !isTarget && !r.InheritToChildren {
			continue
		}
		match := api.RuleMatch{
			RuleID:            r.RuleID,
			TargetKind:        r.TargetKind,
			TargetID:          r.TargetID,
			PrincipalKind:     r.PrincipalKind,
			PrincipalID:       r.PrincipalID,
			IncludeSubteams:   r.IncludeSubteams,
			TeamRoleScope:     r.TeamRoleScope,
			Effect:            r.Effect,
			Capabilities:      slices.Clone(r.Capabilities),
			PresetKey:         r.PresetKey,
			InheritToChildren: r.InheritToChildren,
		}
		if pos < startIdx {
			match.BlockedByNodeID = res.InheritanceBrokenAt
			res.BlockedAncestorRules = append(res.BlockedAncestorRules, match)
			continue
		}
		if r.Effect == api.EffectAllow {
			res.MatchedAllowRules = append(res.MatchedAllowRules, match)
			for _, c := range r.Capabilities {
				allowSet[c] = struct{}{}
			}
		} else if r.Effect == api.EffectDeny {
			res.MatchedDenyRules = append(res.MatchedDenyRules, match)
			for _, c := range r.Capabilities {
				denySet[c] = struct{}{}
			}
		}
	}

	// Owning/co-owning department steward (and ancestor department stewards) receive implicit
	// governance continuity on department/co-governed spaces when enabled.
	if p.OwnerTeamImplicitManage {
		res.OwnerTeamImplicitManage = true
		caps := []string{api.CapBrowse, api.CapPreview, api.CapHistoryView, api.CapManageACL}
		if p.OwnerTeamImplicitFullManager {
			caps = api.AllCapabilities()
		}
		for _, c := range caps {
			allowSet[c] = struct{}{}
		}
	}

	// Explicit Deny Wins over Allow.
	effective := make([]string, 0, len(allowSet))
	for _, c := range api.AllCapabilities() {
		if _, allowed := allowSet[c]; allowed {
			if _, denied := denySet[c]; !denied {
				effective = append(effective, c)
			}
		}
	}

	// Org SCP Ceilings act as hard guardrails across resource ACL capabilities.
	if p.EnableOrgCeilings && len(p.OrgCeilings) > 0 && len(effective) > 0 {
		stripped := make(map[string]struct{})
		for _, ceil := range p.OrgCeilings {
			for _, pat := range ceil.DeniedPermissions {
				var matchedCaps []string
				for _, c := range effective {
					if MatchACLCeilingPattern(pat, c) {
						matchedCaps = append(matchedCaps, c)
						stripped[c] = struct{}{}
					}
				}
				if len(matchedCaps) > 0 {
					res.BlockedByOrgCeilings = append(res.BlockedByOrgCeilings, api.OrgCeilingHit{
						TeamID:       ceil.TeamID,
						TeamName:     ceil.TeamName,
						Pattern:      pat,
						Capabilities: matchedCaps,
					})
				}
			}
		}
		if len(stripped) > 0 {
			filtered := make([]string, 0, len(effective))
			for _, c := range effective {
				if _, cut := stripped[c]; !cut {
					filtered = append(filtered, c)
				}
			}
			effective = filtered
		}
	}

	res.Effective = effective
	return res
}

// ComputeTraverseAncestors discovers every ancestor folder ID that must be shown
// as a traverse-only path shell because the caller has effective "browse" access
// to at least one deeper descendant node, without leaking any unauthorized siblings.
func ComputeTraverseAncestors(snap SpaceSnapshot, p Principals, nowMillis int64) map[string]struct{} {
	// Identify candidate descendant node targets where caller has a matching allow(browse) rule.
	candidates := make(map[string][]string)
	for _, r := range snap.Rules {
		if r.TargetKind != api.TargetNode || r.Effect != api.EffectAllow || ruleExpired(r, nowMillis) || !p.Matches(r) {
			continue
		}
		if !slices.Contains(r.Capabilities, api.CapBrowse) {
			continue
		}
		if _, seen := candidates[r.TargetID]; !seen {
			candidates[r.TargetID] = r.TargetAncestorIDs
		}
	}
	traverse := make(map[string]struct{})
	for targetNodeID, ancestors := range candidates {
		ev := EvaluateNode(snap, p, targetNodeID, ancestors, nowMillis, false)
		if slices.Contains(ev.Effective, api.CapBrowse) {
			for _, anc := range ancestors {
				if anc != "" {
					traverse[anc] = struct{}{}
				}
			}
		}
	}
	return traverse
}

// EvaluateWithTraverse combines EvaluateNode with implicit traverse visibility.
func EvaluateWithTraverse(snap SpaceSnapshot, p Principals, nodeID string, ancestorIDs []string, traverseSet map[string]struct{}, nowMillis int64, superAdmin bool) api.Decision {
	ev := EvaluateNode(snap, p, nodeID, ancestorIDs, nowMillis, superAdmin)
	if len(ev.Effective) == 0 && !superAdmin && nodeID != "" {
		if _, canTraverse := traverseSet[nodeID]; canTraverse {
			return api.Decision{Capabilities: []string{}, TraverseOnly: true}
		}
	}
	return api.Decision{Capabilities: ev.Effective, TraverseOnly: false}
}

// BuiltinPresets defines Kanri's out-of-the-box permission templates using pure domain keys.
func BuiltinPresets(now int64) []api.Preset {
	return []api.Preset{
		{
			PresetID:         "00000000-0000-7000-8100-000000000001",
			Key:              "hidden",
			Name:             "hidden",
			Description:      "preset.hidden",
			Builtin:          true,
			DenyCapabilities: api.AllCapabilities(),
			CreatedAt:        now,
			UpdatedAt:        now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000008",
			Key:               "viewer",
			Name:              "viewer",
			Description:       "preset.viewer",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000002",
			Key:               "online_viewer",
			Name:              "online_viewer",
			Description:       "preset.online_viewer",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview},
			DenyCapabilities:  []string{api.CapDownload},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000003",
			Key:               "reader",
			Name:              "reader",
			Description:       "preset.reader",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapHistoryView},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000004",
			Key:               "contributor_append",
			Name:              "contributor_append",
			Description:       "preset.contributor_append",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview, api.CapCreate},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000005",
			Key:               "editor",
			Name:              "editor",
			Description:       "preset.editor",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapCreate, api.CapEdit, api.CapRenameMove, api.CapHistoryView, api.CapHistoryRestore},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000006",
			Key:               "sync_editor",
			Name:              "sync_editor",
			Description:       "preset.sync_editor",
			Builtin:           true,
			AllowCapabilities: []string{api.CapBrowse, api.CapPreview, api.CapDownload, api.CapCreate, api.CapEdit, api.CapRenameMove, api.CapDelete, api.CapHistoryView, api.CapHistoryRestore, api.CapSyncPush},
			CreatedAt:         now,
			UpdatedAt:         now,
		},
		{
			PresetID:          "00000000-0000-7000-8100-000000000007",
			Key:               "manager",
			Name:              "manager",
			Description:       "preset.manager",
			Builtin:           true,
			AllowCapabilities: api.AllCapabilities(),
			CreatedAt:         now,
			UpdatedAt:         now,
		},
	}
}

func NewID(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}

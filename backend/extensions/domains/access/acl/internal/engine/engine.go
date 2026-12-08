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

func ValidPrincipal(kind, id string) bool {
	switch kind {
	case api.PrincipalUser, api.PrincipalTeam:
		return strings.TrimSpace(id) != "" && len(id) <= 128
	case api.PrincipalAllUsers:
		return true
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

// Principals identifies the caller's resolved identity set.
type Principals struct {
	AccountID string
	TeamIDs   map[string]struct{} // direct + inherited ancestor teams
}

func NewPrincipals(accountID string, teamIDs []string) Principals {
	m := make(map[string]struct{}, len(teamIDs))
	for _, t := range teamIDs {
		if t != "" {
			m[t] = struct{}{}
		}
	}
	return Principals{AccountID: accountID, TeamIDs: m}
}

func (p Principals) Matches(rule api.Rule) bool {
	switch rule.PrincipalKind {
	case api.PrincipalAllUsers:
		return p.AccountID != ""
	case api.PrincipalUser:
		return p.AccountID != "" && rule.PrincipalID == p.AccountID
	case api.PrincipalTeam:
		_, ok := p.TeamIDs[rule.PrincipalID]
		return ok
	default:
		return false
	}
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
		return res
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

	// Explicit Deny Wins over Allow.
	effective := make([]string, 0, len(allowSet))
	for _, c := range api.AllCapabilities() {
		if _, allowed := allowSet[c]; allowed {
			if _, denied := denySet[c]; !denied {
				effective = append(effective, c)
			}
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

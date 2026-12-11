package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

const expiringSoonWindow = 30 * 24 * time.Hour

func inComplianceWindow(ts int64, filter compliance.Filter) bool {
	if filter.SinceUnixMilli > 0 && ts < filter.SinceUnixMilli {
		return false
	}
	if filter.UntilUnixMilli > 0 && ts > filter.UntilUnixMilli {
		return false
	}
	return true
}

// CollectComplianceReview builds the "permission_review" section snapshot for
// cross-domain compliance posture and periodic permission review exports.
func (s *Store) CollectComplianceReview(ctx context.Context, filter compliance.Filter) (compliance.SectionSnapshot, error) {
	st, err := s.store()
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	spaceID := strings.TrimSpace(filter.SpaceID)
	baseFilter := datastore.All()
	if spaceID != "" {
		baseFilter = datastore.Eq("spaceId", spaceID)
	}

	var policyDocs []nodePolicyDoc
	var ruleDocs []ruleDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.FindAllOp(colNodePolicies, baseFilter, &policyDocs, datastore.WithPrimaryRead()),
		datastore.FindAllOp(colRules, baseFilter, &ruleDocs, datastore.WithPrimaryRead()),
	}); err != nil {
		return compliance.SectionSnapshot{}, err
	}

	now := clock.Now(s.clock).UnixMilli()
	expiringCutoff := now + expiringSoonWindow.Milliseconds()

	var (
		protectedCount         int64
		stepUpCount            int64
		approvalCount          int64
		ipRestrictedCount      int64
		brokenInheritanceCount int64
		activeRulesCount       int64
		directUserRulesCount   int64
		explicitDenyRulesCount int64
		expiringSoonCount      int64
	)

	rows := make([]compliance.ReviewRow, 0, len(policyDocs)+len(ruleDocs))

	for _, pol := range policyDocs {
		if !isProtectedNodePolicy(pol) {
			continue
		}
		if !inComplianceWindow(pol.UpdatedAt, filter) {
			continue
		}
		protectedCount++
		flags := make([]string, 0, 4)
		if pol.RequireStepUp2FA {
			stepUpCount++
			flags = append(flags, "step_up_2fa")
		}
		if pol.ApprovalRequired {
			approvalCount++
			flags = append(flags, "approval_required")
		}
		if len(pol.AllowedCIDRs) > 0 {
			ipRestrictedCount++
			flags = append(flags, "ip_restricted("+strings.Join(pol.AllowedCIDRs, ",")+")")
		}
		if !pol.InheritParent {
			brokenInheritanceCount++
			flags = append(flags, "broken_inheritance")
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "permission_review",
			Category:     "protected_node_policy",
			ResourceType: api.TargetNode,
			ResourceID:   pol.NodeID,
			SpaceID:      pol.SpaceID,
			Subject:      pol.UpdatedBy,
			Status:       "active",
			Detail:       strings.Join(flags, "; "),
			UpdatedAt:    pol.UpdatedAt,
			Metadata: map[string]string{
				"inheritParent":    strconv.FormatBool(pol.InheritParent),
				"requireStepUp2FA": strconv.FormatBool(pol.RequireStepUp2FA),
				"approvalRequired": strconv.FormatBool(pol.ApprovalRequired),
				"allowedCidrs":     strings.Join(pol.AllowedCIDRs, ","),
			},
		})
	}

	for _, r := range ruleDocs {
		if r.ExpiresAt != nil && *r.ExpiresAt > 0 && *r.ExpiresAt <= now {
			continue
		}
		if !inComplianceWindow(r.UpdatedAt, filter) {
			continue
		}
		activeRulesCount++
		isDirectUser := r.PrincipalKind == api.PrincipalUser
		isDeny := r.Effect == api.EffectDeny
		var expiresAt int64
		expiringSoon := false
		if r.ExpiresAt != nil && *r.ExpiresAt > 0 {
			expiresAt = *r.ExpiresAt
			if expiresAt <= expiringCutoff {
				expiringSoon = true
			}
		}
		if isDirectUser {
			directUserRulesCount++
		}
		if isDeny {
			explicitDenyRulesCount++
		}
		if expiringSoon {
			expiringSoonCount++
		}
		if !isDirectUser && !isDeny && !expiringSoon {
			continue
		}

		category := "direct_acl_rule"
		if isDeny {
			category = "explicit_deny_rule"
		} else if expiringSoon {
			category = "expiring_acl_rule"
		}
		status := "active"
		if expiringSoon {
			status = "expiring_soon"
		}
		subject := r.PrincipalKind
		if r.PrincipalID != "" {
			subject = r.PrincipalKind + ":" + r.PrincipalID
		}
		meta := map[string]string{
			"ruleId":        r.RuleID,
			"effect":        r.Effect,
			"principalKind": r.PrincipalKind,
			"expiringSoon":  strconv.FormatBool(expiringSoon),
		}
		if r.PrincipalID != "" {
			meta["principalId"] = r.PrincipalID
		}
		if r.PresetKey != "" {
			meta["presetKey"] = r.PresetKey
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "permission_review",
			Category:     category,
			ResourceType: r.TargetKind,
			ResourceID:   r.TargetID,
			SpaceID:      r.SpaceID,
			Subject:      subject,
			Status:       status,
			Detail:       fmt.Sprintf("%s [%s]", r.Effect, strings.Join(r.Capabilities, ",")),
			ExpiresAt:    expiresAt,
			UpdatedAt:    r.UpdatedAt,
			Metadata:     meta,
		})
	}

	slices.SortFunc(rows, func(a, b compliance.ReviewRow) int {
		if c := cmp.Compare(a.Category, b.Category); c != 0 {
			return c
		}
		if c := cmp.Compare(a.SpaceID, b.SpaceID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ResourceID, b.ResourceID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Subject, b.Subject); c != 0 {
			return c
		}
		if c := cmp.Compare(b.UpdatedAt, a.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.Detail, b.Detail)
	})

	return compliance.SectionSnapshot{
		Section: "permission_review",
		Summary: map[string]any{
			"protectedDirectoriesCount": protectedCount,
			"protectedNodesCount":       protectedCount,
			"stepUpProtectedCount":      stepUpCount,
			"approvalProtectedCount":    approvalCount,
			"ipRestrictedCount":         ipRestrictedCount,
			"brokenInheritanceCount":    brokenInheritanceCount,
			"activeAclRulesCount":       activeRulesCount,
			"directAclRulesCount":       directUserRulesCount,
			"explicitDenyRulesCount":    explicitDenyRulesCount,
			"expiringRules30dCount":     expiringSoonCount,
		},
		Rows: rows,
	}, nil
}

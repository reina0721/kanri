package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
)

func inComplianceWindow(ts int64, filter compliance.Filter) bool {
	if filter.SinceUnixMilli > 0 && ts < filter.SinceUnixMilli {
		return false
	}
	if filter.UntilUnixMilli > 0 && ts > filter.UntilUnixMilli {
		return false
	}
	return true
}

// ComplianceSnapshot builds retention's own "retention" compliance posture and review section.
func (s *Store) ComplianceSnapshot(ctx context.Context, filter compliance.Filter) (compliance.SectionSnapshot, error) {
	st, err := s.ds()
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	spaceID := strings.TrimSpace(filter.SpaceID)
	baseFilter := datastore.All()
	if spaceID != "" {
		baseFilter = datastore.Eq("spaceId", spaceID)
	}

	var holdDocs []legalHoldDoc
	var wormDocs []wormPolicyDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.FindAllOp(LegalHoldsCol, baseFilter, &holdDocs, datastore.WithPrimaryRead()),
		datastore.FindAllOp(WORMPoliciesCol, baseFilter, &wormDocs, datastore.WithPrimaryRead()),
	}); err != nil {
		return compliance.SectionSnapshot{}, err
	}

	now := clock.Now(s.clock).UnixMilli()
	pinFilter := datastore.Or(
		datastore.Eq("retainUntil", int64(0)),
		datastore.Gt("retainUntil", now),
	)
	if spaceID != "" {
		pinFilter = datastore.And(datastore.Eq("spaceId", spaceID), pinFilter)
	}
	pinnedCount, err := st.Collection(PinnedBlobsCol).Count(ctx, pinFilter)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}

	var (
		legalHoldsActive           int64
		legalHoldsReleased         int64
		wormPoliciesActive         int64
		complianceModeWormPolicies int64
		governanceModeWormPolicies int64
	)

	rows := make([]compliance.ReviewRow, 0, len(holdDocs)+len(wormDocs))
	hasWindow := filter.SinceUnixMilli > 0 || filter.UntilUnixMilli > 0

	for _, h := range holdDocs {
		if h.Status == api.HoldStatusActive {
			legalHoldsActive++
		} else {
			legalHoldsReleased++
		}
		ts := h.CreatedAt
		if h.Status == api.HoldStatusReleased && h.ReleasedAt > 0 {
			ts = h.ReleasedAt
		}
		if h.Status != api.HoldStatusActive && !hasWindow {
			continue
		}
		if !inComplianceWindow(ts, filter) {
			continue
		}
		detail := h.Reason
		if h.CaseNumber != "" {
			if detail != "" {
				detail = "case=" + h.CaseNumber + "; " + detail
			} else {
				detail = "case=" + h.CaseNumber
			}
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "retention",
			Category:     "legal_hold",
			ResourceType: h.ScopeType,
			ResourceID:   h.TargetID,
			ResourceName: h.Name,
			SpaceID:      h.SpaceID,
			Subject:      h.CreatedBy,
			Status:       h.Status,
			Detail:       detail,
			UpdatedAt:    ts,
			Metadata: map[string]string{
				"holdId":     h.HoldID,
				"caseNumber": h.CaseNumber,
				"scopeType":  h.ScopeType,
			},
		})
	}

	for _, w := range wormDocs {
		if w.Enabled {
			wormPoliciesActive++
			if w.Mode == api.WORMModeCompliance {
				complianceModeWormPolicies++
			} else {
				governanceModeWormPolicies++
			}
		}
		if !inComplianceWindow(w.UpdatedAt, filter) {
			continue
		}
		status := "disabled"
		if w.Enabled {
			status = "enabled"
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "retention",
			Category:     "worm_policy",
			ResourceType: w.ScopeType,
			ResourceID:   w.TargetID,
			ResourceName: w.Name,
			SpaceID:      w.SpaceID,
			Subject:      w.UpdatedBy,
			Status:       status,
			Detail:       fmt.Sprintf("mode=%s retentionDays=%d immutableEdits=%t", w.Mode, w.RetentionDays, w.ImmutableEdits),
			UpdatedAt:    w.UpdatedAt,
			Metadata: map[string]string{
				"policyId":       w.PolicyID,
				"mode":           w.Mode,
				"retentionDays":  strconv.Itoa(w.RetentionDays),
				"immutableEdits": strconv.FormatBool(w.ImmutableEdits),
			},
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
		if c := cmp.Compare(b.UpdatedAt, a.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ResourceName, b.ResourceName)
	})

	return compliance.SectionSnapshot{
		Section: "retention",
		Summary: map[string]any{
			"legalHoldsActive":           legalHoldsActive,
			"legalHoldsReleased":         legalHoldsReleased,
			"wormPoliciesActive":         wormPoliciesActive,
			"complianceModeWormPolicies": complianceModeWormPolicies,
			"governanceModeWormPolicies": governanceModeWormPolicies,
			"pinnedBlobsCount":           pinnedCount,
		},
		Rows: rows,
	}, nil
}

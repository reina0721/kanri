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
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

func inWindow(ts int64, filter compliance.Filter) bool {
	if filter.SinceUnixMilli > 0 && ts < filter.SinceUnixMilli {
		return false
	}
	if filter.UntilUnixMilli > 0 && ts > filter.UntilUnixMilli {
		return false
	}
	return true
}

// CollectComplianceSnapshot builds the "dlp_and_labels" section snapshot for
// cross-domain compliance posture and periodic review reports.
func (s *Store) CollectComplianceSnapshot(ctx context.Context, filter compliance.Filter) (compliance.SectionSnapshot, error) {
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	st, err := s.store()
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	labels, err := datastore.FindAll[sensitivityLabelDoc](
		ctx,
		st.Collection(colSensitivityLabels),
		datastore.All(),
		datastore.WithSort(datastore.Desc("rank"), datastore.Asc("key"), datastore.Asc("labelId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	activeGrants, err := st.Collection(colGrants).Count(ctx, datastore.Gt("expiresAt", now))
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}

	var enabledLabels int64
	rows := make([]compliance.ReviewRow, 0, len(labels)+1)

	rows = append(rows, compliance.ReviewRow{
		Section:      "dlp_and_labels",
		Category:     "dlp_policy",
		ResourceType: "policy",
		ResourceID:   policy.Namespace,
		ResourceName: policy.Namespace,
		Status:       "active",
		Detail: fmt.Sprintf(
			"downloadAllow=%d downloadDeny=%d syncAllow=%d syncDeny=%d trustedInternal=%d stepUpAcl=%t stepUpDownload=%t labelsEnabled=%t",
			len(cfg.DownloadAllowedCIDRs),
			len(cfg.DownloadDeniedCIDRs),
			len(cfg.SyncAllowedCIDRs),
			len(cfg.SyncDeniedCIDRs),
			len(cfg.TrustedInternalCIDRs),
			cfg.RequireStepUpOnACLChange,
			cfg.RequireStepUpOnSensitiveDownload,
			cfg.SensitivityLabelsEnabled,
		),
		Metadata: map[string]string{
			"downloadAllowlistCount":    strconv.Itoa(len(cfg.DownloadAllowedCIDRs)),
			"downloadDenylistCount":     strconv.Itoa(len(cfg.DownloadDeniedCIDRs)),
			"syncAllowlistCount":        strconv.Itoa(len(cfg.SyncAllowedCIDRs)),
			"syncDenylistCount":         strconv.Itoa(len(cfg.SyncDeniedCIDRs)),
			"trustedInternalCidrsCount": strconv.Itoa(len(cfg.TrustedInternalCIDRs)),
			"sensitivityLabelsEnabled":  strconv.FormatBool(cfg.SensitivityLabelsEnabled),
		},
	})

	for _, lbl := range labels {
		if lbl.Enabled {
			enabledLabels++
		}
		if !inWindow(lbl.UpdatedAt, filter) {
			continue
		}
		status := "disabled"
		if lbl.Enabled {
			status = "enabled"
		}
		controls := make([]string, 0, 6)
		if lbl.ForceWatermark {
			controls = append(controls, "force_watermark")
		}
		if lbl.ForbidPublicShare {
			controls = append(controls, "forbid_public_share")
		}
		if lbl.ForbidAnyShare {
			controls = append(controls, "forbid_any_share")
		}
		if lbl.RequireStepUp2FA {
			controls = append(controls, "require_step_up_2fa")
		}
		if lbl.DisableDownload {
			controls = append(controls, "disable_download")
		}
		if len(lbl.AllowedCIDRs) > 0 {
			controls = append(controls, "allowed_cidrs("+strings.Join(lbl.AllowedCIDRs, ",")+")")
		}
		detail := fmt.Sprintf("key=%s rank=%d", lbl.Key, lbl.Rank)
		if len(controls) > 0 {
			detail += " controls=" + strings.Join(controls, ",")
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "dlp_and_labels",
			Category:     "sensitivity_label",
			ResourceType: "sensitivity_label",
			ResourceID:   lbl.LabelID,
			ResourceName: lbl.Name,
			Subject:      lbl.CreatedBy,
			Status:       status,
			Detail:       detail,
			UpdatedAt:    lbl.UpdatedAt,
			Metadata: map[string]string{
				"key":               lbl.Key,
				"rank":              strconv.Itoa(lbl.Rank),
				"color":             lbl.Color,
				"forceWatermark":    strconv.FormatBool(lbl.ForceWatermark),
				"forbidPublicShare": strconv.FormatBool(lbl.ForbidPublicShare),
				"forbidAnyShare":    strconv.FormatBool(lbl.ForbidAnyShare),
				"requireStepUp2FA":  strconv.FormatBool(lbl.RequireStepUp2FA),
				"disableDownload":   strconv.FormatBool(lbl.DisableDownload),
				"allowedCidrs":      strings.Join(lbl.AllowedCIDRs, ","),
			},
		})
	}

	slices.SortFunc(rows, func(a, b compliance.ReviewRow) int {
		if c := cmp.Compare(a.Category, b.Category); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ResourceName, b.ResourceName); c != 0 {
			return c
		}
		return cmp.Compare(a.ResourceID, b.ResourceID)
	})

	return compliance.SectionSnapshot{
		Section: "dlp_and_labels",
		Summary: map[string]any{
			"sensitivityLabelsEnabled":         cfg.SensitivityLabelsEnabled,
			"sensitivityLabelsTotal":           int64(len(labels)),
			"sensitivityLabelsEnabledCount":    enabledLabels,
			"downloadAllowlistCount":           len(cfg.DownloadAllowedCIDRs),
			"downloadDenylistCount":            len(cfg.DownloadDeniedCIDRs),
			"syncAllowlistCount":               len(cfg.SyncAllowedCIDRs),
			"syncDenylistCount":                len(cfg.SyncDeniedCIDRs),
			"trustedInternalCidrsCount":        len(cfg.TrustedInternalCIDRs),
			"requireStepUpOnAclChange":         cfg.RequireStepUpOnACLChange,
			"requireStepUpOnSensitiveDownload": cfg.RequireStepUpOnSensitiveDownload,
			"stepUpTtlMinutes":                 cfg.StepUpTTLMinutes,
			"activeStepUpGrantsCount":          activeGrants,
		},
		Rows: rows,
	}, nil
}

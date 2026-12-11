package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

type staticCfg struct {
	raw []byte
}

func (c staticCfg) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	if len(c.raw) == 0 {
		return nil, 0, false, nil
	}
	return c.raw, 1, true, nil
}

func newTestDLPStore(t *testing.T, cfgJSON string, clk fixedClock) *Store {
	t.Helper()
	ms := memstore.New("dlp-test")
	for _, sc := range Schemas() {
		if err := ms.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatalf("EnsureSchema(%s): %v", sc.Collection, err)
		}
	}
	router := memstore.NewRouter(ms, nil)
	var rcfg staticCfg
	if cfgJSON != "" {
		rcfg = staticCfg{raw: []byte(cfgJSON)}
	}
	return New(router.For(OwnerID), rcfg, nil, nil, nil, clk)
}

func TestIPDenyOverridesAllowlistAndTrustedCIDRs(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := newTestDLPStore(t, `{
		"downloadAllowedCidrs": "10.0.0.0/8, 203.0.113.0/24",
		"downloadDeniedCidrs": ["10.0.0.5/32"],
		"syncAllowedCidrs": "10.0.0.0/8",
		"syncDeniedCidrs": ["10.0.0.6/32"],
		"trustedInternalCidrs": "10.0.0.0/8"
	}`, fixedClock{t: now})
	ctx := t.Context()

	// Download deny overrides both allowlist and trustedInternalCidrs.
	if res := st.CheckDownloadIP(ctx, "10.0.0.5", []string{"10.0.0.0/24"}); res.Allowed || res.Reason != "download_cidr_denied" {
		t.Fatalf("expected download_cidr_denied, got %+v", res)
	}
	// Trusted internal IP not denied bypasses restrictive node allowlist.
	if res := st.CheckDownloadIP(ctx, "10.0.0.10", []string{"203.0.113.0/24"}); !res.Allowed {
		t.Fatalf("expected trusted internal IP to be allowed, got %+v", res)
	}
	// Sync deny overrides sync allowlist and trustedInternalCidrs.
	if res := st.CheckSyncIP(ctx, "10.0.0.6"); res.Allowed || res.Reason != "sync_cidr_denied" {
		t.Fatalf("expected sync_cidr_denied, got %+v", res)
	}
	// Sync trusted internal IP not denied is allowed.
	if res := st.CheckSyncIP(ctx, "10.0.0.7"); !res.Allowed {
		t.Fatalf("expected sync trusted internal IP allowed, got %+v", res)
	}

	// EvaluateIP with draft overrides tests hypothetical policy without mutating active config.
	evalRes, err := st.EvaluateIP(ctx, api.IPTestInput{
		ClientIP:            "198.51.100.42",
		Scope:               api.IPScopeDownload,
		OverrideDeniedCIDRs: []string{"198.51.100.0/24"},
		HasOverrideDenied:   true,
	})
	if err != nil || evalRes.Allowed || evalRes.MatchKind != api.IPMatchDenied || evalRes.MatchedRule != "198.51.100.0/24" {
		t.Fatalf("expected draft deny match, got res=%+v err=%v", evalRes, err)
	}
}

func TestSensitivityLabelCRUDResolvePolicyAndComplianceSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := newTestDLPStore(t, `{"sensitivityLabelsEnabled": true}`, fixedClock{t: now})
	ctx := t.Context()

	// 1. Create labels.
	internalLbl, err := st.CreateSensitivityLabel(ctx, api.CreateSensitivityLabelInput{
		Key:               "internal",
		Name:              "Internal",
		Description:       "Company internal only",
		Color:             "#2563eb",
		Rank:              10,
		ForceWatermark:    true,
		ForbidPublicShare: true,
		AllowedCIDRs:      []string{"10.0.0.0/8", "192.168.0.0/16"},
		ActorAccountID:    "admin-1",
		Now:               now.UnixMilli(),
	})
	if err != nil {
		t.Fatalf("CreateSensitivityLabel internal: %v", err)
	}

	// Duplicate key rejected with ErrLabelKeyTaken.
	if _, err := st.CreateSensitivityLabel(ctx, api.CreateSensitivityLabelInput{
		Key:  "INTERNAL",
		Name: "Dup",
		Now:  now.UnixMilli(),
	}); !errors.Is(err, api.ErrLabelKeyTaken) {
		t.Fatalf("expected ErrLabelKeyTaken, got %v", err)
	}

	secretLbl, err := st.CreateSensitivityLabel(ctx, api.CreateSensitivityLabelInput{
		Key:              "top_secret",
		Name:             "Top Secret",
		Color:            "#dc2626",
		Rank:             90,
		RequireStepUp2FA: true,
		ForbidAnyShare:   true,
		AllowedCIDRs:     []string{"10.20.0.0/16"},
		ActorAccountID:   "admin-1",
		Now:              now.UnixMilli() + 1,
	})
	if err != nil {
		t.Fatalf("CreateSensitivityLabel top_secret: %v", err)
	}

	disabled := false
	disabledLbl, err := st.CreateSensitivityLabel(ctx, api.CreateSensitivityLabelInput{
		Key:             "legacy_lock",
		Name:            "Legacy Disabled",
		Rank:            999,
		Enabled:         &disabled,
		DisableDownload: true,
		ActorAccountID:  "admin-1",
		Now:             now.UnixMilli() + 2,
	})
	if err != nil {
		t.Fatalf("CreateSensitivityLabel disabled: %v", err)
	}

	// ListSensitivityLabels(enabledOnly=true) returns only enabled labels sorted by rank DESC.
	enabledList, err := st.ListSensitivityLabels(ctx, true)
	if err != nil || len(enabledList) != 2 || enabledList[0].Key != "top_secret" || enabledList[1].Key != "internal" {
		t.Fatalf("unexpected enabled list: %+v err=%v", enabledList, err)
	}

	// ResolveEffectivePolicy ignores disabled labels, picks highest enabled rank as primary,
	// OR-merges booleans, and intersects non-empty CIDRs.
	eff, err := st.ResolveEffectivePolicy(ctx, []string{internalLbl.LabelID, secretLbl.LabelID, disabledLbl.LabelID})
	if err != nil {
		t.Fatalf("ResolveEffectivePolicy: %v", err)
	}
	if eff.LabelID != secretLbl.LabelID || eff.Key != "top_secret" || eff.Rank != 90 {
		t.Fatalf("unexpected primary label: %+v", eff)
	}
	if !eff.ForceWatermark || !eff.ForbidPublicShare || !eff.ForbidAnyShare || !eff.RequireStepUp2FA || eff.DisableDownload {
		t.Fatalf("unexpected merged flags: %+v", eff)
	}
	if !slices.Equal(eff.AllowedCidrs, []string{"10.20.0.0/16"}) {
		t.Fatalf("expected intersected CIDRs [10.20.0.0/16], got %v", eff.AllowedCidrs)
	}

	// Disjoint CIDRs fail closed with DisableDownload=true.
	disjointLbl, err := st.CreateSensitivityLabel(ctx, api.CreateSensitivityLabelInput{
		Key:          "dmz_only",
		Name:         "DMZ Only",
		Rank:         50,
		AllowedCIDRs: []string{"172.16.0.0/12"},
		Now:          now.UnixMilli() + 3,
	})
	if err != nil {
		t.Fatalf("CreateSensitivityLabel dmz_only: %v", err)
	}
	effDisjoint, err := st.ResolveEffectivePolicy(ctx, []string{secretLbl.LabelID, disjointLbl.LabelID})
	if err != nil {
		t.Fatalf("ResolveEffectivePolicy disjoint: %v", err)
	}
	if !effDisjoint.DisableDownload {
		t.Fatalf("expected disjoint CIDRs to fail closed with DisableDownload=true, got %+v", effDisjoint)
	}

	// Update label.
	newName := "Top Secret Revised"
	updated, err := st.UpdateSensitivityLabel(ctx, api.UpdateSensitivityLabelInput{
		LabelID: secretLbl.LabelID,
		Name:    &newName,
		Now:     now.UnixMilli() + 10,
	})
	if err != nil || updated.Name != newName {
		t.Fatalf("UpdateSensitivityLabel: got %+v err=%v", updated, err)
	}

	// Compliance snapshot ("dlp_and_labels").
	snap, err := st.CollectComplianceSnapshot(ctx, compliance.Filter{})
	if err != nil {
		t.Fatalf("CollectComplianceSnapshot: %v", err)
	}
	if snap.Section != "dlp_and_labels" {
		t.Fatalf("expected section dlp_and_labels, got %q", snap.Section)
	}
	if snap.Summary["sensitivityLabelsTotal"] != int64(4) || snap.Summary["sensitivityLabelsEnabledCount"] != int64(3) {
		t.Fatalf("unexpected compliance summary: %+v", snap.Summary)
	}
	if len(snap.Rows) != 5 { // 1 policy row + 4 label rows
		t.Fatalf("expected 5 rows, got %d", len(snap.Rows))
	}

	// Delete label + NotFound on repeat delete.
	if err := st.DeleteSensitivityLabel(ctx, disjointLbl.LabelID); err != nil {
		t.Fatalf("DeleteSensitivityLabel: %v", err)
	}
	if err := st.DeleteSensitivityLabel(ctx, disjointLbl.LabelID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}

	// Respect sensitivityLabelsEnabled=false switch.
	stDisabled := newTestDLPStore(t, `{"sensitivityLabelsEnabled": false}`, fixedClock{t: now})
	effOff, err := stDisabled.ResolveEffectivePolicy(ctx, []string{secretLbl.LabelID})
	if err != nil || effOff.LabelID != "" || effOff.ForceWatermark || effOff.DisableDownload {
		t.Fatalf("expected zero policy when switch is off, got %+v err=%v", effOff, err)
	}
}

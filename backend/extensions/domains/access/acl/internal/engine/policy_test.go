package engine

import (
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

func TestEvaluateNodePolicyInheritance(t *testing.T) {
	snap := SpaceSnapshot{
		SpaceID:          "sp-1",
		BreakInheritance: map[string]bool{"child": true},
		Policies: map[string]api.NodePolicy{
			"rootFolder": {
				SpaceID:          "sp-1",
				NodeID:           "rootFolder",
				InheritParent:    true,
				RequireStepUp2FA: true,
				ApprovalRequired: true,
				AllowedCIDRs:     []string{"10.0.0.0/8"},
			},
			"child": {
				SpaceID:       "sp-1",
				NodeID:        "child",
				InheritParent: false,
				AllowedCIDRs:  []string{"10.1.0.0/16"},
			},
		},
	}

	eff := EvaluateNodePolicy(snap, "leafDoc", []string{"rootFolder", "child"})
	if !eff.RequireStepUp2FA {
		t.Fatal("expected RequireStepUp2FA to be inherited from ancestor folder")
	}
	if !eff.ApprovalRequired {
		t.Fatal("expected ApprovalRequired to be inherited from ancestor folder")
	}
	if !slices.Equal(eff.AllowedCIDRs, []string{"10.1.0.0/16"}) {
		t.Fatalf("expected child narrower CIDR allowlist to apply, got %v", eff.AllowedCIDRs)
	}
}

func TestNormalizeAllowedCIDRs(t *testing.T) {
	out, ok := NormalizeAllowedCIDRs([]string{"10.0.1.5/8", "192.168.1.10", "10.0.0.0/8"})
	if !ok {
		t.Fatal("expected valid CIDRs")
	}
	if !slices.Equal(out, []string{"10.0.0.0/8", "192.168.1.10"}) {
		t.Fatalf("unexpected normalized CIDRs: %v", out)
	}
	if _, ok := NormalizeAllowedCIDRs([]string{"not-a-cidr"}); ok {
		t.Fatal("expected invalid CIDR to be rejected")
	}
}

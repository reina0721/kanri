package policy

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
)

type staticCfgReader struct {
	raw []byte
}

func (r staticCfgReader) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	if len(r.raw) == 0 {
		return nil, 0, false, nil
	}
	return r.raw, 1, true, nil
}

func TestMatchesAllowlist(t *testing.T) {
	if !MatchesAllowlist("203.0.113.5", nil) {
		t.Fatal("empty allowlist should permit all IPs")
	}
	cidrs := ParseCIDRList("10.0.0.0/8, 192.168.10.25\nfd00:1234::/32")
	if !MatchesAllowlist("10.24.0.9", cidrs) {
		t.Fatal("expected IPv4 inside CIDR to be allowed")
	}
	if !MatchesAllowlist("::ffff:10.24.0.9", cidrs) {
		t.Fatal("expected IPv4-mapped IPv6 inside CIDR to be allowed")
	}
	if !MatchesAllowlist("192.168.10.25", cidrs) {
		t.Fatal("expected exact single IP entry to match")
	}
	if !MatchesAllowlist("fd00:1234::55", cidrs) {
		t.Fatal("expected IPv6 inside CIDR to be allowed")
	}
	if MatchesAllowlist("198.51.100.7", cidrs) {
		t.Fatal("expected external IP to be denied")
	}
	if MatchesAllowlist("not-an-ip", cidrs) {
		t.Fatal("expected unparseable IP to fail closed when allowlist is active")
	}
}

func TestSchemaAndReadDefaultsAndOverrides(t *testing.T) {
	spec := Schema()
	byKey := make(map[string]runtimecfg.FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields {
		byKey[f.Key] = f
	}
	if byKey["downloadDeniedCidrs"].Type != runtimecfg.TypeStringList {
		t.Fatalf("downloadDeniedCidrs type = %q, want string_list", byKey["downloadDeniedCidrs"].Type)
	}
	if byKey["syncDeniedCidrs"].Type != runtimecfg.TypeStringList {
		t.Fatalf("syncDeniedCidrs type = %q, want string_list", byKey["syncDeniedCidrs"].Type)
	}
	if byKey["sensitivityLabelsEnabled"].Type != runtimecfg.TypeBool || byKey["sensitivityLabelsEnabled"].Default != true {
		t.Fatalf("unexpected sensitivityLabelsEnabled spec: %+v", byKey["sensitivityLabelsEnabled"])
	}

	def, err := Read(t.Context(), nil)
	if err != nil {
		t.Fatalf("Read defaults: %v", err)
	}
	if !def.SensitivityLabelsEnabled {
		t.Fatal("expected SensitivityLabelsEnabled default true")
	}

	raw := []byte(`{
		"downloadAllowedCidrs": "10.0.0.0/8, 203.0.113.0/24",
		"downloadDeniedCidrs": ["10.9.9.9/32", "198.51.100.0/24"],
		"syncDeniedCidrs": ["203.0.113.77"],
		"trustedInternalCidrs": "10.0.0.0/8",
		"sensitivityLabelsEnabled": false
	}`)
	cfg, err := Read(t.Context(), staticCfgReader{raw: raw})
	if err != nil {
		t.Fatalf("Read custom: %v", err)
	}
	if cfg.SensitivityLabelsEnabled {
		t.Fatal("expected SensitivityLabelsEnabled false")
	}
	if !slices.Equal(cfg.DownloadDeniedCIDRs, []string{"10.9.9.9/32", "198.51.100.0/24"}) {
		t.Fatalf("unexpected DownloadDeniedCIDRs: %v", cfg.DownloadDeniedCIDRs)
	}
	if !slices.Equal(cfg.SyncDeniedCIDRs, []string{"203.0.113.77"}) {
		t.Fatalf("unexpected SyncDeniedCIDRs: %v", cfg.SyncDeniedCIDRs)
	}
}

func TestEvaluateIPPrecedence(t *testing.T) {
	denied := []string{"10.0.0.99/32", "198.51.100.0/24"}
	trusted := []string{"10.0.0.0/8"}
	globalAllowed := []string{"203.0.113.0/24", "10.0.0.0/16"}
	nodeAllowed := []string{"203.0.113.128/25"}

	// 1. Denied overrides BOTH trusted internal AND allowlist!
	res := EvaluateIP("10.0.0.99", api.IPScopeDownload, denied, trusted, globalAllowed, nodeAllowed, true)
	if res.Allowed || res.MatchKind != api.IPMatchDenied || res.MatchedRule != "10.0.0.99/32" {
		t.Fatalf("expected denied override over trusted+allowlist, got %+v", res)
	}

	// 2. Trusted internal IP not in denied is explicitly allowed even if outside nodeAllowlist.
	res = EvaluateIP("10.1.2.3", api.IPScopeDownload, denied, trusted, globalAllowed, nodeAllowed, true)
	if !res.Allowed || res.MatchKind != api.IPMatchTrusted || res.MatchedRule != "10.0.0.0/8" {
		t.Fatalf("expected trusted allow, got %+v", res)
	}

	// 3. Global + node allowlist intersection: IP inside both -> node_allowlist.
	res = EvaluateIP("203.0.113.150", api.IPScopeDownload, denied, trusted, globalAllowed, nodeAllowed, true)
	if !res.Allowed || res.MatchKind != api.IPMatchNodeAllowlist || res.MatchedRule != "203.0.113.128/25" {
		t.Fatalf("expected node_allowlist match, got %+v", res)
	}

	// 4. Inside global allowlist but outside node allowlist -> not_in_allowlist.
	res = EvaluateIP("203.0.113.10", api.IPScopeDownload, denied, trusted, globalAllowed, nodeAllowed, true)
	if res.Allowed || res.MatchKind != api.IPMatchNotInAllowlist || res.Reason != "node_download_cidr_denied" {
		t.Fatalf("expected node allowlist rejection, got %+v", res)
	}

	// 5. Global allowlist only (no node allowlist).
	res = EvaluateIP("203.0.113.10", api.IPScopeDownload, denied, trusted, globalAllowed, nil, true)
	if !res.Allowed || res.MatchKind != api.IPMatchGlobalAllowlist || res.MatchedRule != "203.0.113.0/24" {
		t.Fatalf("expected global_allowlist match, got %+v", res)
	}

	// 6. Default allow when no allowlist or matching deny/trusted.
	res = EvaluateIP("192.0.2.5", api.IPScopeDownload, nil, nil, nil, nil, true)
	if !res.Allowed || res.MatchKind != api.IPMatchDefaultAllow {
		t.Fatalf("expected default_allow, got %+v", res)
	}

	// 7. Invalid IP fails closed.
	res = EvaluateIP("not-an-ip", api.IPScopeDownload, nil, nil, nil, nil, true)
	if res.Allowed || res.MatchKind != api.IPMatchInvalidIP {
		t.Fatalf("expected invalid_ip rejection, got %+v", res)
	}
}

func TestIntersectCIDRs(t *testing.T) {
	merged, disjoint := IntersectCIDRs([][]string{
		{"10.0.0.0/8", "192.168.0.0/16"},
		{},
		{"10.20.0.0/16", "172.16.0.0/12"},
	})
	if disjoint || !slices.Equal(merged, []string{"10.20.0.0/16"}) {
		t.Fatalf("expected [10.20.0.0/16], got merged=%v disjoint=%v", merged, disjoint)
	}

	merged2, disjoint2 := IntersectCIDRs([][]string{
		{"10.0.0.0/8"},
		{"192.168.1.0/24"},
	})
	if !disjoint2 || len(merged2) != 0 {
		t.Fatalf("expected disjoint=true, got merged=%v disjoint=%v", merged2, disjoint2)
	}
}

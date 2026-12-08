package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

func TestToRuleMatchDTOsCamelCaseJSON(t *testing.T) {
	matches := []api.RuleMatch{
		{
			RuleID:            "rule-1",
			TargetKind:        "node",
			TargetID:          "node-1",
			PrincipalKind:     "team",
			PrincipalID:       "team-1",
			Effect:            "deny",
			Capabilities:      nil,
			PresetKey:         "viewer",
			InheritToChildren: true,
			BlockedByNodeID:   "folder-9",
		},
	}
	raw, err := json.Marshal(toRuleMatchDTOs(matches))
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{
		`"ruleId":"rule-1"`,
		`"targetKind":"node"`,
		`"principalKind":"team"`,
		`"capabilities":[]`,
		`"blockedByNodeId":"folder-9"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in %s", want, body)
		}
	}
	if strings.Contains(body, `"RuleID"`) || strings.Contains(body, `"BlockedByNodeID"`) {
		t.Fatalf("PascalCase leak in explain rule matches: %s", body)
	}
}

package schemas

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

func TestSchemaValidationAndSensitiveRedaction(t *testing.T) {
	reg := NewSchemas()
	minVal := 1.0
	maxVal := 10.0
	if err := reg.AddSchema(runtimecfg.SchemaSpec{
		Namespace: "test.service",
		Owner:     "domains.test",
		Fields: []runtimecfg.FieldSpec{
			{Key: "retries", Type: runtimecfg.TypeInt, Default: 3, Min: &minVal, Max: &maxVal, HotReload: true},
			{Key: "timeout", Type: runtimecfg.TypeDuration, Default: "5s", HotReload: true},
			{Key: "apiKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
		},
	}); err != nil {
		t.Fatal(err)
	}

	spec, ok := reg.Lookup("test.service")
	if !ok {
		t.Fatal("expected test.service schema")
	}
	_, issues := ValidateValues(spec, map[string]any{
		"retries": 99,
		"timeout": "not-a-duration",
		"unknown": true,
	}, nil)
	if len(issues) != 3 {
		t.Fatalf("expected 3 validation issues, got %+v", issues)
	}

	norm, issues := ValidateValues(spec, map[string]any{
		"retries": 5,
		"timeout": "10s",
		"apiKey":  RedactedSentinel,
	}, map[string]any{
		"apiKey": "super-secret-value",
	})
	if len(issues) != 0 {
		t.Fatalf("unexpected validation issues: %+v", issues)
	}
	if norm["apiKey"] != "super-secret-value" {
		t.Fatalf("expected preserved secret, got %v", norm["apiKey"])
	}
	redacted := RedactSensitive(spec, norm)
	if redacted["apiKey"] != RedactedSentinel {
		t.Fatalf("expected redacted sentinel on read, got %v", redacted["apiKey"])
	}
}

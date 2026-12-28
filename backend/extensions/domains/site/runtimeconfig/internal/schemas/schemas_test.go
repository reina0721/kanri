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

func TestSitePortalWorkspaceExperienceSchemaValidation(t *testing.T) {
	spec := DefaultSitePortalSchema()

	norm, issues := ValidateValues(spec, map[string]any{
		"workspaceEnabledSuites":                 []any{"doc", "sheet", "bitable"},
		"workspaceDefaultHomeModules":            []any{"spaces", "recent", "quick_launch"},
		"workspaceZeroModalCreation":             false,
		"workspaceDefaultDocWidth":               "wide",
		"workspaceSidePeekEnabled":               false,
		"workspaceAutoCollapseTreeOnFocusRoutes": false,
		"workspaceTabStripMode":                  "compact",
	}, nil)
	if len(issues) != 0 {
		t.Fatalf("expected valid workspace policies to pass, got issues: %+v", issues)
	}
	if norm["workspaceDefaultDocWidth"] != "wide" {
		t.Fatalf("expected wide doc width, got %v", norm["workspaceDefaultDocWidth"])
	}
	if norm["workspaceTabStripMode"] != "compact" {
		t.Fatalf("expected compact tab strip mode, got %v", norm["workspaceTabStripMode"])
	}

	_, issues = ValidateValues(spec, map[string]any{
		"workspaceEnabledSuites":      []any{"doc", "unknown_suite"},
		"workspaceDefaultHomeModules": []any{"spaces", "invalid_module"},
		"workspaceDefaultDocWidth":    "ultra",
		"workspaceTabStripMode":       "full_bar",
	}, nil)
	if len(issues) != 4 {
		t.Fatalf("expected 4 enum validation issues, got %+v", issues)
	}
	for _, issue := range issues {
		if issue.Code != "validation.invalid_enum" {
			t.Fatalf("expected validation.invalid_enum, got %+v", issue)
		}
	}
}

func TestSitePortalEditorSyncPolicySchemaValidation(t *testing.T) {
	spec := DefaultSitePortalSchema()
	defaults := DefaultValues(spec)
	if defaults["editorConflictPolicy"] != "auto_merge_clean" ||
		defaults["editorAutoSaveDebounceMs"] != 1500 ||
		defaults["editorAutoSaveMaxWaitMs"] != 10000 ||
		defaults["editorMaxTransientSaveRetries"] != 2 {
		t.Fatalf("unexpected default editor sync policies: %+v", defaults)
	}
	if RequiresRestart(spec, map[string]any{
		"editorConflictPolicy":          "prompt_always",
		"editorAutoSaveDebounceMs":      800,
		"editorAutoSaveMaxWaitMs":       15000,
		"editorMaxTransientSaveRetries": 3,
	}) {
		t.Fatal("expected editor sync policies to be hot-reloadable")
	}

	norm, issues := ValidateValues(spec, map[string]any{
		"editorConflictPolicy":          "auto_branch_copy",
		"editorAutoSaveDebounceMs":      400,
		"editorAutoSaveMaxWaitMs":       60000,
		"editorMaxTransientSaveRetries": 0,
	}, nil)
	if len(issues) != 0 {
		t.Fatalf("expected valid editor sync policies to pass, got issues: %+v", issues)
	}
	if norm["editorConflictPolicy"] != "auto_branch_copy" ||
		norm["editorAutoSaveDebounceMs"] != int64(400) ||
		norm["editorAutoSaveMaxWaitMs"] != int64(60000) ||
		norm["editorMaxTransientSaveRetries"] != int64(0) {
		t.Fatalf("unexpected normalized editor sync policies: %+v", norm)
	}

	_, issues = ValidateValues(spec, map[string]any{
		"editorConflictPolicy":          "overwrite_blindly",
		"editorAutoSaveDebounceMs":      399,
		"editorAutoSaveMaxWaitMs":       60001,
		"editorMaxTransientSaveRetries": 6,
	}, nil)
	if len(issues) != 4 {
		t.Fatalf("expected 4 validation issues, got %+v", issues)
	}
	codes := map[string]string{}
	for _, issue := range issues {
		codes[issue.Field] = issue.Code
	}
	if codes["values.editorConflictPolicy"] != "validation.invalid_enum" ||
		codes["values.editorAutoSaveDebounceMs"] != "validation.out_of_range" ||
		codes["values.editorAutoSaveMaxWaitMs"] != "validation.out_of_range" ||
		codes["values.editorMaxTransientSaveRetries"] != "validation.out_of_range" {
		t.Fatalf("unexpected validation issue codes: %+v", codes)
	}
}

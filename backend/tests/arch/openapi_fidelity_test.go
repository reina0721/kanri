package arch_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestOpenAPIMutatingRoutesRequestBodyFidelity enforces two contract invariants
// against the assembled serverfull OpenAPI 3.1 document:
//  1. Every declared requestBody must provide a non-empty content media type with
//     a concrete schema ($ref, type, properties, oneOf, anyOf, or allOf).
//  2. No new POST/PUT/PATCH operation may omit requestBody unless explicitly
//     tracked in testdata/openapi_bodyless_or_legacy_baseline.json (shrinking baseline).
func TestOpenAPIMutatingRoutesRequestBodyFidelity(t *testing.T) {
	root := projectRoot(t)
	specPath := filepath.Join(root, "extensions", "catalog", "serverfull", "openapi.generated.json")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read assembled OpenAPI spec %s: %v", specPath, err)
	}

	baselinePath := filepath.Join(root, "tests", "arch", "testdata", "openapi_bodyless_or_legacy_baseline.json")
	baselineRaw, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read OpenAPI baseline %s: %v", baselinePath, err)
	}
	var baseline []string
	if err := json.Unmarshal(baselineRaw, &baseline); err != nil {
		t.Fatalf("parse OpenAPI baseline: %v", err)
	}

	violations, err := validateOpenAPIRequestBodies(raw, baseline)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func TestOpenAPIMutatingRoutesRequestBodyFidelityDetectsViolations(t *testing.T) {
	badSpec := []byte(`
openapi: 3.1.0
paths:
  /api/v1/items:
    post:
      responses:
        '200':
          description: ok
  /api/v1/items/{id}:
    patch:
      requestBody:
        content:
          application/json:
            schema: {}
      responses:
        '200':
          description: ok
`)
	violations, err := validateOpenAPIRequestBodies(badSpec, []string{"POST /api/v1/stale-baseline"})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(violations) != 3 {
		t.Fatalf("expected 3 violations (missing requestBody, empty schema, stale baseline), got %d: %v", len(violations), violations)
	}
}

func validateOpenAPIRequestBodies(raw []byte, baseline []string) ([]string, error) {
	var doc struct {
		Paths map[string]map[string]struct {
			RequestBody *struct {
				Content map[string]struct {
					Schema map[string]any `yaml:"schema"`
				} `yaml:"content"`
			} `yaml:"requestBody"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse assembled OpenAPI spec: %w", err)
	}
	if len(doc.Paths) == 0 {
		return nil, fmt.Errorf("assembled OpenAPI spec has zero paths")
	}

	allowedMissing := make(map[string]bool, len(baseline))
	for _, entry := range baseline {
		allowedMissing[entry] = true
	}

	var violations []string
	var actualMissing []string
	for path, methods := range doc.Paths {
		for method, op := range methods {
			m := strings.ToLower(method)
			if m != "post" && m != "put" && m != "patch" {
				continue
			}
			key := fmt.Sprintf("%s %s", strings.ToUpper(m), path)
			if op.RequestBody == nil {
				actualMissing = append(actualMissing, key)
				if !allowedMissing[key] {
					violations = append(violations, fmt.Sprintf("%s: mutating route omits requestBody in OpenAPI; declare a typed requestBody schema in the owning leaf openapi.yaml", key))
				}
				continue
			}
			if len(op.RequestBody.Content) == 0 {
				violations = append(violations, fmt.Sprintf("%s: requestBody declares no media types under content", key))
				continue
			}
			for mediaType, media := range op.RequestBody.Content {
				if !hasConcreteSchema(media.Schema) {
					violations = append(violations, fmt.Sprintf("%s (%s): requestBody schema is empty or lacks $ref/type/properties/combinator", key, mediaType))
				}
			}
		}
	}

	actualSet := make(map[string]bool, len(actualMissing))
	for _, k := range actualMissing {
		actualSet[k] = true
	}
	sortedBaseline := slices.Clone(baseline)
	slices.Sort(sortedBaseline)
	for _, entry := range sortedBaseline {
		if !actualSet[entry] {
			violations = append(violations, fmt.Sprintf("baseline entry %q now declares requestBody (or was removed); delete it from tests/arch/testdata/openapi_bodyless_or_legacy_baseline.json", entry))
		}
	}
	return violations, nil
}

func hasConcreteSchema(schema map[string]any) bool {
	if len(schema) == 0 {
		return false
	}
	for _, key := range []string{"$ref", "type", "properties", "oneOf", "anyOf", "allOf"} {
		if _, ok := schema[key]; ok {
			return true
		}
	}
	return false
}

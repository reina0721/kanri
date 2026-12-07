package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestOpenAPIAssemblesServerfullWithExactRouteParity(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	out1 := filepath.Join(t.TempDir(), "openapi-1.yaml")
	out2 := filepath.Join(t.TempDir(), "openapi-2.yaml")
	if err := run(t.Context(), []string{"openapi", "-root", root, "-profile", "serverfull", "-out", out1}); err != nil {
		t.Fatalf("first openapi assembly failed: %v", err)
	}
	if err := run(t.Context(), []string{"openapi", "-root", root, "-profile", "serverfull", "-out", out2}); err != nil {
		t.Fatalf("second openapi assembly failed: %v", err)
	}
	b1, err := os.ReadFile(out1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(out2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("extcatalog openapi output is not deterministic")
	}
	text := string(b1)
	for _, want := range []string{
		"openapi: 3.1.0",
		"paths:",
		"  /healthz:",
		"  /api/v1/auth/bootstrap:",
		"  /api/v1/auth/login:",
		"  /api/v1/admin/secrets/{resource}:",
		"  /api/v1/teams:",
		"  /api/v1/storage/blobs/check:",
		"  /api/v1/acl/capabilities:",
		"  /api/v1/spaces:",
		"  /api/v1/sync/clients/register:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("assembled OpenAPI missing expected entry %q", want)
		}
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(b1, &parsed); err != nil {
		t.Fatalf("assembled OpenAPI is not valid YAML: %v", err)
	}
}

func TestParseOpenAPIFragmentSupportsRichYAML12Syntax(t *testing.T) {
	src := []byte(`# Fragment with inline comments, block scalars, anchors, and 4-space indent
x-shared: &videoIdParam
    name: videoRef
    in: path
    required: true
    schema:
        type: string

paths: # inline route comment
    /api/v1/items/{videoRef}:
        get: # inline operation comment
            summary: Fetch item
            description: |
                Multi-line description: with colons:
                paths:
                  fake: entry

                After blank line inside literal block scalar.
            parameters:
                - *videoIdParam
            responses:
                "200":
                    description: ok
                    content:
                        application/json:
                            schema:
                                $ref: '#/components/schemas/ItemView'
components:
    schemas:
        ItemView:
            type: object
            required: [id]
            properties:
                id:
                    type: string
`)
	frag, err := parseOpenAPIFragment(src, "extensions/domains/sample/items")
	if err != nil {
		t.Fatalf("parseOpenAPIFragment failed on rich YAML 1.2 input: %v", err)
	}
	if _, ok := frag.operations["/api/v1/items/{videoRef}"]["get"]; !ok {
		t.Fatal("expected GET /api/v1/items/{videoRef} operation")
	}
	if _, ok := frag.components["schemas"]["ItemView"]; !ok {
		t.Fatal("expected ItemView component schema")
	}
}

func TestParseOpenAPIFragmentRejectsInvalidFragments(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "missing paths",
			yaml: "components:\n  schemas: {}\n",
			want: "no paths found",
		},
		{
			name: "unsupported top-level key",
			yaml: "info:\n  title: bad\npaths:\n  /ok:\n    get: {}\n",
			want: "unsupported top-level key",
		},
		{
			name: "non-leading-slash path",
			yaml: "paths:\n  relative/path:\n    get:\n      summary: bad\n",
			want: "must start with '/'",
		},
		{
			name: "duplicate mapping key",
			yaml: "paths:\n  /dup:\n    get:\n      summary: first\n  /dup:\n    post:\n      summary: second\n",
			want: "duplicate YAML mapping key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseOpenAPIFragment([]byte(tc.yaml), "extensions/domains/test/bad")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func writeMiniOpenAPIFixture(t *testing.T, leafAOpenAPI, leafBOpenAPI string) (string, []string, map[string]map[string]bool) {
	t.Helper()
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("contracts/transport/openapi-base.yaml", `openapi: 3.1.0
info:
  title: Test API
  version: 1.0.0
components:
  schemas:
    BaseError:
      type: object
      properties:
        code:
          type: string
`)
	mustWrite("extensions/domains/alpha/openapi.yaml", leafAOpenAPI)
	mustWrite("extensions/domains/beta/openapi.yaml", leafBOpenAPI)

	order := []string{"extensions/domains/alpha", "extensions/domains/beta"}
	routes := map[string]map[string]bool{
		"extensions/domains/alpha": {"GET /api/v1/alpha": true},
		"extensions/domains/beta":  {"GET /api/v1/beta": true},
	}
	return root, order, routes
}

func TestAssembleOpenAPIMergesComponentsAndDetectsConflictsAndBrokenRefs(t *testing.T) {
	t.Run("merges distinct and identical leaf components cleanly", func(t *testing.T) {
		root, order, routes := writeMiniOpenAPIFixture(t, `paths:
  /api/v1/alpha:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/AlphaView'
components:
  schemas:
    AlphaView:
      type: object
      properties:
        shared:
          $ref: '#/components/schemas/SharedBadge'
    SharedBadge:
      type: object
      properties:
        label:
          type: string
`, `paths:
  /api/v1/beta:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/SharedBadge'
components:
  schemas:
    SharedBadge:
      type: object
      properties:
        label:
          type: string
`)
		doc, err := assembleOpenAPIFromLeaves(root, order, routes)
		if err != nil {
			t.Fatalf("assembleOpenAPIFromLeaves failed: %v", err)
		}
		if !strings.Contains(doc, "AlphaView:") || !strings.Contains(doc, "SharedBadge:") {
			t.Fatalf("merged components missing from output:\n%s", doc)
		}
	})

	t.Run("rejects conflicting component definitions with leaf paths and line numbers", func(t *testing.T) {
		root, order, routes := writeMiniOpenAPIFixture(t, `paths:
  /api/v1/alpha:
    get:
      responses:
        "200":
          description: ok
components:
  schemas:
    SharedBadge:
      type: object
      properties:
        label:
          type: string
`, `paths:
  /api/v1/beta:
    get:
      responses:
        "200":
          description: ok
components:
  schemas:
    SharedBadge:
      type: object
      properties:
        label:
          type: integer
`)
		_, err := assembleOpenAPIFromLeaves(root, order, routes)
		if err == nil {
			t.Fatal("expected component conflict error, got nil")
		}
		for _, want := range []string{
			"conflicting component components.schemas.SharedBadge",
			"extensions/domains/alpha:",
			"extensions/domains/beta:",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("expected error containing %q, got:\n%v", want, err)
			}
		}
	})

	t.Run("rejects broken local $ref targets", func(t *testing.T) {
		root, order, routes := writeMiniOpenAPIFixture(t, `paths:
  /api/v1/alpha:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/NonExistentDto'
`, `paths:
  /api/v1/beta:
    get:
      responses:
        "200":
          description: ok
`)
		_, err := assembleOpenAPIFromLeaves(root, order, routes)
		if err == nil || !strings.Contains(err.Error(), "broken local $ref \"#/components/schemas/NonExistentDto\"") {
			t.Fatalf("expected broken $ref error, got: %v", err)
		}
	})
}

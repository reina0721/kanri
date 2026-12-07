package runtimeconfig_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig"
	"go.yaml.in/yaml/v3"
)

type descSink struct{ items []storage.DomainDescriptor }

func (s *descSink) AddDescriptor(d storage.DomainDescriptor) error {
	s.items = append(s.items, d)
	return nil
}

func TestManifestOpenAPIParityAndSetupBinding(t *testing.T) {
	manifestBytes, err := os.ReadFile("extension.json")
	if err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	var m struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		t.Fatalf("parse extension.json: %v", err)
	}
	declared := map[string]bool{}
	for _, u := range m.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					declared[id] = true
				}
			}
		}
	}
	raw, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	documented := map[string]bool{}
	for p, methods := range doc.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" "+p] = true
		}
	}
	for k := range declared {
		if !documented[k] {
			t.Errorf("declared route %q missing from openapi.yaml", k)
		}
	}
	for k := range documented {
		if !declared[k] {
			t.Errorf("openapi.yaml documents undeclared route %q", k)
		}
	}

	sink := &descSink{}
	if err := runtimeconfig.RegisterSetup(runtimeconfig.SetupInputs{Descriptors: sink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(sink.items) != 1 || sink.items[0].OwnerID != "domains.runtimeconfig" || sink.items[0].DefaultRole != storage.RoleConfig {
		t.Fatalf("unexpected descriptor items: %+v", sink.items)
	}

	schemas := runtimeconfig.NewSchemas()
	spec := runtimecfg.SchemaSpec{Namespace: "custom.demo", Owner: "domains.demo", Fields: []runtimecfg.FieldSpec{{Key: "on", Type: runtimecfg.TypeBool, Default: true, HotReload: true}}}
	if schemas.Namespace(spec) != "custom.demo" {
		t.Fatal("unexpected schema identity")
	}
	if err := schemas.AddSchema(spec); err != nil {
		t.Fatalf("AddSchema: %v", err)
	}
}

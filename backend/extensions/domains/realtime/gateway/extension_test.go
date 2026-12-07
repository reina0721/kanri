package gateway_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway"
	"go.yaml.in/yaml/v3"
)

type streamRouteSink struct{ ids []string }

func (s *streamRouteSink) AddStreamRoute(rt transport.StreamRoute) error {
	s.ids = append(s.ids, rt.ID)
	return nil
}

type drainSink struct{ hooks []realtime.DrainHook }

func (d *drainSink) AddDrainHook(h realtime.DrainHook) error {
	d.hooks = append(d.hooks, h)
	return nil
}

func TestManifestOpenAPIParityAndStreamBinding(t *testing.T) {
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

	settings, err := gateway.LoadSettings(t.Context(), config.Values{"REALTIME_ALLOWED_ORIGINS": "https://a.example, https://b.example"})
	if err != nil || len(settings.AllowedOrigins) != 2 {
		t.Fatalf("LoadSettings: settings=%+v err=%v", settings, err)
	}
	eng, err := gateway.BindEngine(gateway.EngineInputs{Settings: settings})
	if err != nil {
		t.Fatalf("BindEngine: %v", err)
	}
	sRoutes := &streamRouteSink{}
	drains := &drainSink{}
	if err := gateway.RegisterStream(gateway.StreamInputs{
		Routes: sRoutes,
		Drains: drains,
		Engine: eng,
	}); err != nil {
		t.Fatalf("RegisterStream: %v", err)
	}
	if len(sRoutes.ids) != 2 || len(drains.hooks) != 1 || drains.hooks[0].ID != "realtime-gateway" {
		t.Fatalf("unexpected stream binding: routes=%v hooks=%+v", sRoutes.ids, drains.hooks)
	}
	var _ http.Handler = http.NotFoundHandler()
}

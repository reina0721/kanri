package expression

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	port "github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type sink struct{ unit host.Unit }

func (s *sink) Add(u host.Unit) error { s.unit = u; return nil }

func source(id, value string, loads *atomic.Int64) port.Resource {
	return port.Resource{ID: id, Load: func() (port.Definition, error) {
		loads.Add(1)
		return port.Definition{
			Programs:   map[string]port.Source{"message": {Body: "{{.Message}}", Static: true}, "body": {Body: "{{.Message}}/{{.N}}"}},
			Messages:   map[port.Key]map[string]string{{Locale: "en", Name: "summary"}: {"Message": value}},
			Parameters: []string{"N"},
		}, nil
	}}
}

func TestResourceLoadingBelongsToEachInstanceAndScope(t *testing.T) {
	var loads atomic.Int64
	for _, deployment := range []string{"first", "second"} {
		t.Run(deployment, func(t *testing.T) {
			t.Parallel()
			resources := NewResources()
			first, second := source("first.copy", deployment+" A", &loads), source("second.copy", deployment+" B", &loads)
			for _, r := range []port.Resource{first, second} {
				if err := resources.AddOwnedResource(r.ID+".owner", r); err != nil {
					t.Fatal(err)
				}
			}
			s := new(sink)
			dir, err := Register(RendererInputs{Units: s, Resources: resources})
			if err != nil || s.unit.ID != "platform.expression.renderer" {
				t.Fatal("registration failed", err)
			}
			if _, err = dir.Scope(first.ID); err == nil {
				t.Fatal("readable scope before host Init")
			}
			if err := resources.AddResource(source("late.copy", "late", &loads)); err == nil {
				t.Fatal("accepted late contribution")
			}
			app, err := host.New(host.Plan{Units: []host.Unit{s.unit}}, host.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if err := app.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := app.Stop(context.Background()); err != nil {
					t.Error(err)
				}
			})
			var readers sync.WaitGroup
			for _, which := range []struct{ id, want string }{{first.ID, deployment + " A"}, {second.ID, deployment + " B"}} {
				v, err := dir.Scope(which.id)
				if err != nil {
					t.Fatal(err)
				}
				for range 8 {
					readers.Go(func() {
						title, err := v.Render("en", "summary", "message", nil)
						body, bodyErr := v.Render("en", "summary", "body", map[string]string{"N": "01"})
						if err != nil || bodyErr != nil || title != which.want || body != which.want+"/01" {
							t.Error("another registration or owner changed this scope")
						}
					})
				}
			}
			readers.Wait()
			if _, err := dir.Scope("private-fixture"); err == nil || strings.Contains(err.Error(), "private-fixture") {
				t.Fatal("unknown scope exposed input")
			}
		})
	}
	t.Cleanup(func() {
		if loads.Load() != 4 {
			t.Errorf("loaded %d resources; wanted exactly two per deployment", loads.Load())
		}
	})
}

func TestDuplicateScopeOwnershipAndAtomicFailedInitialization(t *testing.T) {
	resources := NewResources()
	var loads atomic.Int64
	good := source("a.copy", "first", &loads)
	if err := resources.AddOwnedResource("fixture.one", good); err != nil {
		t.Fatal(err)
	}
	if err := resources.AddOwnedResource("fixture.two", good); err == nil || !strings.Contains(err.Error(), "fixture.one") || !strings.Contains(err.Error(), "fixture.two") || !strings.Contains(err.Error(), good.ID) {
		t.Fatal("duplicate scope omitted one of its owners")
	}
	if err := resources.AddOwnedResource("private/fixture", good); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("invalid metadata leaked")
	}
	bad := port.Resource{ID: "z.copy", Load: func() (port.Definition, error) {
		return port.Definition{}, errors.New("private/fixture.tpl: private-fixture-message")
	}}
	if err := resources.AddOwnedResource("fixture.invalid", bad); err != nil {
		t.Fatal(err)
	}
	s := new(sink)
	d, err := Register(RendererInputs{Units: s, Resources: resources})
	if err != nil || loads.Load() != 0 {
		t.Fatal("binding read embedded data", err)
	}
	for range 2 {
		err = s.unit.Init(t.Context(), nil, nil)
		if err == nil || !strings.Contains(err.Error(), "fixture.invalid") || !strings.Contains(err.Error(), "z.copy") || strings.Contains(err.Error(), "private") {
			t.Fatal("Init did not provide safe owner attribution")
		}
		if _, err := d.Scope(good.ID); err == nil {
			t.Fatal("partial initialization published the earlier scope")
		}
	}
	if loads.Load() != 1 {
		t.Fatal("failed initialization reread its owner")
	}
}

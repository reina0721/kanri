package catalog

import (
	"context"
	"errors"
	"testing"

	port "github.com/reina0721/kanri/backend/contracts/expression"
)

func contributionFor(id, title string, loading func()) port.Resource {
	return port.Resource{ID: id, Load: func() (port.Definition, error) {
		if loading != nil {
			loading()
		}
		return port.Definition{
			Programs: map[string]port.Source{"title": {Body: "{{.Title}}", Static: true}},
			Messages: map[port.Key]map[string]string{{Locale: "en", Name: "alert"}: {"Title": title}},
		}, nil
	}}
}

func TestReadersSeeOnlyACompleteUncanceledDirectory(t *testing.T) {
	for _, cancelDuringLoad := range []bool{true, false} {
		registry := new(Resources)
		waiting, proceed := make(chan struct{}), make(chan struct{})
		if e := registry.AddOwnedResource("owner.one", contributionFor("a.copy", "one", nil)); e != nil {
			t.Fatal(e)
		}
		if e := registry.AddOwnedResource("owner.two", contributionFor("b.copy", "two", func() { close(waiting); <-proceed })); e != nil {
			t.Fatal(e)
		}
		dir, initialize, e := registry.Bind()
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- initialize(ctx) }()
		<-waiting
		for _, id := range []string{"a.copy", "b.copy"} {
			if v, e := dir.Scope(id); e == nil || v != nil {
				t.Fatal("partly initialized directory escaped")
			}
		}
		if cancelDuringLoad {
			cancel()
		}
		close(proceed)
		e = <-done
		cancel()
		if cancelDuringLoad {
			if !errors.Is(e, context.Canceled) || initialize(t.Context()) != e {
				t.Fatal("canceled assembly unexpectedly published or retried")
			}
			if v, e := dir.Scope("a.copy"); e == nil || v != nil {
				t.Fatal("first owner's compiled view escaped failed initialization")
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		for id, want := range map[string]string{"a.copy": "one", "b.copy": "two"} {
			v, e := dir.Scope(id)
			if e != nil {
				t.Fatal(e)
			}
			got, e := v.Render("en", "alert", "title", nil)
			if e != nil || got != want {
				t.Fatal("same local key crossed owner scope", id)
			}
		}
	}
}

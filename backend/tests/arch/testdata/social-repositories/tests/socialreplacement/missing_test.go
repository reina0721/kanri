package socialreplacement_test

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/socialreplacement"
	"strings"
	"testing"
)

func TestMissingStoresRunNoFactories(t *testing.T) {
	catalog := socialreplacement.Catalog()
	add := catalog.NewBindings
	called := false
	catalog.NewBindings = func(c *assemble.Catalog) {
		add(c)
		for id, binder := range c.Bindings {
			c.Bindings[id] = func(s *assemble.Scope) error { called = true; return binder(s) }
		}
	}
	_, err := assemble.Build(t.Context(), catalog, func(context.Context, []string) (map[string]string, error) {
		t.Fatal("invalid product read configuration")
		return nil, nil
	})
	if err == nil || called {
		t.Fatalf("missing stores invoked a factory: err %v called %t", err, called)
	}
	for _, capability := range []string{"comments.list", "danmaku.list", "votes.write-store", "tags.repository", "favorites.repository", "feedgroups.repository"} {
		if !strings.Contains(err.Error(), capability) {
			t.Fatalf("missing %s diagnostic: %v", capability, err)
		}
	}
}

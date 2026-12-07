package hotcache_test

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
)

func TestNilNamespaceHelpersCallLoaderDirectly(t *testing.T) {
	got1, err := hotcache.GetOrLoad(context.Background(), nil, "k", func(context.Context) (string, error) {
		return "ok-1", nil
	})
	if err != nil || got1 != "ok-1" {
		t.Fatalf("GetOrLoad got (%q, %v), want (\"ok-1\", nil)", got1, err)
	}

	got2, err := hotcache.GetOrLoadWithTTL(context.Background(), nil, "k", func(context.Context) (string, time.Duration, error) {
		return "ok-2", 5 * time.Second, nil
	})
	if err != nil || got2 != "ok-2" {
		t.Fatalf("GetOrLoadWithTTL got (%q, %v), want (\"ok-2\", nil)", got2, err)
	}

	got3, err := hotcache.Load(context.Background(), nil, "k", func(context.Context) (string, int64, time.Duration, error) {
		return "ok-3", 2, time.Second, nil
	})
	if err != nil || got3 != "ok-3" {
		t.Fatalf("Load got (%q, %v), want (\"ok-3\", nil)", got3, err)
	}
}

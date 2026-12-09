package store

import (
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

func TestSharePolicyObservesChangesWithoutInvalidation(t *testing.T) {
	db := newMemBackend()
	reader, err := NewService(Options{Backend: db, HotCache: &fakeHotCacheFactory{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	writer, err := NewService(Options{Backend: db})
	if err != nil {
		t.Fatal(err)
	}
	initial, _, err := api.LoadSitePortal(ctx, reader)
	if err != nil || !initial.AllowShareAttachments {
		t.Fatal(initial, err)
	}
	_, err = writer.PutNamespace(ctx, "site.portal", map[string]any{"allowShareAttachments": false, "shareViewTtlMinutes": 17}, "manager", "")
	if err != nil {
		t.Fatal(err)
	}
	current, err := reader.SharePolicy(ctx)
	if err != nil || current.AllowShareAttachments || current.ViewTTL != 17*time.Minute {
		t.Fatal(current, err)
	}
}

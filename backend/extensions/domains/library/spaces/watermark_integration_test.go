package spaces_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/store"
)

type watermarkGrants struct {
	store.BlobGrants
	text string
}

func (g *watermarkGrants) IssuePreviewGrant(_ context.Context, in store.StreamGrantInput) (store.PresignedGrant, error) {
	g.text = in.WatermarkText
	return store.PresignedGrant{URL: "/preview"}, nil
}

func TestHistoricalWatermarkInTextAndPreviewGrant(t *testing.T) {
	ctx := t.Context()
	db := newMemStore("shared")
	router := &testRouter{handles: map[string]*testHandle{
		"domains.spaces": {owner: "domains.spaces", st: db},
		"domains.acl":    {owner: "domains.acl", st: db},
	}}
	grants := &watermarkGrants{}
	acl := &fakeACL{spacesStoreRef: db}
	out, err := spaces.BindStore(spaces.StoreInputs{Router: router, Blobs: fakeBlobs{}, BlobGrants: grants, ACL: acl, ACLLifecycle: acl})
	if err != nil {
		t.Fatal(err)
	}
	actor := api.Actor{AccountID: "acct", UID: 7, DisplayName: "Alice", SuperAdmin: true, ClientIP: "192.0.2.5"}
	sp, err := out.Store.CreateSpace(ctx, api.CreateSpaceInput{Slug: "handbook", Name: "Handbook", WatermarkEnabled: true, WatermarkTemplate: "{{uid}}", Actor: actor, Now: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if db.docs["kb_spaces"][0]["watermarkTemplate"] != "{uid}" {
		t.Fatal("new templates must be saved in canonical form")
	}
	body := "hello"
	node, err := out.Store.CreateFile(ctx, api.CreateFileInput{SpaceID: sp.SpaceID, Name: "Guide.md", InlineText: &body, Actor: actor, Now: 1001})
	if err != nil {
		t.Fatal(err)
	}
	old := "{{user}} / {fileName} / {{ip}}"
	db.docs["kb_spaces"][0]["watermarkTemplate"] = old
	check := func(want string) {
		t.Helper()
		text, err := out.Store.ReadTextContent(ctx, sp.SpaceID, node.NodeID, nil, actor)
		if err != nil {
			t.Fatal(err)
		}
		session, err := out.Store.CreatePreviewSession(ctx, sp.SpaceID, node.NodeID, nil, actor)
		if err != nil {
			t.Fatal(err)
		}
		if !text.WatermarkEnabled || !session.WatermarkEnabled || text.WatermarkText != want || session.WatermarkText != want || grants.text != want {
			t.Fatalf("text=%q session=%q grant=%q want=%q", text.WatermarkText, session.WatermarkText, grants.text, want)
		}
	}
	check("Alice / Guide.md / 192.0.2.5")
	if db.docs["kb_spaces"][0]["watermarkTemplate"] != old {
		t.Fatal("reading a legacy template wrote to the space")
	}
	template := "{{user}}"
	_, err = out.Store.UpdateSpace(ctx, api.UpdateSpaceInput{SpaceID: sp.SpaceID, WatermarkTemplate: &template, Actor: actor, Now: 1002})
	if err != nil {
		t.Fatal(err)
	}
	if db.docs["kb_spaces"][0]["watermarkTemplate"] != "{userName}" {
		t.Fatal("updated template must be canonical")
	}
	check("Alice")
}

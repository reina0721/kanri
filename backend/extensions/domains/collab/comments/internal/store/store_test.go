package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/api"
)

type stubACL struct {
	allowed map[string]bool
	caps    map[string][]string
}

func (a stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if c, ok := a.caps[in.AccountID]; ok {
		return ACLDecision{Capabilities: c}, nil
	}
	if a.allowed[in.AccountID] {
		return ACLDecision{Capabilities: []string{"browse", "preview"}}, nil
	}
	return ACLDecision{}, nil
}

type stubUsernames struct {
	users map[string]UsernameMatch
}

func (u stubUsernames) BatchByUsernames(_ context.Context, usernames []string) (map[string]UsernameMatch, error) {
	out := make(map[string]UsernameMatch)
	for _, name := range usernames {
		if m, ok := u.users[name]; ok {
			out[name] = m
		}
	}
	return out, nil
}

type stubBlobs struct {
	blobs       map[string]BlobInfo
	quarantined map[string]bool
}

func (b stubBlobs) GetBlob(_ context.Context, sha256 string) (BlobInfo, bool, error) {
	if b.quarantined[sha256] {
		return BlobInfo{}, false, errors.New("blob upload was quarantined")
	}
	info, ok := b.blobs[sha256]
	return info, ok, nil
}

type stubGrants struct{}

func (stubGrants) IssuePreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{
		URL:       "/preview/" + in.SHA256,
		Method:    "GET",
		ExpiresAt: time.Now().Add(in.TTL).UnixMilli(),
	}, nil
}

func (stubGrants) IssueDownloadGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{
		URL:       "/download/" + in.SHA256,
		Method:    "GET",
		ExpiresAt: time.Now().Add(in.TTL).UnixMilli(),
	}, nil
}

func TestResolveAuthorizedMentionsFiltersOutUnauthorizedUsers(t *testing.T) {
	st := New(Deps{
		ACL: stubACL{allowed: map[string]bool{"acc_alice": true, "acc_author": true}},
		Usernames: stubUsernames{users: map[string]UsernameMatch{
			"alice":    {AccountID: "acc_alice", Username: "alice"},
			"outsider": {AccountID: "acc_outsider", Username: "outsider"},
			"author":   {AccountID: "acc_author", Username: "author"},
		}},
	})
	node := NodeDetail{Exists: true, SpaceID: "sp1", NodeID: "n1"}
	got := st.resolveAuthorizedMentions(context.Background(), node, "acc_author", "Please check @alice, @outsider, and @author!", 10)
	if len(got) != 1 || !slices.Contains(got, "acc_alice") {
		t.Fatalf("expected only authorized non-self mention [acc_alice], got %v", got)
	}
}

func TestCommentAttachmentsValidationACLGrantsAndGC(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("data")
	router := memstore.NewRouter(ds, nil)
	goodHash := strings.Repeat("a", 64)
	badMimeHash := strings.Repeat("b", 64)
	quarantinedHash := strings.Repeat("c", 64)
	unattachedHash := strings.Repeat("d", 64)

	st := New(Deps{
		Handle: router.For(OwnerID),
		ACL: stubACL{
			caps: map[string][]string{
				"acc_preview_only": {"browse", "preview"},
				"acc_downloader":   {"browse", "preview", "download"},
			},
		},
		Blobs: stubBlobs{
			blobs: map[string]BlobInfo{
				goodHash:       {SHA256: goodHash, SizeBytes: 4096, MIMEType: "image/png"},
				badMimeHash:    {SHA256: badMimeHash, SizeBytes: 1024, MIMEType: "application/x-msdownload"},
				unattachedHash: {SHA256: unattachedHash, SizeBytes: 1024, MIMEType: "image/png"},
			},
			quarantined: map[string]bool{quarantinedHash: true},
		},
		BlobGrants: stubGrants{},
	})

	// 1. Reject disallowed MIME and quarantined blob.
	if _, err := st.Create(ctx, api.CreateInput{
		SpaceID:     "sp1",
		NodeID:      "n1",
		Body:        "bad mime",
		Attachments: []api.AttachmentInput{{BlobHash: badMimeHash, Filename: "evil.exe"}},
		Actor:       api.Actor{AccountID: "acc_preview_only"},
	}); !errors.Is(err, api.ErrAttachmentInvalid) {
		t.Fatalf("expected ErrAttachmentInvalid for exe MIME, got %v", err)
	}
	if _, err := st.Create(ctx, api.CreateInput{
		SpaceID:     "sp1",
		NodeID:      "n1",
		Body:        "quarantined",
		Attachments: []api.AttachmentInput{{BlobHash: quarantinedHash, Filename: "q.png"}},
		Actor:       api.Actor{AccountID: "acc_preview_only"},
	}); !errors.Is(err, api.ErrAttachmentQuarantined) {
		t.Fatalf("expected ErrAttachmentQuarantined, got %v", err)
	}

	// 2. Allow attachment-only comment (empty body) with sanitized path traversal filename and deduplication.
	created, err := st.Create(ctx, api.CreateInput{
		SpaceID: "sp1",
		NodeID:  "n1",
		Body:    "   ",
		Attachments: []api.AttachmentInput{
			{BlobHash: goodHash, Filename: "../../shot.png"},
			{BlobHash: goodHash, Filename: "dup.png"},
		},
		Actor: api.Actor{AccountID: "acc_preview_only"},
	})
	if err != nil {
		t.Fatalf("create attachment-only comment failed: %v", err)
	}
	if len(created.Attachments) != 1 || created.Attachments[0].Filename != "shot.png" {
		t.Fatalf("expected 1 deduplicated sanitized attachment shot.png, got %+v", created.Attachments)
	}

	// 3. Enforce preview vs download node ACL on comment attachment grants.
	if g, err := st.IssueAttachmentGrant(ctx, "sp1", "n1", created.CommentID, goodHash, "preview", api.Actor{AccountID: "acc_preview_only"}); err != nil || g.URL != "/preview/"+goodHash {
		t.Fatalf("expected preview grant for preview-only user, got %+v, err=%v", g, err)
	}
	if _, err := st.IssueAttachmentGrant(ctx, "sp1", "n1", created.CommentID, goodHash, "download", api.Actor{AccountID: "acc_preview_only"}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when preview-only user requests download, got %v", err)
	}
	if g, err := st.IssueAttachmentGrant(ctx, "sp1", "n1", created.CommentID, goodHash, "download", api.Actor{AccountID: "acc_downloader"}); err != nil || g.URL != "/download/"+goodHash {
		t.Fatalf("expected download grant for downloader, got %+v, err=%v", g, err)
	}
	if _, err := st.IssueAttachmentGrant(ctx, "sp1", "n1", created.CommentID, goodHash, "preview", api.Actor{AccountID: "acc_outsider"}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for outsider, got %v", err)
	}
	if _, err := st.IssueAttachmentGrant(ctx, "sp1", "n1", created.CommentID, unattachedHash, "preview", api.Actor{AccountID: "acc_downloader"}); !errors.Is(err, api.ErrAttachmentNotFound) {
		t.Fatalf("expected ErrAttachmentNotFound for unattached blob, got %v", err)
	}

	// 4. ReferencedBlobHashes protects live comment attachments from orphan GC.
	refs, err := st.ReferencedBlobHashes(ctx)
	if err != nil {
		t.Fatalf("ReferencedBlobHashes failed: %v", err)
	}
	if _, ok := refs[goodHash]; !ok || len(refs) != 1 {
		t.Fatalf("expected refs to contain only %s, got %v", goodHash, refs)
	}
}

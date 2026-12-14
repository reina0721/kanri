package store

import (
	"bytes"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

func TestGhostBlobDedupSelfHealsInStatBlobsAndCreateUploadSession(t *testing.T) {
	ds := newMemDS()
	handle := staticHandle{st: ds}
	obj := newMemObjectStore()
	router := &switchableBlobRouter{active: obj}
	signer, err := blobs.NewTokenSigner("ghost-dedup-test-signing-secret-1234", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := New(handle, router, signer, nil, 64<<20)
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC).UnixMilli()

	// 1. Seed a real blob so metadata + physical object both exist.
	imgBytes := []byte("\x89PNG\r\n\x1a\nghost-dedup-sample-image-bytes")
	info, err := st.PutBytes(t.Context(), imgBytes, "image/png", "acct-1", now)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}

	// Healthy state: both StatBlobs and CreateUploadSession deduplicate cleanly.
	statOK, err := st.StatBlobs(t.Context(), []string{info.SHA256})
	if err != nil || len(statOK) != 1 {
		t.Fatalf("expected healthy StatBlobs hit, got %+v err=%v", statOK, err)
	}
	sessOK, err := st.CreateUploadSession(t.Context(), api.CreateUploadInput{
		AccountID:      "acct-1",
		ExpectedSHA256: info.SHA256,
		SizeBytes:      int64(len(imgBytes)),
		MIMEType:       "image/png",
		Now:            now + 1000,
	})
	if err != nil || !sessOK.AlreadyExists {
		t.Fatalf("expected healthy instant dedup, got %+v err=%v", sessOK, err)
	}

	// 2. Simulate physical object loss (e.g., storage dir reset / bucket wiped / pool switched).
	if err := obj.DeleteObject(t.Context(), info.ObjectKey); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	// StatBlobs must NOT claim the missing object exists.
	statGhost, err := st.StatBlobs(t.Context(), []string{info.SHA256})
	if err != nil {
		t.Fatalf("StatBlobs ghost: %v", err)
	}
	if _, ok := statGhost[info.SHA256]; ok {
		t.Fatalf("StatBlobs falsely advertised ghost blob as existing for dedup: %+v", statGhost)
	}

	// CreateUploadSession must open a real upload session to self-heal instead of false dedup.
	sessHeal, err := st.CreateUploadSession(t.Context(), api.CreateUploadInput{
		AccountID:      "acct-1",
		ExpectedSHA256: info.SHA256,
		SizeBytes:      int64(len(imgBytes)),
		MIMEType:       "image/png",
		Now:            now + 2000,
	})
	if err != nil {
		t.Fatalf("CreateUploadSession self-heal: %v", err)
	}
	if sessHeal.AlreadyExists || sessHeal.UploadID == "" {
		t.Fatalf("expected real upload session to self-heal ghost blob, got %+v", sessHeal)
	}

	// Completing the upload restores the physical object bytes.
	if _, err := obj.PutObject(t.Context(), objectstore.PutInput{
		Key:         blobs.StagingKeyForUpload(sessHeal.UploadID),
		Body:        bytes.NewReader(imgBytes),
		Size:        int64(len(imgBytes)),
		ContentType: "image/png",
	}); err != nil {
		t.Fatalf("PutObject staging: %v", err)
	}
	completed, err := st.CompleteUploadSession(t.Context(), "acct-1", sessHeal.UploadID, nil, now+3000)
	if err != nil || completed.SHA256 != info.SHA256 {
		t.Fatalf("CompleteUploadSession self-heal: %+v err=%v", completed, err)
	}
	if _, err := obj.HeadObject(t.Context(), info.ObjectKey); err != nil {
		t.Fatalf("physical object still missing after self-healing upload: %v", err)
	}
}

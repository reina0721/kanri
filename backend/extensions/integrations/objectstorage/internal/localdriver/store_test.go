package localdriver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

func newOpenedStore(t *testing.T, clk *fixedClock) *Store {
	t.Helper()
	st := New(Options{
		RootDir:       t.TempDir(),
		SigningSecret: "unit-test-signing-secret-32bytes!",
		Clock:         clk,
	})
	if err := st.Open(t.Context()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return st
}

func TestLocalStoreCRUDRangeAndList(t *testing.T) {
	clk := &fixedClock{now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	st := newOpenedStore(t, clk)

	if st.DriverName() != "local" {
		t.Fatalf("DriverName = %q, want local", st.DriverName())
	}

	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	info, err := st.PutObject(t.Context(), objectstore.PutInput{
		Key:         "videos/2026/sample.bin",
		Body:        bytes.NewReader(payload),
		Size:        int64(len(payload)),
		ContentType: "application/octet-stream",
		Metadata:    map[string]string{"owner": "u1"},
	})
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if info.Size != int64(len(payload)) || info.ETag == "" || info.ContentType != "application/octet-stream" {
		t.Fatalf("unexpected PutObject info: %+v", info)
	}

	head, err := st.HeadObject(t.Context(), "videos/2026/sample.bin")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if head.ETag != info.ETag || head.Size != info.Size || head.ContentType != info.ContentType {
		t.Fatalf("HeadObject mismatch: got %+v, want %+v", head, info)
	}

	// Full GET
	full, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "videos/2026/sample.bin"})
	if err != nil {
		t.Fatalf("GetObject full: %v", err)
	}
	gotFull, err := io.ReadAll(full.Body)
	if closeErr := full.Body.Close(); err != nil || closeErr != nil {
		t.Fatalf("read/close full: %v / %v", err, closeErr)
	}
	if !bytes.Equal(gotFull, payload) || full.ContentLength != int64(len(payload)) || full.ContentRange != "" {
		t.Fatalf("unexpected full get: len=%d range=%q body=%q", full.ContentLength, full.ContentRange, gotFull)
	}

	// Range GET
	start, end := int64(10), int64(15)
	part, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "videos/2026/sample.bin", Start: &start, End: &end})
	if err != nil {
		t.Fatalf("GetObject range: %v", err)
	}
	gotPart, err := io.ReadAll(part.Body)
	if closeErr := part.Body.Close(); err != nil || closeErr != nil {
		t.Fatalf("read/close range: %v / %v", err, closeErr)
	}
	if string(gotPart) != "abcdef" || part.ContentLength != 6 || part.ContentRange != "bytes 10-15/36" {
		t.Fatalf("unexpected range get: body=%q len=%d range=%q", gotPart, part.ContentLength, part.ContentRange)
	}

	// Invalid range
	badStart, badEnd := int64(20), int64(10)
	if _, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "videos/2026/sample.bin", Start: &badStart, End: &badEnd}); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("expected ErrInvalidRange, got %v", err)
	}

	// ListPrefix pagination
	for _, k := range []string{"videos/2026/a.bin", "videos/2026/b.bin", "images/cover.jpg"} {
		if _, err := st.PutObject(t.Context(), objectstore.PutInput{Key: k, Body: strings.NewReader("x"), Size: 1}); err != nil {
			t.Fatalf("PutObject %s: %v", k, err)
		}
	}
	page1, err := st.ListPrefix(t.Context(), "videos/2026/", 2, "")
	if err != nil {
		t.Fatalf("ListPrefix page1: %v", err)
	}
	if !page1.Truncated || len(page1.Objects) != 2 || page1.Objects[0].Key != "videos/2026/a.bin" || page1.Objects[1].Key != "videos/2026/b.bin" {
		t.Fatalf("unexpected page1: %+v", page1)
	}
	page2, err := st.ListPrefix(t.Context(), "videos/2026/", 2, page1.NextContinuationToken)
	if err != nil {
		t.Fatalf("ListPrefix page2: %v", err)
	}
	if page2.Truncated || len(page2.Objects) != 1 || page2.Objects[0].Key != "videos/2026/sample.bin" {
		t.Fatalf("unexpected page2: %+v", page2)
	}

	// Delete + NotFound
	if err := st.DeleteObject(t.Context(), "videos/2026/sample.bin"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if err := st.DeleteObject(t.Context(), "videos/2026/sample.bin"); err != nil {
		t.Fatalf("idempotent DeleteObject: %v", err)
	}
	if _, err := st.HeadObject(t.Context(), "videos/2026/sample.bin"); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestLocalStoreMultipartCompleteAndAbort(t *testing.T) {
	clk := &fixedClock{now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	st := newOpenedStore(t, clk)

	initOut, err := st.InitMultipart(t.Context(), "uploads/movie.mp4", "video/mp4")
	if err != nil {
		t.Fatalf("InitMultipart: %v", err)
	}

	// Upload part 2 first via presigned token, then part 1 directly to verify ordered assembly.
	grant2, err := st.PresignUploadPart(t.Context(), initOut.Key, initOut.UploadID, 2, 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignUploadPart: %v", err)
	}
	if grant2.Method != http.MethodPut || !strings.HasPrefix(grant2.URL, "/api/v1/storage/direct/") {
		t.Fatalf("unexpected presign grant: %+v", grant2)
	}
	token2 := strings.TrimPrefix(grant2.URL, "/api/v1/storage/direct/")
	etag2, n2, err := st.VerifyAndWriteUpload(t.Context(), token2, strings.NewReader("SECOND-PART"), 11)
	if err != nil || n2 != 11 || etag2 == "" {
		t.Fatalf("VerifyAndWriteUpload part 2: etag=%q n=%d err=%v", etag2, n2, err)
	}

	etag1, err := st.PutMultipartPart(t.Context(), initOut.Key, initOut.UploadID, 1, strings.NewReader("FIRST-PART-"))
	if err != nil || etag1 == "" {
		t.Fatalf("PutMultipartPart 1: etag=%q err=%v", etag1, err)
	}

	// Reject mismatched ETag
	if _, err := st.CompleteMultipart(t.Context(), initOut.Key, initOut.UploadID, []objectstore.CompletedPart{
		{PartNumber: 1, ETag: "deadbeef"},
		{PartNumber: 2, ETag: etag2},
	}); !errors.Is(err, ErrInvalidPart) {
		t.Fatalf("expected ErrInvalidPart on ETag mismatch, got %v", err)
	}

	// Complete in scrambled slice order; store must assemble by PartNumber ascending.
	info, err := st.CompleteMultipart(t.Context(), initOut.Key, initOut.UploadID, []objectstore.CompletedPart{
		{PartNumber: 2, ETag: etag2},
		{PartNumber: 1, ETag: etag1},
	})
	if err != nil {
		t.Fatalf("CompleteMultipart: %v", err)
	}
	if info.Size != 22 || info.ContentType != "video/mp4" {
		t.Fatalf("unexpected complete info: %+v", info)
	}
	out, err := st.GetObject(t.Context(), objectstore.GetInput{Key: initOut.Key})
	if err != nil {
		t.Fatalf("GetObject assembled: %v", err)
	}
	data, _ := io.ReadAll(out.Body)
	_ = out.Body.Close() // Test reader closed after verifying assembled multipart bytes.
	if string(data) != "FIRST-PART-SECOND-PART" {
		t.Fatalf("assembled payload = %q, want %q", data, "FIRST-PART-SECOND-PART")
	}

	// Abort cleanup
	abortInit, err := st.InitMultipart(t.Context(), "uploads/aborted.mp4", "video/mp4")
	if err != nil {
		t.Fatalf("InitMultipart abort case: %v", err)
	}
	if _, err := st.PutMultipartPart(t.Context(), abortInit.Key, abortInit.UploadID, 1, strings.NewReader("temp")); err != nil {
		t.Fatalf("PutMultipartPart abort case: %v", err)
	}
	if err := st.AbortMultipart(t.Context(), abortInit.Key, abortInit.UploadID); err != nil {
		t.Fatalf("AbortMultipart: %v", err)
	}
	if _, err := st.PresignUploadPart(t.Context(), abortInit.Key, abortInit.UploadID, 2, time.Minute); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after abort, got %v", err)
	}
}

func TestLocalStoreTokenSecurityAndTraversalRejection(t *testing.T) {
	clk := &fixedClock{now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	st := newOpenedStore(t, clk)

	// Traversal rejection on every path-bearing API
	for _, badKey := range []string{"", "../escape.txt", "a/../b", "/leading", "trailing/", "a\\b", "a?b=1", "a#frag", "bad\x00key"} {
		if _, err := st.PutObject(t.Context(), objectstore.PutInput{Key: badKey, Body: strings.NewReader("x")}); !errors.Is(err, objectstore.ErrInvalidKey) {
			t.Fatalf("PutObject(%q) = %v, want ErrInvalidKey", badKey, err)
		}
		if _, err := st.GetObject(t.Context(), objectstore.GetInput{Key: badKey}); !errors.Is(err, objectstore.ErrInvalidKey) {
			t.Fatalf("GetObject(%q) = %v, want ErrInvalidKey", badKey, err)
		}
		if _, err := st.HeadObject(t.Context(), badKey); !errors.Is(err, objectstore.ErrInvalidKey) {
			t.Fatalf("HeadObject(%q) = %v, want ErrInvalidKey", badKey, err)
		}
		if err := st.DeleteObject(t.Context(), badKey); !errors.Is(err, objectstore.ErrInvalidKey) {
			t.Fatalf("DeleteObject(%q) = %v, want ErrInvalidKey", badKey, err)
		}
		if _, err := st.PresignPut(t.Context(), objectstore.PresignInput{Key: badKey}); !errors.Is(err, objectstore.ErrInvalidKey) {
			t.Fatalf("PresignPut(%q) = %v, want ErrInvalidKey", badKey, err)
		}
	}

	// Presign PUT with MaxBytes enforcement
	putGrant, err := st.PresignPut(t.Context(), objectstore.PresignInput{
		Key:         "avatars/u1.webp",
		Expires:     2 * time.Minute,
		ContentType: "image/webp",
		MaxBytes:    5,
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	putToken := strings.TrimPrefix(putGrant.URL, "/api/v1/storage/direct/")

	// Tampered token rejected
	tampered := putToken[:len(putToken)-1] + "A"
	if tampered == putToken {
		tampered = putToken[:len(putToken)-1] + "B"
	}
	if _, err := st.VerifyToken(tampered, clk.now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for tampered token, got %v", err)
	}

	// Oversize upload rejected
	if _, _, err := st.VerifyAndWriteUpload(t.Context(), putToken, strings.NewReader("123456"), 6); !errors.Is(err, ErrSizeExceeded) {
		t.Fatalf("expected ErrSizeExceeded, got %v", err)
	}
	// Exact size succeeds
	if etag, n, err := st.VerifyAndWriteUpload(t.Context(), putToken, strings.NewReader("12345"), 5); err != nil || n != 5 || etag == "" {
		t.Fatalf("VerifyAndWriteUpload valid: etag=%q n=%d err=%v", etag, n, err)
	}

	// Download token verification
	getGrant, err := st.PresignGet(t.Context(), objectstore.PresignInput{
		Key:                "avatars/u1.webp",
		Expires:            time.Minute,
		ContentType:        "image/webp",
		ContentDisposition: `inline; filename="u1.webp"`,
	})
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	getToken := strings.TrimPrefix(getGrant.URL, "/api/v1/storage/objects/")
	key, ct, disp, err := st.VerifyDownload(getToken)
	if err != nil || key != "avatars/u1.webp" || ct != "image/webp" || disp != `inline; filename="u1.webp"` {
		t.Fatalf("VerifyDownload got (%q,%q,%q,%v)", key, ct, disp, err)
	}
	// Download token cannot be used for upload
	if _, _, err := st.VerifyAndWriteUpload(t.Context(), getToken, strings.NewReader("x"), 1); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for get token on upload, got %v", err)
	}

	// Expiry enforcement
	clk.now = clk.now.Add(5 * time.Minute)
	if _, err := st.VerifyToken(putToken, clk.now); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}
	if _, _, _, err := st.VerifyDownload(getToken); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired on VerifyDownload, got %v", err)
	}
}

func TestLocalStoreUnconfiguredReturnsUnavailable(t *testing.T) {
	st := New(Options{})
	if err := st.Open(context.Background()); err != nil {
		t.Fatalf("Open empty root must be no-op, got %v", err)
	}
	if _, err := st.HeadObject(t.Context(), "any/key"); !errors.Is(err, objectstore.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

func TestLocalStoreImplementsPartUploader(t *testing.T) {
	st := New(Options{RootDir: t.TempDir(), SigningSecret: "part-uploader-test-secret"})
	if err := st.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	pu, ok := objectstore.AsPartUploader(st)
	if !ok {
		t.Fatal("localdriver must implement objectstore.PartUploader")
	}
	initOut, err := st.InitMultipart(t.Context(), "staging/local-pu", "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	etag, err := pu.UploadPart(t.Context(), initOut.Key, initOut.UploadID, 1, strings.NewReader("chunk-data"), 10)
	if err != nil || etag == "" {
		t.Fatalf("UploadPart = (%q, %v)", etag, err)
	}
	info, err := st.CompleteMultipart(t.Context(), initOut.Key, initOut.UploadID, []objectstore.CompletedPart{
		{PartNumber: 1, ETag: etag},
	})
	if err != nil || info.Size != 10 || len(info.SHA256) != 64 {
		t.Fatalf("CompleteMultipart = (%+v, %v)", info, err)
	}

	mover, ok := objectstore.AsMover(st)
	if !ok {
		t.Fatal("localdriver must implement objectstore.Mover")
	}
	moved, err := mover.MoveObject(t.Context(), initOut.Key, "blobs/final/local-pu", "text/plain")
	if err != nil {
		t.Fatalf("MoveObject: %v", err)
	}
	if moved.Size != 10 || moved.SHA256 != info.SHA256 {
		t.Fatalf("unexpected moved info: %+v", moved)
	}
	if _, err := st.HeadObject(t.Context(), initOut.Key); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("expected source staging key removed after MoveObject, got %v", err)
	}
	out, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "blobs/final/local-pu"})
	if err != nil {
		t.Fatalf("GetObject moved: %v", err)
	}
	got, _ := io.ReadAll(out.Body)
	_ = out.Body.Close()
	if string(got) != "chunk-data" {
		t.Fatalf("moved bytes = %q, want chunk-data", got)
	}
}

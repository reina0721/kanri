package s3driver

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

type mockS3Object struct {
	data        []byte
	contentType string
	etag        string
	modTime     time.Time
}

type mockS3Server struct {
	mu          sync.Mutex
	bucket      string
	objects     map[string]mockS3Object
	uploads     map[string]map[int32][]byte
	uploadKey   map[string]string
	requests    []string
	aborted     []string
	copySources []string
}

func newMockS3(t *testing.T, bucket string) (*httptest.Server, *mockS3Server) {
	t.Helper()
	m := &mockS3Server{
		bucket:    bucket,
		objects:   map[string]mockS3Object{},
		uploads:   map[string]map[int32][]byte{},
		uploadKey: map[string]string{},
	}
	srv := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(srv.Close)
	return srv, m
}

func (m *mockS3Server) serve(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests = append(m.requests, r.Method+" "+r.URL.RequestURI())

	prefix := "/" + m.bucket
	if !strings.HasPrefix(r.URL.Path, prefix) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	key := strings.TrimPrefix(rest, "/")
	q := r.URL.Query()

	// ListObjectsV2: GET /<bucket>?list-type=2
	if r.Method == http.MethodGet && key == "" && q.Get("list-type") == "2" {
		pfx := q.Get("prefix")
		var keys []string
		for k := range m.objects {
			if strings.HasPrefix(k, pfx) {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		var buf strings.Builder
		buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><IsTruncated>false</IsTruncated>`)
		for _, k := range keys {
			obj := m.objects[k]
			fmt.Fprintf(&buf, `<Contents><Key>%s</Key><Size>%d</Size><ETag>"%s"</ETag><LastModified>%s</LastModified></Contents>`,
				k, len(obj.data), obj.etag, obj.modTime.UTC().Format(time.RFC3339))
		}
		buf.WriteString(`</ListBucketResult>`)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, buf.String()) // Mock test server writes static XML response body.
		return
	}

	// CreateMultipartUpload: POST /<bucket>/<key>?uploads
	if r.Method == http.MethodPost && q.Has("uploads") {
		uid := fmt.Sprintf("upload-%d", len(m.uploads)+1)
		m.uploads[uid] = map[int32][]byte{}
		m.uploadKey[uid] = key
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><InitiateMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><UploadId>%s</UploadId></InitiateMultipartUploadResult>`,
			m.bucket, key, uid) // Mock test server writes XML multipart initiation response.
		return
	}

	// UploadPart: PUT /<bucket>/<key>?partNumber=N&uploadId=ID
	if r.Method == http.MethodPut && q.Get("uploadId") != "" && q.Get("partNumber") != "" {
		uid := q.Get("uploadId")
		pn, _ := strconv.Atoi(q.Get("partNumber"))
		body, _ := io.ReadAll(r.Body)
		if m.uploads[uid] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		m.uploads[uid][int32(pn)] = body
		w.Header().Set("ETag", fmt.Sprintf(`"part-%d-etag"`, pn))
		w.WriteHeader(http.StatusOK)
		return
	}

	// CompleteMultipartUpload: POST /<bucket>/<key>?uploadId=ID
	if r.Method == http.MethodPost && q.Get("uploadId") != "" {
		uid := q.Get("uploadId")
		partsMap := m.uploads[uid]
		if partsMap == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var reqBody struct {
			Parts []struct {
				PartNumber int32  `xml:"PartNumber"`
				ETag       string `xml:"ETag"`
			} `xml:"Part"`
		}
		if err := xml.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var combined bytes.Buffer
		for _, p := range reqBody.Parts {
			combined.Write(partsMap[p.PartNumber])
		}
		m.objects[key] = mockS3Object{
			data:        combined.Bytes(),
			contentType: "video/mp4",
			etag:        "mp-final-etag",
			modTime:     time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		}
		delete(m.uploads, uid)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><ETag>"mp-final-etag"</ETag></CompleteMultipartUploadResult>`, m.bucket, key) // Mock test server writes XML multipart completion response.
		return
	}

	// AbortMultipartUpload: DELETE /<bucket>/<key>?uploadId=ID
	if r.Method == http.MethodDelete && q.Get("uploadId") != "" {
		uid := q.Get("uploadId")
		delete(m.uploads, uid)
		m.aborted = append(m.aborted, uid)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method {
	case http.MethodPut:
		if copySrc := r.Header.Get("X-Amz-Copy-Source"); copySrc != "" {
			m.copySources = append(m.copySources, copySrc)
			srcKey := strings.TrimPrefix(copySrc, m.bucket+"/")
			srcObj, ok := m.objects[srcKey]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			m.objects[key] = srcObj
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CopyObjectResult><ETag>"%s"</ETag><LastModified>%s</LastModified></CopyObjectResult>`,
				srcObj.etag, srcObj.modTime.UTC().Format(time.RFC3339))
			return
		}
		body, _ := io.ReadAll(r.Body)
		ct := r.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/octet-stream"
		}
		m.objects[key] = mockS3Object{
			data:        body,
			contentType: ct,
			etag:        "etag-" + strconv.Itoa(len(body)),
			modTime:     time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		}
		w.Header().Set("ETag", fmt.Sprintf(`"%s"`, m.objects[key].etag))
		w.WriteHeader(http.StatusOK)
	case http.MethodHead:
		obj, ok := m.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(obj.data)))
		w.Header().Set("Content-Type", obj.contentType)
		w.Header().Set("ETag", fmt.Sprintf(`"%s"`, obj.etag))
		w.Header().Set("Last-Modified", obj.modTime.UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		obj, ok := m.objects[key]
		if !ok {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>not found</Message></Error>`) // Mock test server writes NoSuchKey XML body.
			return
		}
		data := obj.data
		if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
			parts := strings.Split(strings.TrimPrefix(rng, "bytes="), "-")
			sIdx, _ := strconv.Atoi(parts[0])
			eIdx := len(data) - 1
			if len(parts) > 1 && parts[1] != "" {
				eIdx, _ = strconv.Atoi(parts[1])
			}
			slice := data[sIdx : eIdx+1]
			w.Header().Set("Content-Type", obj.contentType)
			w.Header().Set("ETag", fmt.Sprintf(`"%s"`, obj.etag))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", sIdx, eIdx, len(data)))
			w.Header().Set("Content-Length", strconv.Itoa(len(slice)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(slice) // Mock test server writes partial byte range payload.
			return
		}
		w.Header().Set("Content-Type", obj.contentType)
		w.Header().Set("ETag", fmt.Sprintf(`"%s"`, obj.etag))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data) // Mock test server writes full object payload.
	case http.MethodDelete:
		delete(m.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestS3DriverFullFlowAndPresignedSigV4(t *testing.T) {
	srv, mock := newMockS3(t, "media-test")
	st := New(Options{
		Endpoint:        srv.URL,
		Bucket:          "media-test",
		Region:          "auto",
		AccessKeyID:     "AKIAEXAMPLE123",
		SecretAccessKey: "SECRETEXAMPLE456",
		PathStyle:       true,
		HTTPClient:      srv.Client(),
	})

	if st.DriverName() != "s3" {
		t.Fatalf("DriverName = %q, want s3", st.DriverName())
	}

	// Put + Head + Get + Range + List + Delete
	putInfo, err := st.PutObject(t.Context(), objectstore.PutInput{
		Key:         "media/hello.txt",
		Body:        strings.NewReader("hello-s3-world"),
		Size:        14,
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if putInfo.ETag != "etag-14" {
		t.Fatalf("PutObject ETag = %q, want etag-14", putInfo.ETag)
	}

	headInfo, err := st.HeadObject(t.Context(), "media/hello.txt")
	if err != nil || headInfo.Size != 14 || headInfo.ETag != "etag-14" {
		t.Fatalf("HeadObject: info=%+v err=%v", headInfo, err)
	}

	start, end := int64(6), int64(7)
	rangeOut, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "media/hello.txt", Start: &start, End: &end})
	if err != nil {
		t.Fatalf("GetObject range: %v", err)
	}
	partBytes, _ := io.ReadAll(rangeOut.Body)
	_ = rangeOut.Body.Close() // Test reader closed after verifying range bytes.
	if string(partBytes) != "s3" || rangeOut.ContentRange != "bytes 6-7/14" {
		t.Fatalf("unexpected range output: %q range=%q", partBytes, rangeOut.ContentRange)
	}

	listed, err := st.ListPrefix(t.Context(), "media/", 10, "")
	if err != nil || len(listed.Objects) != 1 || listed.Objects[0].Key != "media/hello.txt" {
		t.Fatalf("ListPrefix: %+v err=%v", listed, err)
	}

	// Presign PUT + verify SigV4 query parameters and path-style custom endpoint
	putGrant, err := st.PresignPut(t.Context(), objectstore.PresignInput{
		Key:         "media/presigned.bin",
		Expires:     5 * time.Minute,
		ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	u, err := url.Parse(putGrant.URL)
	if err != nil {
		t.Fatalf("parse presign put url: %v", err)
	}
	if u.Host != strings.TrimPrefix(srv.URL, "http://") || u.Path != "/media-test/media/presigned.bin" {
		t.Fatalf("expected path-style custom endpoint URL, got %s", putGrant.URL)
	}
	if u.Query().Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || u.Query().Get("X-Amz-Signature") == "" || u.Query().Get("X-Amz-Expires") != "300" {
		t.Fatalf("missing SigV4 parameters in presigned PUT URL: %s", putGrant.URL)
	}
	if !strings.Contains(u.Query().Get("X-Amz-Credential"), "AKIAEXAMPLE123/") || !strings.Contains(u.Query().Get("X-Amz-Credential"), "/auto/s3/aws4_request") {
		t.Fatalf("unexpected SigV4 credential scope: %s", u.Query().Get("X-Amz-Credential"))
	}

	// Presign GET with content disposition
	getGrant, err := st.PresignGet(t.Context(), objectstore.PresignInput{
		Key:                "media/hello.txt",
		Expires:            2 * time.Minute,
		ContentDisposition: `attachment; filename="hello.txt"`,
	})
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	gu, _ := url.Parse(getGrant.URL)
	if gu.Query().Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || gu.Query().Get("response-content-disposition") != `attachment; filename="hello.txt"` {
		t.Fatalf("unexpected presigned GET URL: %s", getGrant.URL)
	}

	// Multipart init -> presign part -> HTTP PUT to presigned part -> complete -> read back
	mp, err := st.InitMultipart(t.Context(), "media/stream.mp4", "video/mp4")
	if err != nil || mp.UploadID == "" {
		t.Fatalf("InitMultipart: %+v err=%v", mp, err)
	}
	p1Grant, err := st.PresignUploadPart(t.Context(), mp.Key, mp.UploadID, 1, 3*time.Minute)
	if err != nil {
		t.Fatalf("PresignUploadPart 1: %v", err)
	}
	p2Grant, err := st.PresignUploadPart(t.Context(), mp.Key, mp.UploadID, 2, 3*time.Minute)
	if err != nil {
		t.Fatalf("PresignUploadPart 2: %v", err)
	}

	uploadPart := func(grant objectstore.PresignGrant, body string) string {
		req, reqErr := http.NewRequestWithContext(t.Context(), grant.Method, grant.URL, strings.NewReader(body))
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		resp, doErr := srv.Client().Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		defer func() { _ = resp.Body.Close() }() // Mock test response body closed after status check.
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("presigned part PUT status = %d", resp.StatusCode)
		}
		return resp.Header.Get("ETag")
	}
	e1 := uploadPart(p1Grant, "ALPHA-")
	e2 := uploadPart(p2Grant, "OMEGA")

	completed, err := st.CompleteMultipart(t.Context(), mp.Key, mp.UploadID, []objectstore.CompletedPart{
		{PartNumber: 2, ETag: e2},
		{PartNumber: 1, ETag: e1},
	})
	if err != nil || completed.ETag != "mp-final-etag" {
		t.Fatalf("CompleteMultipart: %+v err=%v", completed, err)
	}
	assembled, err := st.GetObject(t.Context(), objectstore.GetInput{Key: mp.Key})
	if err != nil {
		t.Fatalf("GetObject completed multipart: %v", err)
	}
	gotAssembled, _ := io.ReadAll(assembled.Body)
	_ = assembled.Body.Close() // Test reader closed after verifying multipart assembly.
	if string(gotAssembled) != "ALPHA-OMEGA" {
		t.Fatalf("assembled multipart = %q, want ALPHA-OMEGA", gotAssembled)
	}

	// AbortMultipart
	mp2, err := st.InitMultipart(t.Context(), "media/abort.mp4", "video/mp4")
	if err != nil {
		t.Fatalf("InitMultipart abort: %v", err)
	}
	if err := st.AbortMultipart(t.Context(), mp2.Key, mp2.UploadID); err != nil {
		t.Fatalf("AbortMultipart: %v", err)
	}
	mock.mu.Lock()
	abortedCount := len(mock.aborted)
	mock.mu.Unlock()
	if abortedCount != 1 {
		t.Fatalf("expected 1 aborted multipart upload, got %d", abortedCount)
	}

	// Delete + 404 NotFound mapping
	if err := st.DeleteObject(t.Context(), "media/hello.txt"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if _, err := st.HeadObject(t.Context(), "media/hello.txt"); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if _, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "media/hello.txt"}); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on GET, got %v", err)
	}
}

func TestS3DriverUnconfiguredReturnsUnavailable(t *testing.T) {
	st := New(Options{})
	if _, err := st.HeadObject(t.Context(), "a/b"); !errors.Is(err, objectstore.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

type nonSeekableReader struct{ r io.Reader }

func (n nonSeekableReader) Read(p []byte) (int, error) { return n.r.Read(p) }

func TestS3DriverRelayUploadPartNonSeekableCopySourceAndPublicBaseURL(t *testing.T) {
	srv, mock := newMockS3(t, "media-test")
	st := New(Options{
		Endpoint:        srv.URL,
		PublicBaseURL:   "https://public-s3.example.test",
		UploadMode:      "auto",
		Bucket:          "media-test",
		Region:          "auto",
		AccessKeyID:     "AKIAEXAMPLE123",
		SecretAccessKey: "SECRETEXAMPLE456",
		PathStyle:       true,
		HTTPClient:      srv.Client(),
	})

	if modeProvider, ok := objectstore.AsUploadModeProvider(st); !ok || modeProvider.UploadTransportMode() != "auto" {
		t.Fatalf("UploadTransportMode = (%v, %q), want (true, auto)", ok, modeProvider.UploadTransportMode())
	}
	if New(Options{UploadMode: "inherit"}).UploadTransportMode() != "" {
		t.Fatalf("inherit uploadMode must normalize to empty string")
	}

	// Presigned URLs must use PublicBaseURL while server-side calls use internal Endpoint.
	presigned, err := st.PresignPut(t.Context(), objectstore.PresignInput{
		Key:         "staging/up-1",
		Expires:     5 * time.Minute,
		ContentType: "application/json",
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	pu, err := url.Parse(presigned.URL)
	if err != nil || pu.Host != "public-s3.example.test" || pu.Scheme != "https" {
		t.Fatalf("expected presigned URL to target PublicBaseURL, got %s", presigned.URL)
	}

	// Non-seekable io.Reader with unknown size (-1) must upload cleanly over plain HTTP.
	payload := `{"hello":"rustfs-relay"}`
	putInfo, err := st.PutObject(t.Context(), objectstore.PutInput{
		Key:         "staging/up-1",
		Body:        nonSeekableReader{r: strings.NewReader(payload)},
		Size:        -1,
		ContentType: "application/json",
	})
	if err != nil || putInfo.Size != int64(len(payload)) {
		t.Fatalf("PutObject non-seekable: info=%+v err=%v", putInfo, err)
	}

	// CopyObject must preserve '/' path separators in X-Amz-Copy-Source (never '%2F').
	if _, err := st.CopyObject(t.Context(), "staging/up-1", "blobs/ab/cd/hash1", "application/json"); err != nil {
		t.Fatalf("CopyObject: %v", err)
	}
	mock.mu.Lock()
	copySrcs := slices.Clone(mock.copySources)
	mock.mu.Unlock()
	if len(copySrcs) != 1 || copySrcs[0] != "media-test/staging/up-1" {
		t.Fatalf("CopySource = %v, want [media-test/staging/up-1]", copySrcs)
	}

	// Server-side UploadPart with non-seekable body returns authoritative S3 ETag.
	partUploader, ok := objectstore.AsPartUploader(st)
	if !ok {
		t.Fatalf("s3driver must implement objectstore.PartUploader")
	}
	mp, err := st.InitMultipart(t.Context(), "staging/mp-relay", "application/octet-stream")
	if err != nil {
		t.Fatalf("InitMultipart: %v", err)
	}
	etag1, err := partUploader.UploadPart(t.Context(), mp.Key, mp.UploadID, 1, nonSeekableReader{r: strings.NewReader("PART1-")}, -1)
	if err != nil || etag1 != "part-1-etag" {
		t.Fatalf("UploadPart 1: etag=%q err=%v", etag1, err)
	}
	etag2, err := partUploader.UploadPart(t.Context(), mp.Key, mp.UploadID, 2, strings.NewReader("PART2"), 5)
	if err != nil || etag2 != "part-2-etag" {
		t.Fatalf("UploadPart 2: etag=%q err=%v", etag2, err)
	}
	if _, err := st.CompleteMultipart(t.Context(), mp.Key, mp.UploadID, []objectstore.CompletedPart{
		{PartNumber: 1, ETag: etag1},
		{PartNumber: 2, ETag: etag2},
	}); err != nil {
		t.Fatalf("CompleteMultipart: %v", err)
	}
	out, err := st.GetObject(t.Context(), objectstore.GetInput{Key: mp.Key})
	if err != nil {
		t.Fatalf("GetObject assembled: %v", err)
	}
	gotBytes, _ := io.ReadAll(out.Body)
	_ = out.Body.Close()
	if string(gotBytes) != "PART1-PART2" {
		t.Fatalf("assembled relayed multipart = %q, want PART1-PART2", gotBytes)
	}
}

type cancelingGate struct {
	finished atomic.Bool
}

func (g *cancelingGate) Begin(parent context.Context) (context.Context, func(bool), error) {
	ctx, cancel := context.WithCancel(parent)
	return ctx, func(bool) {
		g.finished.Store(true)
		cancel()
	}, nil
}

func TestS3DriverGatedGetObjectBodySurvivesUntilClose(t *testing.T) {
	srv, _ := newMockS3(t, "gated-bucket")
	gate := &cancelingGate{}
	st := New(Options{
		Endpoint:        srv.URL,
		Bucket:          "gated-bucket",
		Region:          "auto",
		AccessKeyID:     "AKIAEXAMPLE",
		SecretAccessKey: "SECRETEXAMPLE",
		PathStyle:       true,
		HTTPClient:      srv.Client(),
		Gate:            gate,
	})
	payload := strings.Repeat("image-bytes-", 1024)
	if _, err := st.PutObject(t.Context(), objectstore.PutInput{
		Key:         "blobs/test.png",
		Body:        strings.NewReader(payload),
		Size:        int64(len(payload)),
		ContentType: "image/png",
	}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	gate.finished.Store(false)
	out, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "blobs/test.png"})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	if gate.finished.Load() {
		t.Fatal("dependency gate finished before GetObject body was closed (would cancel stream)")
	}
	got, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("reading GetObject body failed: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("body length mismatch: got %d want %d", len(got), len(payload))
	}
	if err := out.Body.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !gate.finished.Load() {
		t.Fatal("dependency gate was not released on GetObject Body.Close()")
	}
}

func TestS3DriverMapsPolicyErrorsAndQuotesMultipartETags(t *testing.T) {
	var seenCompleteBody string
	errorCases := map[string]struct {
		status   int
		xmlCode  string
		xmlMsg   string
		sentinel error
	}{
		"too-large": {http.StatusBadRequest, "EntityTooLarge", "Your proposed upload exceeds the maximum allowed object size.", objectstore.ErrEntityTooLarge},
		"too-small": {http.StatusBadRequest, "EntityTooSmall", "Your proposed upload is smaller than the minimum allowed object size.", objectstore.ErrEntityTooSmall},
		"denied":    {http.StatusForbidden, "AccessDenied", "Bucket policy denied PutObject.", objectstore.ErrAccessDenied},
		"full":      {http.StatusInsufficientStorage, "QuotaExceeded", "Bucket quota exceeded.", objectstore.ErrStorageFull},
		"throttled": {http.StatusServiceUnavailable, "SlowDown", "Please reduce your request rate.", objectstore.ErrThrottled},
		"bad-part":  {http.StatusBadRequest, "InvalidPart", "One or more of the specified parts could not be found.", objectstore.ErrMultipartInvalid},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/err-bucket/")
		if r.Method == http.MethodPost && r.URL.Query().Get("uploadId") != "" {
			raw, _ := io.ReadAll(r.Body)
			seenCompleteBody = string(raw)
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult><ETag>"final-etag"</ETag></CompleteMultipartUploadResult>`)
			return
		}
		if tc, ok := errorCases[key]; ok {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, tc.xmlCode, tc.xmlMsg)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	baseTransport := &http.Transport{ResponseHeaderTimeout: 10 * time.Second}
	clientWithShortHeader := &http.Client{Transport: baseTransport, Timeout: 30 * time.Second}
	st := New(Options{
		Endpoint:        srv.URL,
		Bucket:          "err-bucket",
		Region:          "auto",
		AccessKeyID:     "AKIA",
		SecretAccessKey: "SECRET",
		PathStyle:       true,
		HTTPClient:      clientWithShortHeader,
	})
	if baseTransport.ResponseHeaderTimeout != 10*time.Second {
		t.Fatal("s3driver mutated caller's shared http.Transport")
	}

	for key, tc := range errorCases {
		_, err := st.PutObject(t.Context(), objectstore.PutInput{
			Key:         key,
			Body:        strings.NewReader("payload"),
			Size:        7,
			ContentType: "application/octet-stream",
		})
		if !errors.Is(err, tc.sentinel) {
			t.Fatalf("%s: expected errors.Is(%v), got %v", key, tc.sentinel, err)
		}
		var se *objectstore.StorageError
		if !errors.As(err, &se) || se.UpstreamCode != tc.xmlCode || se.UpstreamMessage != tc.xmlMsg {
			t.Fatalf("%s: expected structured StorageError(%s, %s), got %+v", key, tc.xmlCode, tc.xmlMsg, se)
		}
	}

	if _, err := st.CompleteMultipart(t.Context(), "multipart-obj", "up-1", []objectstore.CompletedPart{
		{PartNumber: 1, ETag: "abc123"},
	}); err != nil {
		t.Fatalf("CompleteMultipart: %v", err)
	}
	if !strings.Contains(seenCompleteBody, `<ETag>"abc123"</ETag>`) && !strings.Contains(seenCompleteBody, `<ETag>&#34;abc123&#34;</ETag>`) {
		t.Fatalf("expected quoted ETag in CompleteMultipart XML, got: %s", seenCompleteBody)
	}
}

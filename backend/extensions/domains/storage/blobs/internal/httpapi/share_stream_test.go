package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

type streamGuard struct {
	Guard
	p *access.Principal
}

func (g streamGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}

type streamResponder struct{ transport.Responder }

func (streamResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.WriteHeader(spec.Status)
}

type checkVisit func(context.Context, api.ShareStreamCheck) error

func (f checkVisit) AuthorizeShareStream(ctx context.Context, in api.ShareStreamCheck) error {
	return f(ctx, in)
}

type rangeObjects struct {
	objectstore.Store
	calls int
}

func (s *rangeObjects) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	s.calls++
	if in.Start == nil || *in.Start != 0 || in.End == nil || *in.End != 1 {
		return objectstore.GetOutput{}, errors.New("unexpected range")
	}
	return objectstore.GetOutput{Body: io.NopCloser(strings.NewReader("ab")), ContentLength: 2, ContentRange: "bytes 0-1/7"}, nil
}

type offlineConverter struct{}

func (offlineConverter) Supports(string, string) bool { return true }
func (offlineConverter) Render(context.Context, docpreview.RenderInput) (docpreview.RenderOutput, error) {
	return docpreview.RenderOutput{}, docpreview.ErrUnavailable
}

type renderReply func(docpreview.RenderInput) docpreview.RenderOutput

func (renderReply) Supports(string, string) bool { return true }
func (f renderReply) Render(_ context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error) {
	return f(in), nil
}

func TestShareStreamRechecksVisitBeforeEveryObjectRead(t *testing.T) {
	signer, err := blobs.NewTokenSigner("test-storage-signing-key", nil)
	if err != nil {
		t.Fatal(err)
	}
	grants := store.New(nil, nil, signer, nil, 0)
	hash := blobs.DigestBytes([]byte("abcdefg"))
	objects := &rangeObjects{}
	principal := &access.Principal{AccountID: "employee", SessionID: "session"}
	h := Handlers{Grants: grants, ShareGrants: grants, Guard: streamGuard{p: principal}, Responder: streamResponder{}, Objects: objects}
	viewActive := true
	var expectedFile, expectedMIME string
	var expectedConversion bool
	h.ShareAuthorizer = checkVisit(func(_ context.Context, got api.ShareStreamCheck) error {
		want := api.ShareStreamCheck{ShareID: "share", ViewID: "view", NodeID: "node", Action: got.Action, SHA256: hash, AccountID: "employee", SessionID: "session", ClientIP: "192.0.2.1", VisitorToken: "visitor", VersionNo: 3, ShareRevision: 4, Filename: expectedFile, MIMEType: expectedMIME, RequireConversion: expectedConversion}
		if got != want {
			t.Fatalf("incorrect authorization context: %+v", got)
		}
		if !viewActive {
			return errors.New("visit no longer authorized")
		}
		return nil
	})
	for _, action := range []string{api.StreamActionPreview, api.StreamActionDownload} {
		t.Run(action, func(t *testing.T) {
			in := api.ShareStreamInput{Action: action, SHA256: hash, Filename: "example.html", MIMEType: "text/html", AccountID: "employee", ShareID: "share", ViewID: "view", NodeID: "node", VersionNo: 3, ShareRevision: 4}
			expectedFile, expectedMIME, expectedConversion = in.Filename, in.MIMEType, in.RequireConversion
			g, err := grants.IssueShareStream(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			if g.URL != "/api/v1/storage/"+action+"/"+g.Token {
				t.Fatal("grant is not relative")
			}
			call := func() *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodGet, g.URL, nil)
				req.SetPathValue("token", g.Token)
				req.AddCookie(&http.Cookie{Name: "kanri_share_visitor", Value: "visitor"})
				req.Header.Set("Range", "bytes=0-1")
				rec := httptest.NewRecorder()
				if action == api.StreamActionPreview {
					h.streamPreview(rec, req)
				} else {
					h.streamDownload(rec, req)
				}
				if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
					t.Fatalf("cache policy: %v", rec.Header())
				}
				return rec
			}
			viewActive = true
			allowed := call()
			if allowed.Code != 206 || allowed.Body.String() != "ab" || allowed.Header().Get("Content-Range") != "bytes 0-1/7" {
				t.Fatalf("range result: %+v", allowed)
			}
			if action == api.StreamActionPreview && (allowed.Header().Get("Content-Type") != "text/plain; charset=utf-8" || !strings.Contains(allowed.Header().Get("Content-Security-Policy"), "sandbox")) {
				t.Fatal("active content escaped the inline preview policy")
			}
			reads := objects.calls
			sessionGuard := h.Guard
			h.Guard = streamGuard{p: &access.Principal{AccountID: "employee", SessionID: "session", AuthMethod: access.AuthPAT, ScopeList: "files:write"}}
			if got := call(); got.Code != 403 || objects.calls != reads {
				t.Fatal("missing PAT scope allowed file bytes")
			}
			h.Guard = sessionGuard
			viewActive = false
			if got := call(); got.Code != 403 || got.Body.Len() != 0 || objects.calls != reads {
				t.Fatal("revoked visit read bytes")
			}
			authorizer := h.ShareAuthorizer
			h.ShareAuthorizer = nil
			if got := call(); got.Code != 503 || objects.calls != reads {
				t.Fatal("missing authorizer read bytes")
			}
			h.ShareAuthorizer = authorizer
			if action != api.StreamActionPreview {
				return
			}
			viewActive = true
			in.RequireConversion = true
			in.Filename = "source.docx"
			expectedFile, expectedMIME, expectedConversion = in.Filename, in.MIMEType, in.RequireConversion
			g, err = grants.IssueShareStream(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			for _, converter := range []docpreview.Converter{nil, offlineConverter{}} {
				h.PreviewConverter = converter
				if got := call(); got.Code != 503 || objects.calls != reads || got.Body.Len() != 0 {
					t.Fatal("failed conversion returned original data")
				}
			}
			in.RequireConversion = false
			in.Filename, in.MIMEType, in.WatermarkText = "guide.pdf", "application/pdf", "recipient"
			expectedFile, expectedMIME, expectedConversion = in.Filename, in.MIMEType, in.RequireConversion
			g, err = grants.IssueShareStream(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			for _, converter := range []docpreview.Converter{nil, offlineConverter{}, renderReply(func(docpreview.RenderInput) docpreview.RenderOutput {
				return docpreview.RenderOutput{Body: io.NopCloser(strings.NewReader("unmarked")), MIMEType: "application/pdf"}
			})} {
				h.PreviewConverter = converter
				if got := call(); got.Code != 503 || got.Body.Len() != 0 || objects.calls != reads {
					t.Fatal("failed protected PDF rendering disclosed bytes")
				}
			}
			h.PreviewConverter = renderReply(func(in docpreview.RenderInput) docpreview.RenderOutput {
				if !in.EnforceWatermarkPolicy || in.WatermarkText != "recipient" {
					t.Fatal("missing watermark policy")
				}
				return docpreview.RenderOutput{Body: io.NopCloser(strings.NewReader("marked")), MIMEType: "application/pdf", SizeBytes: 6, Watermarked: true}
			})
			if got := call(); got.Code != 200 || got.Body.String() != "marked" || got.Header().Get("X-Kanri-Watermarked") != "true" || objects.calls != reads {
				t.Fatal("marked preview was not delivered")
			}
			h.PreviewConverter = renderReply(func(docpreview.RenderInput) docpreview.RenderOutput {
				return docpreview.RenderOutput{UseOriginalPDF: true}
			})
			if got := call(); got.Code != 206 || got.Body.String() != "ab" || objects.calls != reads+1 {
				t.Fatal("disabled physical watermark did not permit native PDF ranges")
			}
		})
	}
}

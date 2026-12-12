package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

type stubDocEngine struct {
	docpreview.Engine
}

func (stubDocEngine) ExtractText(_ context.Context, data []byte, _, _ string) (string, error) {
	return "EXTRACTED:" + string(data), nil
}

type stubPDFExportGrants struct {
	stubBlobGrants
	exportCalls int
}

func (g *stubPDFExportGrants) IssuePDFExportGrantWithCIDRs(_ context.Context, in StreamGrantInput, _ []string) (PresignedGrant, error) {
	g.exportCalls++
	return PresignedGrant{URL: "/api/v1/blobs/stream/pdf-export-" + in.SHA256, ExpiresAt: 999999}, nil
}

type stubSharePreviewSvc struct {
	lastHideHidden   bool
	lastHideFormulas bool
	lastWatermark    string
}

func (s *stubSharePreviewSvc) GetBlobPreviewStatus(_ context.Context, sha256, _, _ string) (PreviewBlobStatus, error) {
	return PreviewBlobStatus{SourceSHA256: sha256, Status: "ready", PageCount: 3, ConverterEngine: "gotenberg"}, nil
}
func (s *stubSharePreviewSvc) TriggerBlobRender(_ context.Context, sha256, _, _ string, _ bool) (PreviewBlobStatus, error) {
	return PreviewBlobStatus{SourceSHA256: sha256, Status: "ready", PageCount: 3, ConverterEngine: "gotenberg"}, nil
}
func (s *stubSharePreviewSvc) GetBlobPreviewPage(_ context.Context, _, _, _ string, _ int, wm string, _ bool, _ string) ([]byte, string, bool, error) {
	s.lastWatermark = wm
	return []byte("%PDF-1.4"), "application/pdf", wm != "", nil
}
func (s *stubSharePreviewSvc) GetBlobSpreadsheetMeta(_ context.Context, _, _, _ string, hideHidden bool) (docpreview.SpreadsheetMeta, error) {
	s.lastHideHidden = hideHidden
	return docpreview.SpreadsheetMeta{Format: "xlsx", TotalSheets: 1}, nil
}
func (s *stubSharePreviewSvc) GetBlobSpreadsheetRows(_ context.Context, _, _, _ string, _, _, _ int, _ string, _ int, hideHidden, hideFormulas bool) (docpreview.SpreadsheetRowsPage, error) {
	s.lastHideHidden = hideHidden
	s.lastHideFormulas = hideFormulas
	return docpreview.SpreadsheetRowsPage{SheetIndex: 0, SheetName: "Sheet1"}, nil
}
func (s *stubSharePreviewSvc) GetBlobSlidesMeta(_ context.Context, _, _, _ string) (docpreview.SlidesMeta, error) {
	return docpreview.SlidesMeta{Format: "pptx", SlideCount: 2, AspectRatio: "16:9"}, nil
}

func TestClassifyPreviewKindOfficeEmailEbook(t *testing.T) {
	cases := map[string]string{
		"report.docx": "office",
		"macro.docm":  "office",
		"note.rtf":    "office",
		"legacy.wps":  "office",
		"sheet.xlsm":  "office",
		"sheet.ods":   "office",
		"deck.ppsx":   "office",
		"deck.odp":    "office",
		"mail.eml":    "email",
		"mail.msg":    "email",
		"book.epub":   "ebook",
	}
	for name, want := range cases {
		if got := spaces.ClassifyPreviewKind(name, ""); got != want {
			t.Fatalf("ClassifyPreviewKind(%q) = %q; want %q", name, got, want)
		}
	}
}

func TestOfficeSemanticVersionDiffPDFExportAndSharePreview(t *testing.T) {
	ctx := t.Context()
	fx := newWave6Fixture(t)
	pdfGrants := &stubPDFExportGrants{}
	sharePrev := &stubSharePreviewSvc{}
	fx.st.blobGrants = pdfGrants
	fx.st.docEngine = stubDocEngine{}
	fx.st.previewSvc = sharePrev

	admin := api.Actor{AccountID: "admin-1", SuperAdmin: true}
	now := fx.clk.Now().UnixMilli()
	sp, err := fx.st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:  "office-space",
		Name:  "Office Space",
		Actor: admin,
		Now:   now,
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}

	b1, err := fx.blobs.PutBytes(ctx, []byte("PK-v1-alpha"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", admin.AccountID, now+1)
	if err != nil {
		t.Fatal(err)
	}
	node, err := fx.st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  sp.SpaceID,
		Name:     "proposal.docx",
		BlobHash: b1.SHA256,
		MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		Actor:    admin,
		Now:      now + 1,
	})
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}

	b2, err := fx.blobs.PutBytes(ctx, []byte("PK-v2-beta"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", admin.AccountID, now+2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:       sp.SpaceID,
		NodeID:        node.NodeID,
		BaseVersionNo: 1,
		BlobHash:      b2.SHA256,
		Actor:         admin,
		Now:           now + 2,
	}); err != nil {
		t.Fatalf("UpdateFileContent: %v", err)
	}

	// 1. Semantic Office diff extracts text via DocEngine instead of diffing raw ZIP bytes.
	diff, err := fx.st.DiffNodeVersions(ctx, sp.SpaceID, node.NodeID, 1, 2, admin)
	if err != nil {
		t.Fatalf("DiffNodeVersions: %v", err)
	}
	foundDel, foundIns := false, false
	for _, ln := range diff.Lines {
		if ln.Op == "delete" && ln.Text == "EXTRACTED:PK-v1-alpha" {
			foundDel = true
		}
		if ln.Op == "insert" && ln.Text == "EXTRACTED:PK-v2-beta" {
			foundIns = true
		}
	}
	if !foundDel || !foundIns {
		t.Fatalf("expected extracted semantic diff lines, got %+v", diff.Lines)
	}

	// 2. NodeLookupStore.GetNodeVersionDetail resolves historical version 1 blob.
	lookup := NewNodeLookup(fx.st.handle)
	v1, err := lookup.GetNodeVersionDetail(ctx, sp.SpaceID, node.NodeID, 1)
	if err != nil || !v1.Exists || v1.BlobHash != b1.SHA256 || v1.Name != "proposal.docx" {
		t.Fatalf("GetNodeVersionDetail v1 = %+v, err=%v", v1, err)
	}

	// 3. CreatePDFExportSession succeeds for download-capable actor and rewrites filename to .pdf.
	expSess, err := fx.st.CreatePDFExportSession(ctx, sp.SpaceID, node.NodeID, nil, admin)
	if err != nil || expSess.Filename != "proposal.pdf" || expSess.MIMEType != "application/pdf" || pdfGrants.exportCalls != 1 {
		t.Fatalf("CreatePDFExportSession failed: sess=%+v calls=%d err=%v", expSess, pdfGrants.exportCalls, err)
	}

	// 4. Negative control: preview-only user without capDownload is denied PDF export with ErrForbidden.
	fx.acl.nodeCaps["preview-user|*"] = []string{capBrowse, capPreview}
	previewOnly := api.Actor{AccountID: "preview-user"}
	if _, err := fx.st.CreatePDFExportSession(ctx, sp.SpaceID, node.NodeID, nil, previewOnly); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for preview-only PDF export, got %v", err)
	}

	// 5. Async share Office preview delegation enforces preview_only redaction.
	_, rawToken, err := fx.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID:     sp.SpaceID,
		NodeID:      node.NodeID,
		Mode:        api.ShareModePreviewOnly,
		AccessScope: api.ShareScopePublic,
		Actor:       admin,
		Now:         now + 5,
	})
	if err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
	visitor := api.Actor{
		ClientIP:       "198.51.100.2",
		ShareAdmission: api.ShareAdmission{VisitorToken: "visitor-1", OpeningID: "open-1"},
	}
	acc, err := fx.st.AccessShare(ctx, rawToken, "", visitor, now+6)
	if err != nil {
		t.Fatalf("AccessShare: %v", err)
	}
	visitor.ShareAdmission.ViewToken = acc.ViewToken

	shStatus, err := fx.st.GetSharePreviewStatus(ctx, rawToken, "", "", visitor, now+7)
	if err != nil || shStatus.Status != "ready" || shStatus.ConverterEngine != "gotenberg" {
		t.Fatalf("GetSharePreviewStatus failed: st=%+v err=%v", shStatus, err)
	}
	if _, err := fx.st.GetShareSpreadsheetRows(ctx, rawToken, "", "", 0, 0, 50, "", -1, visitor, now+7); err != nil {
		t.Fatalf("GetShareSpreadsheetRows failed: %v", err)
	}
	if !sharePrev.lastHideHidden || !sharePrev.lastHideFormulas {
		t.Fatalf("expected preview_only share to redact hidden sheets and formulas")
	}
	slidesMeta, err := fx.st.GetShareSlidesMeta(ctx, rawToken, "", "", visitor, now+7)
	if err != nil || slidesMeta.SlideCount != 2 {
		t.Fatalf("GetShareSlidesMeta failed: meta=%+v err=%v", slidesMeta, err)
	}
}

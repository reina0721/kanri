package store

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	"testing"
	"time"
)

type pageMetadata struct{ on bool }

func (m pageMetadata) GetNodeDetail(context.Context, string, string) (NodeDetail, error) {
	return NodeDetail{Exists: true, Kind: "file", Name: "guide.pdf", MIMEType: "application/pdf", BlobHash: "hash"}, nil
}
func (m pageMetadata) GetSpaceBrief(context.Context, string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, Name: "Docs", WatermarkEnabled: m.on, WatermarkTemplate: "{{ip}}"}, nil
}

type pageBlobs struct{ BlobStore }

func (pageBlobs) ReadBounded(context.Context, string, int64) ([]byte, BlobInfo, error) {
	return []byte("source"), BlobInfo{}, nil
}

type pageEngine struct {
	docpreview.Engine
	text string
}

func (e *pageEngine) ExtractPagePDF(context.Context, []byte, int) ([]byte, error) {
	return []byte("page"), nil
}
func (e *pageEngine) WatermarkPDF(_ context.Context, r docpreview.WatermarkRequest) ([]byte, error) {
	e.text = r.Text
	return []byte("marked"), nil
}

type pageWatermarks struct{ t *testing.T }

func (r pageWatermarks) RenderViewerWatermark(_ context.Context, template, space, file, id string, uid int64, ip string, now time.Time) string {
	if template != "{{ip}}" || space != "Docs" || file != "guide.pdf" || id != "employee" || uid != 7 || ip != "192.0.2.3" || now.IsZero() {
		r.t.Fatalf("watermark input = %q %q %q %q %d %q %v", template, space, file, id, uid, ip, now)
	}
	return "owner-rendered label"
}
func TestPreviewPageUsesSpaceWatermarkProjection(t *testing.T) {
	actor := api.WatermarkActor{AccountID: "employee", UID: 7, ClientIP: "192.0.2.3"}
	for _, enabled := range []bool{false, true} {
		e := &pageEngine{}
		svc := New(Deps{Engine: e, Metadata: pageMetadata{enabled}, Blobs: pageBlobs{}, Watermarks: pageWatermarks{t}})
		got, on, err := svc.GetNodePreviewPage(t.Context(), "space", "file", actor, true, 1)
		if err != nil || on != enabled {
			t.Fatalf("on=%v err=%v", on, err)
		}
		if enabled && (string(got) != "marked" || e.text != "owner-rendered label") {
			t.Fatal(string(got), e.text)
		}
		if !enabled && (string(got) != "page" || e.text != "") {
			t.Fatal(string(got), e.text)
		}
	}
}

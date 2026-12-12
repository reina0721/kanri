package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
)

type resolvedPeer struct{ geoip.PeerExtractor }

func (resolvedPeer) ClientIP(*http.Request) (netip.Addr, bool) {
	return netip.MustParseAddr("2001:db8::8"), true
}

type viewerService struct {
	api.Service
	viewer api.WatermarkActor
}

func (s *viewerService) GetNodePreviewPageEx(_ context.Context, _, _ string, v api.WatermarkActor, _ bool, _ int, _ api.PreviewPageOptions) (api.PreviewPageResult, error) {
	s.viewer = v
	return api.PreviewPageResult{Data: []byte("page"), MIMEType: "application/pdf", Watermarked: true}, nil
}
func TestPDFViewerUsesTrustedSourceAndAuthenticatedUID(t *testing.T) {
	for _, tc := range []struct {
		extractor geoip.PeerExtractor
		want      string
	}{
		{resolvedPeer{}, "2001:db8::8"}, {nil, "192.0.2.8"},
	} {
		s := &viewerService{}
		h := Handlers{Service: s, PeerExtractor: tc.extractor}
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.SetPathValue("spaceId", "space")
		r.SetPathValue("nodeId", "node")
		r.SetPathValue("page", "1")
		r.RemoteAddr = "192.0.2.8:1234"
		r.Header.Set("X-Forwarded-For", "192.0.2.77")
		w := httptest.NewRecorder()
		h.getPreviewPage(w, r, access.Principal{AccountID: "employee", UID: 7})
		if w.Code != http.StatusOK || s.viewer.AccountID != "employee" || s.viewer.UID != 7 || s.viewer.ClientIP != tc.want {
			t.Fatalf("%d: %+v", w.Code, s.viewer)
		}
	}
}

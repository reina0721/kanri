package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
)

type stubGuard struct{}

func (stubGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{AccountID: "u1"}) }
}
func (stubGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{AccountID: "u1"}) }
}
func (stubGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{AccountID: "admin-1"}) }
}

type routeCollector struct {
	routes []transport.Route
}

func (c *routeCollector) AddRoute(rt transport.Route) error {
	c.routes = append(c.routes, rt)
	return nil
}

type jsonResponder struct {
	transport.Responder
}

func (jsonResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}
func (jsonResponder) OK(w http.ResponseWriter, _ *http.Request, v any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v) // Test response encoder.
}
func (jsonResponder) Created(w http.ResponseWriter, _ *http.Request, v any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(v) // Test response encoder.
}
func (jsonResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (jsonResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(spec) // Test error encoder.
}
func (jsonResponder) AcceptedLocales(*http.Request) []string { return []string{"en"} }

type adminServiceStub struct {
	api.Service
	statusOut   api.AdminPreviewStatus
	extIn       api.ProbeExternalInput
	extOut      docpreview.ProbeResult
	ocrIn       api.ProbeOCRInput
	ocrOut      docpreview.OCRProbeResult
	sampleIn    api.WatermarkSampleInput
	sampleOut   api.WatermarkSampleResult
	err         error
}

func (s *adminServiceStub) GetAdminStatus(context.Context) (api.AdminPreviewStatus, error) {
	return s.statusOut, s.err
}
func (s *adminServiceStub) ProbeExternal(_ context.Context, in api.ProbeExternalInput) (docpreview.ProbeResult, error) {
	s.extIn = in
	return s.extOut, s.err
}
func (s *adminServiceStub) ProbeOCR(_ context.Context, in api.ProbeOCRInput) (docpreview.OCRProbeResult, error) {
	s.ocrIn = in
	return s.ocrOut, s.err
}
func (s *adminServiceStub) GenerateWatermarkSample(_ context.Context, in api.WatermarkSampleInput) (api.WatermarkSampleResult, error) {
	s.sampleIn = in
	return s.sampleOut, s.err
}

func TestRegisterDeclaresAdminRoutesWithPermissions(t *testing.T) {
	rc := &routeCollector{}
	h := Handlers{Service: &adminServiceStub{}, Guard: stubGuard{}, Responder: jsonResponder{}}
	if err := h.Register(rc); err != nil {
		t.Fatalf("Register err: %v", err)
	}
	if len(rc.routes) != 18 {
		t.Fatalf("expected 18 routes, got %d", len(rc.routes))
	}
	wantPerms := map[string]string{
		"GET /api/v1/admin/preview/status":             "admin.runtimeconfig.read",
		"GET /api/v1/admin/preview/failed":             "admin.runtimeconfig.read",
		"POST /api/v1/admin/preview/purge":             "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/retry-failed":      "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/smoke-test":        "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/probe":             "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/libreoffice/probe": "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/rasterizer/probe":  "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/ocr/probe":         "admin.runtimeconfig.write",
		"POST /api/v1/admin/preview/watermark-sample":  "admin.runtimeconfig.read",
	}
	seen := map[string]string{}
	for _, rt := range rc.routes {
		seen[rt.ID] = rt.Permission
	}
	for id, want := range wantPerms {
		if got, ok := seen[id]; !ok || got != want {
			t.Fatalf("route %q permission = %q (exists=%v); want %q", id, got, ok, want)
		}
	}
}

func TestAdminEndpointsHTTPContract(t *testing.T) {
	// 1x1 valid PNG payload for sample response.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	svc := &adminServiceStub{
		statusOut: api.AdminPreviewStatus{
			Enabled:            true,
			ExternalConfigured: true,
			ExternalEnabled:    true,
			ExternalURL:        "http://gotenberg:3000",
			CJKFontConfigured:  true,
			WatermarkEnabled:   true,
			WatermarkTiled:     true,
			WatermarkOpacity:   0.22,
			WatermarkRotation:  -30,
			WatermarkFontSize:  24,
			OCREnabled:         true,
			OCRDriver:          "http",
			ArtifactCount:      7,
			ArtifactTotalBytes: 4096,
		},
		extOut: docpreview.ProbeResult{Configured: true, Healthy: true, StatusCode: 200, LatencyMs: 11, Version: "8.9", Message: "up"},
		ocrOut: docpreview.OCRProbeResult{Driver: "http", Healthy: true, LatencyMs: 19, SampleOut: "hello", Message: "ok"},
		sampleOut: api.WatermarkSampleResult{
			MIMEType: "image/png",
			PNGBytes: pngBuf.Bytes(),
			Width:    640,
			Height:   360,
			Text:     "CONFIDENTIAL",
		},
	}
	h := Handlers{Service: svc, Guard: stubGuard{}, Responder: jsonResponder{}}
	adminPrincipal := access.Principal{AccountID: "admin-1"}

	// GET /api/v1/admin/preview/status
	{
		r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/preview/status", nil)
		w := httptest.NewRecorder()
		h.adminStatus(w, r, adminPrincipal)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status endpoint: code=%d cc=%q", w.Code, w.Header().Get("Cache-Control"))
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{
			"enabled", "externalConfigured", "externalEnabled", "externalUrl", "cjkFontConfigured",
			"watermarkEnabled", "watermarkTiled", "watermarkOpacity", "watermarkRotation", "watermarkFontSize",
			"ocrEnabled", "ocrDriver", "artifactCount", "artifactTotalBytes",
		} {
			if _, ok := body[k]; !ok {
				t.Fatalf("missing status JSON key %q in %v", k, body)
			}
		}
	}

	// POST /api/v1/admin/preview/probe (accepts comma-separated CIDRs string)
	{
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/preview/probe", strings.NewReader(`{"externalServiceUrl":"http://g:3000","allowedInternalCidrs":"10.0.0.0/8, 172.16.0.0/12"}`))
		w := httptest.NewRecorder()
		h.adminProbeExternal(w, r, adminPrincipal)
		if w.Code != http.StatusOK {
			t.Fatalf("probe endpoint code=%d body=%s", w.Code, w.Body.String())
		}
		if !slices.Equal(svc.extIn.AllowedInternalCIDRs, []string{"10.0.0.0/8", "172.16.0.0/12"}) {
			t.Fatalf("unexpected parsed CIDRs: %v", svc.extIn.AllowedInternalCIDRs)
		}
	}

	// POST /api/v1/admin/preview/ocr/probe (accepts array CIDRs + acceptsPdf)
	{
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/preview/ocr/probe", strings.NewReader(`{"driver":"http","endpoint":"http://ocr/v1","acceptsPdf":true,"allowedInternalCidrs":["127.0.0.1/32"]}`))
		w := httptest.NewRecorder()
		h.adminProbeOCR(w, r, adminPrincipal)
		if w.Code != http.StatusOK {
			t.Fatalf("ocr probe code=%d body=%s", w.Code, w.Body.String())
		}
		if svc.ocrIn.Driver != "http" || svc.ocrIn.AcceptsPDF == nil || !*svc.ocrIn.AcceptsPDF || !slices.Equal(svc.ocrIn.AllowedInternalCIDRs, []string{"127.0.0.1/32"}) {
			t.Fatalf("unexpected parsed OCR probe input: %+v", svc.ocrIn)
		}
	}

	// POST /api/v1/admin/preview/watermark-sample
	{
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/preview/watermark-sample", strings.NewReader(`{"text":"CONFIDENTIAL","opacity":0.3,"rotation":-20,"fontSize":26,"tiled":false}`))
		w := httptest.NewRecorder()
		h.adminWatermarkSample(w, r, adminPrincipal)
		if w.Code != http.StatusOK {
			t.Fatalf("watermark sample code=%d body=%s", w.Code, w.Body.String())
		}
		var dto watermarkSampleDTO
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
			t.Fatal(err)
		}
		if dto.MIMEType != "image/png" || dto.Width != 640 || dto.Height != 360 || dto.Text != "CONFIDENTIAL" {
			t.Fatalf("unexpected watermark sample DTO: %+v", dto)
		}
		raw, err := base64.StdEncoding.DecodeString(dto.DataBase64)
		if err != nil || !bytes.Equal(raw, pngBuf.Bytes()) {
			t.Fatalf("decoded base64 mismatch: err=%v len=%d", err, len(raw))
		}
		if svc.sampleIn.Tiled == nil || *svc.sampleIn.Tiled {
			t.Fatalf("expected tiled=false passed to service, got %+v", svc.sampleIn)
		}
	}

	// Error mapping check.
	svc.err = api.ErrInvalidInput
	{
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/preview/watermark-sample", nil)
		w := httptest.NewRecorder()
		h.adminWatermarkSample(w, r, adminPrincipal)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 on ErrInvalidInput, got %d", w.Code)
		}
	}
}

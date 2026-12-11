package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

type stubSafeClient struct {
	client *http.Client
}

func (s stubSafeClient) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return s.client.Do(req)
}

type fakeOCRPlugin struct {
	out string
}

func (f fakeOCRPlugin) Recognize(_ context.Context, _ docpreview.OCRRequest, _ docpreview.OCRRuntimeSettings) (docpreview.OCRResult, error) {
	return docpreview.OCRResult{Text: f.out, Engine: "plugin-ocr", PagesProcessed: 1, UsedOCR: true}, nil
}

func (f fakeOCRPlugin) Probe(_ context.Context, _ docpreview.OCRRuntimeSettings) (docpreview.OCRProbeResult, error) {
	return docpreview.OCRProbeResult{Driver: "plugin", Healthy: true, SampleOut: f.out, Message: "ok"}, nil
}

func TestProbeExternalGotenberg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "up", "version": "8.15.0"})
	}))
	defer srv.Close()

	eng := New(stubSafeClient{client: srv.Client()}, "", "", nil)
	res, err := eng.ProbeExternal(context.Background(), docpreview.RuntimeSettings{
		ExternalServiceURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("expected healthy gotenberg probe, got err: %v", err)
	}
	if !res.Configured || !res.Healthy || res.Version != "8.15.0" {
		t.Fatalf("unexpected probe result: %+v", res)
	}
}

func TestHTTPOCRAndPassiveProviderPriority(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]string{{"text": "发票金额 1280 元"}, {"text": "Kanri OCR Test"}},
		})
	}))
	defer srv.Close()

	samplePNG, err := syntheticProbePNG()
	if err != nil {
		t.Fatal(err)
	}

	eng := New(stubSafeClient{client: srv.Client()}, "", "", nil)
	eng.SetOCR(func(_ context.Context) docpreview.OCRRuntimeSettings {
		return docpreview.OCRRuntimeSettings{
			Enabled:         true,
			Driver:          "http",
			Endpoint:        srv.URL,
			APIToken:        "tok-123",
			AutoIndexImages: true,
		}
	}, nil)

	res, err := eng.ExtractTextWithOCR(context.Background(), samplePNG, "image/png", "scan.png")
	if err != nil {
		t.Fatalf("http ocr failed: %v", err)
	}
	if !res.UsedOCR || !strings.Contains(res.Text, "发票金额 1280 元") {
		t.Fatalf("unexpected ocr result: %+v", res)
	}

	probe, err := eng.ProbeOCR(context.Background(), docpreview.OCRRuntimeSettings{})
	if err != nil || !probe.Healthy {
		t.Fatalf("expected healthy ocr probe, got probe=%+v err=%v", probe, err)
	}

	// Passive plugin provider takes precedence over built-in driver.
	eng.SetOCR(func(_ context.Context) docpreview.OCRRuntimeSettings {
		return docpreview.OCRRuntimeSettings{
			Enabled:         true,
			Driver:          "http",
			AutoIndexImages: true,
		}
	}, []docpreview.OCRProvider{{ID: "custom.ocr", Priority: 100, Engine: fakeOCRPlugin{out: "plugin extracted"}}})

	res2, err := eng.ExtractTextWithOCR(context.Background(), samplePNG, "image/png", "scan.png")
	if err != nil {
		t.Fatalf("passive ocr plugin failed: %v", err)
	}
	if res2.Text != "plugin extracted" || res2.Engine != "plugin-ocr" {
		t.Fatalf("expected passive plugin output, got %+v", res2)
	}
}

package tracing

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

func TestOTLPProtocolAutoDetectsAndExportsSpans(t *testing.T) {
	var receivedBytes atomic.Int64
	var receivedRequests atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" || r.Method != http.MethodPost {
			t.Errorf("unexpected OTLP request: %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		receivedBytes.Add(int64(len(body)))
		receivedRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	tr := mustNew(t, Settings{
		Endpoint:    collector.URL + "/v1/traces",
		SampleRatio: 1,
	}, dedicatedClient(collector.Client().Transport), nil, nil)

	ctx, end := tr.Start(t.Context(), "storage.mobility")
	_, endJob := tr.Start(ctx, "jobs.heavy.blobs.gc-sweep")
	endJob(nil)
	end(nil)

	if err := tr.Stop(t.Context()); err != nil {
		t.Fatalf("Stop OTLP tracer: %v", err)
	}
	if receivedRequests.Load() < 1 || receivedBytes.Load() == 0 {
		t.Fatalf("expected OTLP collector to receive spans, reqs=%d bytes=%d", receivedRequests.Load(), receivedBytes.Load())
	}
}

func TestDynamicSettingsProviderDisablesSpanGroup(t *testing.T) {
	tr := mustNew(t, Settings{SampleRatio: 1}, nil, nil, nil)
	providers := NewSettingsProviders()
	if err := providers.AddSettingsProvider(telemetry.SettingsProvider{
		ID: "test-obs",
		Load: func(context.Context) (telemetry.TraceRuntimeSettings, bool, error) {
			return telemetry.TraceRuntimeSettings{
				Enabled:           true,
				SampleRatio:       1,
				EnabledSpanGroups: []string{"http"},
			}, true, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	tr.SetSettingsProviders(providers)
	if !tr.dynamicAllowed(t.Context(), "http") {
		t.Fatal("expected http span group allowed")
	}
	if tr.dynamicAllowed(t.Context(), "storage") {
		t.Fatal("expected storage span group suppressed by dynamic policy")
	}
}

func TestDynamicSampleRatioHotReloadsWithoutRestart(t *testing.T) {
	var received atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	// Start with SampleRatio=0 (drop everything) on OTLP port auto-detect.
	tr := mustNew(t, Settings{
		Endpoint:    collector.URL + "/v1/traces",
		SampleRatio: 0,
	}, dedicatedClient(collector.Client().Transport), nil, nil)

	var ratio atomic.Uint64
	ratio.Store(0) // 0.0 initially
	providers := NewSettingsProviders()
	if err := providers.AddSettingsProvider(telemetry.SettingsProvider{
		ID: "hot-ratio",
		Load: func(context.Context) (telemetry.TraceRuntimeSettings, bool, error) {
			r := 0.0
			if ratio.Load() == 1 {
				r = 1.0
			}
			return telemetry.TraceRuntimeSettings{
				Enabled:           true,
				SampleRatio:       r,
				EnabledSpanGroups: []string{"http", "storage"},
			}, true, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	tr.SetSettingsProviders(providers)

	// At ratio=0.0, root span should not be sampled.
	ctx0, end0 := tr.Start(t.Context(), "http.server")
	end0(nil)
	if tr.dynSampler.Ratio() != 0.0 {
		t.Fatalf("expected sampler ratio 0.0, got %v", tr.dynSampler.Ratio())
	}
	_ = ctx0

	// Hot-reload ratio to 1.0 and invalidate cache timestamp.
	ratio.Store(1)
	tr.policyMu.Lock()
	tr.policy.loadedAt = tr.policy.loadedAt.Add(-10 * 1e9)
	tr.policyMu.Unlock()

	ctx1, end1 := tr.Start(t.Context(), "storage.mobility")
	end1(nil)
	if tr.dynSampler.Ratio() != 1.0 {
		t.Fatalf("expected hot-reloaded sampler ratio 1.0, got %v", tr.dynSampler.Ratio())
	}
	_ = ctx1
	if err := tr.Stop(t.Context()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if received.Load() < 1 {
		t.Fatalf("expected exported span after hot-reloading sampleRatio=1.0, got %d requests", received.Load())
	}
}

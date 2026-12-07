package metrics

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

func decodeScrape(t *testing.T, resp *http.Response) map[string]*dto.MetricFamily {
	t.Helper()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("scrape status %d", resp.StatusCode)
	}
	dec := expfmt.NewDecoder(resp.Body, expfmt.ResponseFormat(resp.Header))
	families := map[string]*dto.MetricFamily{}
	for {
		var f dto.MetricFamily
		err := dec.Decode(&f)
		if err == io.EOF {
			return families
		}
		if err != nil {
			t.Fatal(err)
		}
		families[f.GetName()] = &f
	}
}

func TestScraperSeparatesInstancesAndDecodesFamilies(t *testing.T) {
	first, second := New(), New()
	ctx := t.Context()
	first.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: "GET", Outcome: "ok", Duration: 125 * time.Millisecond})
	first.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: "GET", Outcome: "business_failure", Duration: 250 * time.Millisecond})
	first.Active(ctx, "http.server", 1)
	first.AddExport("dropped", 1800)
	second.Record(ctx, telemetry.Sample{Signal: "mail.delivery", Operation: "send", Outcome: "error", Duration: time.Second})
	s1, s2 := httptest.NewServer(first.Handler()), httptest.NewServer(second.Handler())
	defer s1.Close()
	defer s2.Close()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	fetch := func(endpoint string) map[string]*dto.MetricFamily {
		t.Helper()
		resp, err := client.Get(endpoint + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		return decodeScrape(t, resp)
	}
	a, b := fetch(s1.URL), fetch(s2.URL)
	if len(a) != 4 || len(b) != 2 {
		t.Fatalf("unexpected families for two private registries (%d,%d)", len(a), len(b))
	}
	counts := map[string]float64{}
	for _, m := range a["kanri_observations_total"].GetMetric() {
		for _, l := range m.Label {
			if l.GetName() == "outcome" {
				counts[l.GetValue()] = m.Counter.GetValue()
			}
		}
	}
	if len(counts) != 2 || counts["ok"] != 1 || counts["business_failure"] != 1 {
		t.Fatal("lost business outcome", counts)
	}
	h := a["kanri_operation_duration_seconds"].GetMetric()
	if len(h) != 1 || h[0].Histogram.GetSampleCount() != 2 || h[0].Histogram.GetSampleSum() != .375 {
		t.Fatal("duration histogram did not combine both outcomes")
	}
	if a["kanri_operations_in_flight"].Metric[0].Gauge.GetValue() != 1 || a["kanri_trace_export_spans_total"].Metric[0].Counter.GetValue() != 1800 {
		t.Fatal("gauge or batched span count changed")
	}
	if rows := b["kanri_observations_total"].GetMetric(); len(rows) != 1 || rows[0].Counter.GetValue() != 1 {
		t.Fatal("scraping one target returned another instance's counts")
	}
	first.Active(ctx, "http.server", -1)
	if fetch(s1.URL)["kanri_operations_in_flight"].Metric[0].Gauge.GetValue() != 0 {
		t.Fatal("in-flight operation failed to drain")
	}
	s1.Close()
	if resp, err := client.Get(s1.URL + "/metrics"); err == nil {
		resp.Body.Close()
		t.Fatal("stopped target remained reachable")
	}
	if len(fetch(s2.URL)) != 2 {
		t.Fatal("stopping one target affected the remaining target")
	}
}

func TestMetricsRejectUnboundedAndCrossSignalLabels(t *testing.T) {
	m := New()
	ctx := t.Context()
	m.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: "POST", Outcome: "completed"})
	m.Active(ctx, "database.checkout", 1)
	m.AddExport("ok", 2)
	for i := range 1000 {
		value := fmt.Sprintf("private-input-%d", i)
		m.Record(ctx, telemetry.Sample{Signal: value, Operation: "request", Outcome: "success"})
		m.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: value, Outcome: "ok"})
		m.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: "POST", Outcome: value})
		m.Active(ctx, value, 1)
		m.AddExport(value, 10)
	}
	m.Record(ctx, telemetry.Sample{Signal: "mail.delivery", Operation: "read", Outcome: "ok"})
	m.Record(ctx, telemetry.Sample{Signal: "http.client", Operation: "request", Outcome: "business_failure"})
	m.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: "POST", Outcome: "completed", Duration: -time.Nanosecond})
	m.Active(ctx, "database.checkout", 42)
	m.AddExport("ok", -1)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics?private-query=1", nil))
	if strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "go_goroutines") || strings.Contains(w.Body.String(), "process_cpu") {
		t.Fatal("private input or default collectors appeared")
	}
	got := decodeScrape(t, w.Result())
	if len(got) != 4 || len(got["kanri_observations_total"].GetMetric()) != 1 || got["kanri_observations_total"].Metric[0].Counter.GetValue() != 1 ||
		got["kanri_operations_in_flight"].Metric[0].Gauge.GetValue() != 1 || got["kanri_trace_export_spans_total"].Metric[0].Counter.GetValue() != 2 {
		t.Fatal("rejected samples changed series count or values")
	}
}

type blockedScrape struct {
	*httptest.ResponseRecorder
	started chan struct{}
	release chan struct{}
	first   sync.Once
}

func (w *blockedScrape) Write(p []byte) (int, error) {
	w.first.Do(func() { close(w.started); <-w.release })
	return w.ResponseRecorder.Write(p)
}

func (w *blockedScrape) WriteString(s string) (int, error) {
	w.first.Do(func() { close(w.started); <-w.release })
	return w.ResponseRecorder.WriteString(s)
}

func TestPrivateScrapesHaveBoundedConcurrency(t *testing.T) {
	m := New()
	m.Active(context.Background(), "http.server", 1)
	finish := make(chan struct{})
	var cleanup sync.Once
	unblock := func() { cleanup.Do(func() { close(finish) }) }
	defer unblock()
	var served sync.WaitGroup
	for range 2 {
		w := &blockedScrape{ResponseRecorder: httptest.NewRecorder(), started: make(chan struct{}), release: finish}
		served.Go(func() { m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil)) })
		select {
		case <-w.started:
		case <-time.After(3 * time.Second):
			t.Fatal("scrape did not start")
		}
	}
	third := httptest.NewRecorder()
	m.Handler().ServeHTTP(third, httptest.NewRequest("GET", "/metrics", nil))
	if third.Code != http.StatusServiceUnavailable {
		t.Fatalf("excess scrape received %d", third.Code)
	}
	unblock()
	served.Wait()
	next := httptest.NewRecorder()
	m.Handler().ServeHTTP(next, httptest.NewRequest("GET", "/metrics", nil))
	if next.Code != 200 {
		t.Fatalf("subsequent scrape received %d", next.Code)
	}
}

func BenchmarkInstanceMetrics(b *testing.B) {
	b.Run("empty-registry", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = New()
		}
	})
	b.Run("record-existing", func(b *testing.B) {
		m := New()
		sample := telemetry.Sample{Signal: "http.server", Operation: "GET", Outcome: "ok", Duration: time.Millisecond}
		m.Record(b.Context(), sample)
		b.ReportAllocs()
		for b.Loop() {
			m.Record(b.Context(), sample)
		}
	})
	b.Run("rejected-operation", func(b *testing.B) {
		m := New()
		sample := telemetry.Sample{Signal: "http.server", Operation: "uncatalogued", Outcome: "ok"}
		b.ReportAllocs()
		for b.Loop() {
			m.Record(b.Context(), sample)
		}
	})
}

// Exercise the complete vocabulary through the reader used by a scraper, including
// identifiers shared by different signals and options with no successful outcome.
func TestAllDeclaredMetricCombinations(t *testing.T) {
	m := New()
	for _, v := range []struct{ signal, operations, outcomes string }{
		{"http.server", "GET HEAD POST PUT PATCH DELETE OPTIONS CONNECT TRACE OTHER probe", "ok completed degraded business_failure client_error server_error timeout canceled panic write_error encode_error"},
		{"http.client", "request", "success error canceled timeout server_error client_error"},
		{"database.command", "startup probe read write other commit abort transaction.read transaction.write transaction.other", "ok error canceled timeout"},
		{"database.pool", "checkout", "ok error timeout closed"},
		{"mail.delivery", "send", "ok error canceled timeout"},
		{"dependency.gate", "image.sign video.upload video.index secret.read mail.deliver", "limited open timeout failed ok canceled"},
		{"admission.rate", "login register mail signing", "allowed would_rate rate would_concurrency concurrency canceled"},
		{"admission.origin", "login register mail signing credentials guarded", "trusted absent would_cross cross"},
		{"password.work", "hash compare", "ok mismatch error canceled timeout busy"},
		{"read.cache", "video.detail", "hit join load bypass unversioned shadow_equal shadow_different shadow_dropped superseded wait_canceled oversize"},
		{"storage.confirm", "admit", "enqueued joined direct"},
		{"storage.confirm", "settle", "ok error canceled timeout closed rejected"},
		{"input.work", "regexp dto stored_regex page query_pattern", "within over unknown"},
		{"audit.delivery", "persist", "confirmed queued capacity unconfirmed staged"},
		{"audit.replay", "replay", "confirmed error"},
		{"http.drain", "shutdown", "timeout"},
		{"readiness.compare", "check", "both_ready host_only dependencies_only neither_ready skipped_host_unready"},
		{"trace.export", "batch", "ok error dropped"},
	} {
		for _, op := range strings.Fields(v.operations) {
			if v.signal == "dependency.gate" {
				if err := m.RegisterDependency(op); err != nil {
					t.Fatal(err)
				}
			}
			if v.signal == "read.cache" {
				if err := m.RegisterReadCache(op); err != nil {
					t.Fatal(err)
				}
			}
			for _, out := range strings.Fields(v.outcomes) {
				m.Record(t.Context(), telemetry.Sample{Signal: v.signal, Operation: op, Outcome: out, Duration: 10 * time.Millisecond})
			}
		}
	}
	for _, signal := range []string{"http.server", "http.client", "database.checkout", "password.work", "storage.confirm"} {
		m.Active(t.Context(), signal, 1)
	}
	for _, out := range []string{"ok", "error", "dropped"} {
		m.AddExport(out, 1)
	}
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	families := decodeScrape(t, w.Result())
	for name, count := range map[string]int{"kanri_observations_total": 316, "kanri_operation_duration_seconds": 54, "kanri_operations_in_flight": 5, "kanri_trace_export_spans_total": 3} {
		if got := len(families[name].GetMetric()); got != count {
			t.Fatalf("%s exposed %d combinations; want %d", name, got, count)
		}
	}
}
func TestGateSelectorUsesOnlyRegisteredInstanceOperations(t *testing.T) {
	a, b := New(), New()
	if err := a.RegisterDependency("image.sign"); err != nil {
		t.Fatal(err)
	}
	if err := a.RegisterDependency("image.sign"); err == nil {
		t.Fatal("duplicate logical purpose")
	}
	if err := a.RegisterDependency("cloud.lookup"); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*Registry{a, b} {
		for _, name := range []string{"image.sign", "cloud.lookup", "private-sample"} {
			r.Record(t.Context(), telemetry.Sample{Signal: "dependency.gate", Operation: name, Outcome: "ok"})
		}
	}
	measure := func(r *Registry) string {
		w := httptest.NewRecorder()
		r.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		return w.Body.String()
	}
	first, second := measure(a), measure(b)
	if !strings.Contains(first, `operation="image.sign"`) || !strings.Contains(first, `operation="cloud.lookup"`) || strings.Contains(first, "private-sample") || strings.Contains(second, "dependency.gate") {
		t.Fatal("dependency labels escaped the selected exporter")
	}
}

func TestDiscardedBackingBytesHaveOneBoundedSeries(t *testing.T) {
	m := New()
	if err := m.RegisterReadCache("sample.cache"); err != nil {
		t.Fatal(err)
	}
	var counter telemetry.Counter = m
	for _, n := range []int64{64, 1024, 0, -1} {
		counter.Add(t.Context(), n, telemetry.Attr{Name: "read_cache_evicted_bytes", Value: "sample.cache"})
	}
	counter.Add(t.Context(), 1024, telemetry.Attr{Name: "read_cache_evicted_bytes", Value: "attacker-controlled"})
	counter.Add(t.Context(), 1024, telemetry.Attr{Name: "viewer", Value: "private"})
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	family := decodeScrape(t, w.Result())["kanri_read_cache_evicted_bytes_total"]
	rows := family.GetMetric()
	if len(rows) != 1 || rows[0].Counter.GetValue() != 1088 || rows[0].Label[0].GetValue() != "sample.cache" {
		t.Fatal(rows)
	}
}

func TestBackendSignalsKeepNeutralScrapeNames(t *testing.T) {
	m := New()
	for _, pair := range []struct{ signal, operation string }{{"database.command", "read"}, {"database.pool", "checkout"}, {"mail.delivery", "send"}} {
		m.Record(t.Context(), telemetry.Sample{Signal: pair.signal, Operation: pair.operation, Outcome: "ok"})
	}
	m.Active(t.Context(), "database.checkout", 1)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	scrape := w.Body.String()
	for _, signal := range []string{"database.command", "database.pool", "mail.delivery", "database.checkout"} {
		if !strings.Contains(scrape, `signal="`+signal+`"`) {
			t.Fatal("missing neutral signal", signal)
		}
	}
}

// Package metrics exposes bounded signals from one assembled instance.
package metrics

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type Registry struct {
	labelsMu         sync.RWMutex
	dependencyLabels map[string]struct{}
	readCaches       map[string]struct{}
	events           *prometheus.CounterVec
	retired          *prometheus.CounterVec
	latency          *prometheus.HistogramVec
	inflight         *prometheus.GaugeVec
	spans            *prometheus.CounterVec
	handler          http.Handler
}

// New creates no sockets or workers. Metric children appear only for observed combinations.
func New() *Registry {
	local := prometheus.NewRegistry()
	m := &Registry{
		dependencyLabels: make(map[string]struct{}),
		readCaches:       make(map[string]struct{}),
		events: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kanri_observations_total", Help: "Completed observations by signal, operation and outcome.",
		}, []string{"signal", "operation", "outcome"}),
		retired: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kanri_read_cache_evicted_bytes_total", Help: "Backing bytes discarded from a bounded read cache.",
		}, []string{"read_model"}),
		latency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "kanri_operation_duration_seconds", Help: "Elapsed time of completed operations.",
			Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 20, 30},
		}, []string{"signal", "operation"}),
		inflight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "kanri_operations_in_flight", Help: "Operations currently in progress.",
		}, []string{"signal"}),
		spans: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kanri_trace_export_spans_total", Help: "Spans by final export outcome.",
		}, []string{"outcome"}),
	}
	local.MustRegister(m.events, m.retired, m.latency, m.inflight, m.spans)
	m.handler = promhttp.HandlerFor(local, promhttp.HandlerOpts{DisableCompression: true, MaxRequestsInFlight: 2})
	return m
}

func (m *Registry) Handler() http.Handler { return m.handler }

func (m *Registry) Record(_ context.Context, s telemetry.Sample) {
	if s.Duration < 0 || !allowed(s) {
		return
	}
	if s.Signal == "dependency.gate" {
		m.labelsMu.RLock()
		_, known := m.dependencyLabels[s.Operation]
		m.labelsMu.RUnlock()
		if !known {
			return
		}
	}
	if s.Signal == "read.cache" {
		m.labelsMu.RLock()
		_, known := m.readCaches[s.Operation]
		m.labelsMu.RUnlock()
		if !known {
			return
		}
	}
	m.events.WithLabelValues(s.Signal, s.Operation, s.Outcome).Inc()
	m.latency.WithLabelValues(s.Signal, s.Operation).Observe(s.Duration.Seconds())
}

// Add implements the optional language-level counter facet. Only registered
// read caches may create a series; no caller-controlled label is exported.
func (m *Registry) Add(_ context.Context, n int64, attrs ...telemetry.Attr) {
	if n <= 0 || len(attrs) != 1 || attrs[0].Name != "read_cache_evicted_bytes" {
		return
	}
	name := attrs[0].Value
	m.labelsMu.RLock()
	_, known := m.readCaches[name]
	m.labelsMu.RUnlock()
	if !known {
		return
	}
	m.retired.WithLabelValues(name).Add(float64(n))
}

func (m *Registry) Active(_ context.Context, signal string, delta int64) {
	if delta != -1 && delta != 1 {
		return
	}
	switch signal {
	case "http.server", "http.client", "database.checkout", "password.work", "storage.confirm", "jobs.general", "jobs.media", "jobs.heavy":
		m.inflight.WithLabelValues(signal).Add(float64(delta))
	}
}

// AddExport counts spans, independently of the batch observation and its duration.
func (m *Registry) AddExport(outcome string, count int64) {
	if count > 0 && exportOutcome(outcome) {
		m.spans.WithLabelValues(outcome).Add(float64(count))
	}
}

func (m *Registry) RegisterDependency(purpose string) error {
	if !dependency.ValidName(purpose) {
		return errors.New("invalid dependency metric selector")
	}
	m.labelsMu.Lock()
	defer m.labelsMu.Unlock()
	if _, exists := m.dependencyLabels[purpose]; exists || len(m.dependencyLabels) >= dependency.MaxOperations {
		return errors.New("duplicate dependency metric selector or capacity exceeded")
	}
	m.dependencyLabels[purpose] = struct{}{}
	return nil
}

// RegisterReadCache binds one bounded read-model cache name for cache telemetry.
func (m *Registry) RegisterReadCache(name string) error {
	if !dependency.ValidName(name) {
		return errors.New("invalid read cache metric selector")
	}
	m.labelsMu.Lock()
	defer m.labelsMu.Unlock()
	if _, exists := m.readCaches[name]; exists {
		return nil
	}
	if len(m.readCaches) >= dependency.MaxOperations {
		return errors.New("read cache metric selector capacity exceeded")
	}
	m.readCaches[name] = struct{}{}
	return nil
}

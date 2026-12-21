package observability

import (
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type section map[string]string

func (s section) Lookup(key string) (string, bool) { v, ok := s[key]; return v, ok }

func TestOnlyDeclaredSafeObservationInputs(t *testing.T) {
	ok := section{"TELEMETRY_TRACE_ENDPOINT": "http://127.0.0.1:9411/api/v2/spans", "TELEMETRY_TRUSTED_PEERS": "192.0.2.3/24, ::1/128", "TELEMETRY_TRACE_ORIGINS": "https://example.org", "TELEMETRY_TRACE_SAMPLE_RATIO": "0"}
	value, err := Load(t.Context(), ok)
	if err != nil || value.SampleRatio != 0 || len(value.TrustedPeers) != 2 || value.TrustedPeers[0].String() != "192.0.2.0/24" || len(value.AllowedOrigins) != 1 {
		t.Fatal("valid observation config", err)
	}
	for _, test := range []struct{ field, value string }{
		{"TELEMETRY_TRACE_ENDPOINT", "http://example.org/api/v2/spans"},
		{"TELEMETRY_TRACE_ENDPOINT", "https://token@example.org/spans"},
		{"TELEMETRY_TRACE_ENDPOINT", "https://example.org/spans?source=secret"},
		{"TELEMETRY_TRACE_ENDPOINT", "https://example.org:99999/spans"},
		{"TELEMETRY_TRACE_SAMPLE_RATIO", "NaN"}, {"TELEMETRY_TRACE_SAMPLE_RATIO", "+Inf"},
		{"TELEMETRY_TRACE_SAMPLE_RATIO", "-0.1"}, {"TELEMETRY_TRACE_SAMPLE_RATIO", "1.01"},
		{"TELEMETRY_TRUSTED_PEERS", "192.0.2.0/24,invalid"},
		{"TELEMETRY_TRACE_ORIGINS", "https://example.org/private"},
	} {
		_, err := Load(t.Context(), section{test.field: test.value})
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != test.field {
			t.Errorf("invalid value for %s was not rejected at its owner", test.field)
		}
	}

	// Docker/K8s internal HTTP OTLP collector hostnames and localhost without path must be accepted.
	for _, validEP := range []string{
		"http://otel-collector:4318",
		"http://otel-collector:4318/v1/traces",
		"http://localhost:4318",
		"http://tempo.observability.svc.cluster.local:4318/v1/traces",
		"http://10.96.0.10:4318/v1/traces",
		"https://otlp.observability.example.org/v1/traces",
	} {
		if _, err := Load(t.Context(), section{"TELEMETRY_TRACE_ENDPOINT": validEP}); err != nil {
			t.Errorf("expected valid OTLP endpoint %q to be accepted, got err=%v", validEP, err)
		}
	}
}

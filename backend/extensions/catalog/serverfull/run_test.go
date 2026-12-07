package serverfull

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestCommandReportsOneSafeConfigurationFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SERVER_TLS_MODE", "proxy")
	t.Setenv("DATABASE_URI", "mongodb://127.0.0.1:1")
	t.Setenv("DATABASE_NAME", "unopened")
	for _, tc := range []struct{ field, owner string }{
		{"LOG_LEVEL", "system.telemetry.logger"},
		{"ACCOUNTS_PASSWORD_TIME", "domains.accounts.passwords"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			t.Setenv(tc.field, "secret-diagnostic-sentinel")
			assertSingleConfigurationFailure(t, tc.owner, tc.field)
		})
	}
}

func assertSingleConfigurationFailure(t *testing.T, owner, field string) {
	t.Helper()
	var output bytes.Buffer
	if err := RunWithDiagnostics(t.Context(), &output); err == nil {
		t.Fatal("invalid configuration started the site")
	}
	if bytes.Contains(output.Bytes(), []byte("secret-diagnostic-sentinel")) {
		t.Fatal("terminal event disclosed a configuration value")
	}
	decoder := json.NewDecoder(&output)
	var record map[string]any
	if err := decoder.Decode(&record); err != nil || record["msg"] != "server stopped" || record["phase"] != "assemble" || record["owner"] != owner || record["field"] != field {
		t.Fatal("missing safe location in terminal event", err)
	}
	if err := decoder.Decode(&record); err != io.EOF {
		t.Fatal("more than one terminal event", err)
	}
}

type unprintableFailure struct{}

func (unprintableFailure) Error() string { panic("terminal reporting formatted an opaque error") }

func TestTerminalReportDoesNotFormatExternalFailures(t *testing.T) {
	var output bytes.Buffer
	reportFailure(&output, "start", unprintableFailure{})
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil || record["phase"] != "start" || record["error"] != nil {
		t.Fatal("unsafe terminal report", err)
	}
}

func TestFullStartupUsesConfiguredPreparationWindow(t *testing.T) {
	c := Catalog()
	values := map[string]string{"SERVER_TLS_MODE": "proxy"}
	plan, err := assemble.Build(t.Context(), c, func(_ context.Context, keys []string) (map[string]string, error) {
		out := make(map[string]string, len(keys))
		for _, k := range keys {
			if v, ok := values[k]; ok {
				out[k] = v
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Base 15s site reserve + 25s multi-store registry InitBudget = 40s.
	if got := startupTimeout(plan); got != 40*time.Second {
		t.Errorf("serverfull startup window = %v, want 40s", got)
	}
	overflow := host.Plan{Units: []host.Unit{{ID: "huge", InitBudget: time.Duration(math.MaxInt64 - int64(time.Second))}}}
	if got := startupTimeout(overflow); got != time.Duration(math.MaxInt64) {
		t.Errorf("overflow startup window = %v, want MaxInt64", got)
	}
}

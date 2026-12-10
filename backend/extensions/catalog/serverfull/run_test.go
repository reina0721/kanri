package serverfull

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestSetupBannerUsesConfiguredEndpoints(t *testing.T) {
	coord, err := setup.NewSetupCoordinator(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printSetupBanner(&out, map[string]string{
		"SERVER_HOST": "0.0.0.0", "SERVER_PORT": "28443", "SERVER_TLS_MODE": "direct",
		"KANRI_CONSOLE_URL": "https://manage.example.org/setup",
	}, coord)
	if !bytes.Contains(out.Bytes(), []byte("https://0.0.0.0:28443")) ||
		!bytes.Contains(out.Bytes(), []byte("https://manage.example.org/setup")) ||
		bytes.Contains(out.Bytes(), []byte("skips Setup Token")) {
		t.Fatal("incorrect setup endpoints or token instructions")
	}
}

func TestCommandReportsOneSafeConfigurationFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SERVER_TLS_MODE", "proxy")
	t.Setenv("DATABASE_URI", "mongodb://127.0.0.1:1")
	t.Setenv("DATABASE_NAME", "unopened")
	for _, tc := range []struct{ field, owner string }{
		{"LOG_LEVEL", "system.telemetry.logger"},
		{"ACCOUNTS_PASSWORD_TIME", "domains.accounts.passwords"},
		{"KANRI_STARTUP_BUDGET", "system.bootstrap.coordinator"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			t.Setenv(tc.field, "secret-diagnostic-sentinel")
			assertSingleConfigurationFailure(t, tc.owner, tc.field)
		})
	}
}

func TestStagedStopPreservesDeploymentCleanupDeadline(t *testing.T) {
	for _, grace := range []time.Duration{time.Second, time.Minute} {
		var seen time.Time
		unit := host.Unit{ID: "candidate", Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
			return resources.Defer("candidate", func(ctx context.Context) error {
				seen, _ = ctx.Deadline()
				return nil
			})
		}}
		app, err := host.New(host.Plan{Units: []host.Unit{unit}}, activationHostOptions(setup.TimeoutPolicy{CleanupGrace: grace}))
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		cleanup, cancel := setup.CleanupContext(t.Context(), grace)
		expected, _ := cleanup.Deadline()
		err = app.Stop(cleanup)
		cancel()
		if err != nil || !seen.Equal(expected) {
			t.Fatalf("cleanup grace %v, observed %v, expected %v, err %v", grace, seen, expected, err)
		}
	}
}

func TestInternalBootstrapInheritsActivationDeadline(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := r.Context().Deadline()
		if !ok || !got.Equal(deadline) || !transport.UsesRequestBudget(r.Context()) {
			t.Fatal("bootstrap lost the setup deadline")
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":{"code":"accounts.already_bootstrapped"}}`)
	})
	res, err := bootstrapInitialAdmin(ctx, handler, setup.AdminInitInput{})
	if err != nil || !res.AlreadyBootstrapped || res.AdminCreated {
		t.Fatalf("retry result = %#v, %v", res, err)
	}
}

func TestActivationFailureKeepsStageAndContextCause(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Minute))
	defer cancel()
	var output bytes.Buffer
	err := activationFailure(ctx, &output, "bootstrap", errors.New("private connection details"))
	var failure *setup.ActivationError
	if !errors.As(err, &failure) || failure.Stage != "bootstrap" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("missing timeout cause: %v", err)
	}
	if !bytes.Contains(output.Bytes(), []byte("deadline exceeded")) || bytes.Contains(output.Bytes(), []byte("private")) {
		t.Fatalf("unexpected activation diagnostic: %s", output.Bytes())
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

func TestColdStartupUsesDotenvAndProcessOverride(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SERVER_TLS_MODE", "proxy")
	t.Setenv("DATABASE_MODE", "embedded")
	const key = "KANRI_STARTUP_BUDGET"
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env", []byte(key+"=invalid-dotenv-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertSingleConfigurationFailure(t, "system.bootstrap.coordinator", key)
	t.Setenv(key, "1ns")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := RunWithDiagnostics(ctx, io.Discard); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("cold startup did not stop at its configured deadline: %v", err)
	}
}

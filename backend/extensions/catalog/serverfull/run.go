package serverfull

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
)

var setupModeUnits = []string{
	"domains.probes.http",
	"domains.setup.http",
	"integrations.cachestore.driver-memory",
	"integrations.cachestore.driver-remote",
	"integrations.datastoredoc.driver",
	"integrations.datastoreembedded.driver",
	"integrations.datastoresql.driver",
	"integrations.objectstorage.driver-local",
	"integrations.objectstorage.driver-s3",
	"integrations.pubsub.driver-memory",
	"integrations.pubsub.driver-remote",
	"integrations.pubsub.driver-stream",
	"platform.webpolicy",
	"platform.webpolicy.admission",
	"platform.webpolicy.json",
	"system.bootstrap.coordinator",
	"system.config.setup-store",
	"system.config.source",
	"system.config.topology-store",
	"system.dependency.channels",
	"system.http.accept",
	"system.observability.runtime",
	"system.outboundhttp.client",
	"system.primitives.clock",
	"system.primitives.random",
	"system.storage.drivers",
	"system.telemetry.logger",
}

// Run starts the full profile, waits for cancellation or a host fault, then drains it.
func Run(ctx context.Context) error {
	return RunWithDiagnostics(ctx, nil)
}

// RunWithDiagnostics boots into Running Mode when database configuration is present
// (via environment, .env, or persisted <dataDir>/config.json), or enters Setup Mode
// with zero-restart atomic hot-switch into Running Mode once initial setup completes.
// Any static catalog assembly defect fails immediately with a single diagnostic record.
func RunWithDiagnostics(ctx context.Context, diagnostics io.Writer) (err error) {
	phase := "assemble"
	defer func() {
		if err != nil && diagnostics != nil {
			reportFailure(diagnostics, phase, err)
		}
	}()

	catalog := Catalog()
	if len(catalog.Diagnostics) > 0 {
		_, err = assemble.Build(ctx, catalog, nil)
		return err
	}
	if _, err = assemble.Resolve(catalog.Profile, catalog.Manifests); err != nil {
		return err
	}

	// Probe whether database configuration is already supplied via env / .env / config.json.
	probeSource := catalog.Source
	if probeSource == nil && catalog.NewBindings != nil {
		var tmp assemble.Catalog
		tmp.Bindings = map[string]assemble.Register{}
		tmp.Loaders = map[string]func(context.Context) (assemble.Register, error){}
		tmp.SectionLoaders = map[string]assemble.SectionLoader{}
		catalog.NewBindings(&tmp)
		probeSource = tmp.Source
	}
	if probeSource != nil {
		probeKeys := []string{
			"KANRI_TOPOLOGY_CONFIGURED",
			"DATABASE_URI",
			"DATABASE_MODE",
			"KANRI_SETUP_REQUIRE_TOKEN",
			"SERVER_HOST",
			"SERVER_PORT",
			"KANRI_CONSOLE_URL",
		}
		values, probeErr := probeSource(ctx, probeKeys)
		configured := strings.EqualFold(strings.TrimSpace(values["KANRI_TOPOLOGY_CONFIGURED"]), "true") ||
			strings.TrimSpace(values["DATABASE_URI"]) != "" ||
			strings.TrimSpace(values["DATABASE_MODE"]) != ""
		if probeErr == nil && !configured {
			return runTwoPhase(ctx, catalog, values, diagnostics, &phase)
		}
	}

	plan, err := assemble.Build(ctx, catalog, nil)
	if err != nil {
		return err
	}
	phase = "host"
	application, err := host.New(plan, host.Options{})
	if err != nil {
		return err
	}
	phase = "start"
	startup, finishStartup := context.WithTimeout(ctx, startupTimeout(plan))
	err = application.Start(startup)
	finishStartup()
	if err != nil {
		return err
	}
	cause := application.Wait(ctx)
	phase = "stop"
	if cause != nil {
		phase = "run"
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	return errors.Join(cause, application.Stop(shutdown))
}

func runTwoPhase(ctx context.Context, fullCatalog assemble.Catalog, initialValues map[string]string, diagnostics io.Writer, phase *string) error {
	requireToken, _ := strconv.ParseBool(strings.TrimSpace(initialValues["KANRI_SETUP_REQUIRE_TOKEN"]))
	coord, err := setup.NewSetupCoordinator(ctx, requireToken)
	if err != nil {
		return err
	}

	activatedCh := make(chan *host.App, 1)
	var activateMu sync.Mutex
	var activated bool

	coord.SetApplyFunc(func(reqCtx context.Context, _ setup.ConfigDocument, admin setup.AdminInitInput) (setup.ApplyResult, error) {
		activateMu.Lock()
		defer activateMu.Unlock()
		if activated {
			return setup.ApplyResult{}, errors.New("instance already activated")
		}

		// Re-build full catalog using fresh config (including newly written config.json)
		// with a Running Mode coordinator sharing the existing Switchboard.
		runningCoord := setup.NewRunningCoordinatorWithSwitchboard(coord.Switchboard())
		runningPlan, buildErr := assemble.BuildWithCoordinator(reqCtx, fullCatalog, nil, runningCoord)
		if buildErr != nil {
			if diagnostics != nil {
				_, _ = fmt.Fprintf(diagnostics, "setup activation build failed: %v\n", buildErr)
			}
			return setup.ApplyResult{}, buildErr
		}
		runningApp, hostErr := host.New(runningPlan, host.Options{})
		if hostErr != nil {
			if diagnostics != nil {
				_, _ = fmt.Fprintf(diagnostics, "setup activation host failed: %v\n", hostErr)
			}
			return setup.ApplyResult{}, hostErr
		}
		startCtx, cancelStart := context.WithTimeout(reqCtx, startupTimeout(runningPlan))
		startErr := runningApp.Start(startCtx)
		cancelStart()
		if startErr != nil {
			if diagnostics != nil {
				_, _ = fmt.Fprintf(diagnostics, "setup activation start failed: %v\n", startErr)
			}
			coord.Switchboard().AbortStage()
			stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
			_ = runningApp.Stop(stopCtx) // best-effort rollback stop; primary startErr is returned
			cancelStop()
			return setup.ApplyResult{}, startErr
		}

		staged := coord.Switchboard().StagedHandler()
		if staged == nil {
			coord.Switchboard().AbortStage()
			stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
			_ = runningApp.Stop(stopCtx) // best-effort rollback stop; primary staging error is returned
			cancelStop()
			return setup.ApplyResult{}, errors.New("running HTTP handler was not staged")
		}

		// Bootstrap initial super_admin in-process against the newly started Running Mode handler.
		bootRes, bootErr := bootstrapInitialAdmin(reqCtx, staged, admin)
		if bootErr != nil {
			if diagnostics != nil {
				_, _ = fmt.Fprintf(diagnostics, "setup activation bootstrap failed: %v\n", bootErr)
			}
			coord.Switchboard().AbortStage()
			stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
			_ = runningApp.Stop(stopCtx) // best-effort rollback stop; primary bootErr is returned
			cancelStop()
			return setup.ApplyResult{}, bootErr
		}

		// Atomically switch live HTTP traffic from Setup Mode -> Running Mode.
		if commitErr := coord.Switchboard().Commit(); commitErr != nil {
			stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
			_ = runningApp.Stop(stopCtx) // best-effort rollback stop; primary commitErr is returned
			cancelStop()
			return setup.ApplyResult{}, commitErr
		}
		coord.MarkRunning()
		activated = true
		activatedCh <- runningApp
		return bootRes, nil
	})

	setupCatalog := assemble.SetupSubset(fullCatalog, setupModeUnits)
	setupPlan, err := assemble.BuildWithCoordinator(ctx, setupCatalog, nil, coord)
	if err != nil {
		return err
	}
	*phase = "host"
	setupApp, err := host.New(setupPlan, host.Options{})
	if err != nil {
		return err
	}
	*phase = "start"
	startup, finishStartup := context.WithTimeout(ctx, startupTimeout(setupPlan))
	err = setupApp.Start(startup)
	finishStartup()
	if err != nil {
		return err
	}

	printSetupBanner(diagnostics, initialValues, coord)

	// Wait until either Setup Mode hot-switches to Running Mode OR the process stops.
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- setupApp.Wait(ctx)
	}()

	select {
	case runningApp := <-activatedCh:
		// Setup Mode succeeded and transferred listener ownership; stop temporary Setup Mode units.
		stopSetupCtx, cancelSetupStop := context.WithTimeout(context.Background(), 10*time.Second)
		_ = setupApp.Stop(stopSetupCtx) // temporary setup sub-host already handed off listener ownership
		cancelSetupStop()
		<-waitDone

		cause := runningApp.Wait(ctx)
		*phase = "stop"
		if cause != nil {
			*phase = "run"
		}
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		defer cancel()
		return errors.Join(cause, runningApp.Stop(shutdown))

	case cause := <-waitDone:
		*phase = "stop"
		if cause != nil {
			*phase = "run"
		}
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		return errors.Join(cause, setupApp.Stop(shutdown))
	}
}

func printSetupBanner(w io.Writer, values map[string]string, coord *setup.Coordinator) {
	if w == nil {
		return
	}
	hostAddr := strings.TrimSpace(values["SERVER_HOST"])
	if hostAddr == "" {
		hostAddr = "127.0.0.1"
	}
	port := strings.TrimSpace(values["SERVER_PORT"])
	if port == "" {
		port = "30000"
	}
	consoleURL := strings.TrimSpace(values["KANRI_CONSOLE_URL"])
	if consoleURL == "" {
		consoleURL = "http://localhost:5174/setup"
	}
	_, _ = fmt.Fprintf(w,
		"\n=================================================================\n"+
			"  Kanri started in SETUP MODE (not yet configured)\n"+
			"  Backend API : http://%s:%s\n"+
			"  Setup Wizard: %s\n"+
			"  Local 127.0.0.1 access skips Setup Token automatically.\n"+
			"  Remote / proxied Setup Token: %s\n"+
			"=================================================================\n\n",
		hostAddr, port, consoleURL, coord.SetupToken(),
	)
}

type inProcessRecorder struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func newInProcessRecorder() *inProcessRecorder {
	return &inProcessRecorder{header: make(http.Header), code: http.StatusOK}
}

func (r *inProcessRecorder) Header() http.Header         { return r.header }
func (r *inProcessRecorder) WriteHeader(statusCode int)  { r.code = statusCode }
func (r *inProcessRecorder) Write(p []byte) (int, error) { return r.body.Write(p) }

func bootstrapInitialAdmin(ctx context.Context, runningHandler http.Handler, admin setup.AdminInitInput) (setup.ApplyResult, error) {
	payload := map[string]string{
		"email":    admin.Email,
		"username": admin.Username,
		"password": admin.Password,
		"nickname": admin.Nickname,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return setup.ApplyResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1/api/v1/auth/bootstrap", bytes.NewReader(raw))
	if err != nil {
		return setup.ApplyResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if admin.UserAgent != "" {
		req.Header.Set("User-Agent", admin.UserAgent)
	}
	if admin.Origin != "" {
		req.Header.Set("Origin", admin.Origin)
	}
	req.RemoteAddr = admin.RemoteAddr
	if req.RemoteAddr == "" {
		req.RemoteAddr = "127.0.0.1:0"
	}

	rec := newInProcessRecorder()
	runningHandler.ServeHTTP(rec, req)

	if rec.code == http.StatusCreated || rec.code == http.StatusOK {
		var envelope struct {
			Data struct {
				AccountID string `json:"accountId"`
				UID       int64  `json:"uid"`
				SessionID string `json:"sessionId"`
				ExpiresAt string `json:"expiresAt"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.body.Bytes(), &envelope)
		return setup.ApplyResult{
			Applied:             true,
			AdminCreated:        true,
			AlreadyBootstrapped: false,
			AccountID:           envelope.Data.AccountID,
			UID:                 envelope.Data.UID,
			SessionID:           envelope.Data.SessionID,
			ExpiresAt:           envelope.Data.ExpiresAt,
			SetCookies:          rec.header.Values("Set-Cookie"),
		}, nil
	}

	if rec.code == http.StatusConflict {
		var errEnv struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(rec.body.Bytes(), &errEnv) == nil && errEnv.Error.Code == "accounts.already_bootstrapped" {
			return setup.ApplyResult{
				Applied:             true,
				AdminCreated:        false,
				AlreadyBootstrapped: true,
			}, nil
		}
	}

	return setup.ApplyResult{}, fmt.Errorf("initial administrator bootstrap failed with status %d", rec.code)
}

func reportFailure(w io.Writer, phase string, err error) {
	attrs := []slog.Attr{slog.String("profile", "serverfull"), slog.String("phase", phase)}
	if ids := assemble.MissingSelectedUnits(err); len(ids) > 0 {
		attrs = append(attrs, slog.Any("missing_units", ids))
	}
	if owner, field, ok := assemble.ConfigurationLocation(err); ok {
		attrs = append(attrs, slog.String("owner", owner))
		if field != "" {
			attrs = append(attrs, slog.String("field", field))
		}
	}
	logger := slog.New(slog.NewJSONHandler(w, nil))
	logger.LogAttrs(context.Background(), slog.LevelError, "server stopped", attrs...)
}

// The full site reserves fifteen seconds for setup outside the owners' budgets.
func startupTimeout(plan host.Plan) time.Duration {
	total := 15 * time.Second
	for _, unit := range plan.Units {
		if unit.InitBudget > math.MaxInt64-total {
			return math.MaxInt64
		}
		total += max(0, unit.InitBudget)
	}
	return total
}

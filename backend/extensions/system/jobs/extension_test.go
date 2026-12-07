package jobs_test

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	jobsport "github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/jobs"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

type fakeUnitSink struct {
	units []host.Unit
}

func (s *fakeUnitSink) Add(u host.Unit) error {
	s.units = append(s.units, u)
	return nil
}

type fakeSetupSink struct {
	setups []dbconn.Preparation
}

func (s *fakeSetupSink) AddSetup(p dbconn.Preparation) error {
	s.setups = append(s.setups, p)
	return nil
}

type dummyConn struct{ dbconn.Connection }

func TestManifestResolvesGeneralAndMediaProfiles(t *testing.T) {
	var jobsManifest spi.Manifest
	if err := manifestfile.Read("extension.json", &jobsManifest); err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	if jobsManifest.Format != spi.NamedFormat || jobsManifest.ID != "system.jobs" || len(jobsManifest.Units) != 5 {
		t.Fatalf("unexpected manifest header: format=%d id=%q units=%d", jobsManifest.Format, jobsManifest.ID, len(jobsManifest.Units))
	}

	// Stub database provider manifest to verify assemble.Resolve graph resolution.
	dbManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "system.database",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "system.database.pool",
			Register: "RegisterPool",
			Provides: []spi.Capability{{Name: "database.connection", Version: spi.Version{Major: 1}, From: "conn"}},
			Accepts: []spi.Contribution{{
				Slot:              "database.setup",
				Major:             1,
				Factory:           "NewSetups",
				Method:            "AddSetup",
				Identity:          "Identity",
				AfterContributors: true,
				To:                "in.Setups",
			}},
		}},
	}

	generalProfile := spi.Profile{
		Format: spi.Format,
		ID:     "general-check",
		Selected: []string{
			"system.database.pool",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.general-worker",
		},
	}
	if _, err := assemble.Resolve(generalProfile, []spi.Manifest{dbManifest, jobsManifest}); err != nil {
		t.Fatalf("resolve general profile: %v", err)
	}

	mediaProfile := spi.Profile{
		Format: spi.Format,
		ID:     "media-check",
		Selected: []string{
			"system.database.pool",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.media-worker",
		},
	}
	if _, err := assemble.Resolve(mediaProfile, []spi.Manifest{dbManifest, jobsManifest}); err != nil {
		t.Fatalf("resolve media profile: %v", err)
	}

	heavyContrib := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "platform.batch",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "platform.batch.worker",
			Register: "BindBatch",
			Contributes: []spi.Contribution{
				{Slot: "jobs.heavy-handlers", Major: 1, IDs: []string{"batch.export"}, To: "in.Handlers"},
				{Slot: "jobs.heavy-schedules", Major: 1, IDs: []string{"batch.nightly"}, To: "in.Schedules"},
			},
		}},
	}

	asyncWorkerProfile := spi.Profile{
		Format: spi.Format,
		ID:     "asyncworker-check",
		Selected: []string{
			"system.database.pool",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.heavy-worker",
			"platform.batch.worker",
		},
	}
	if _, err := assemble.Resolve(asyncWorkerProfile, []spi.Manifest{dbManifest, jobsManifest, heavyContrib}); err != nil {
		t.Fatalf("resolve standalone heavy-worker profile: %v", err)
	}

	combinedProfile := spi.Profile{
		Format: spi.Format,
		ID:     "combined-check",
		Selected: []string{
			"system.database.pool",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.general-worker",
			"system.jobs.heavy-worker",
			"platform.batch.worker",
		},
	}
	if _, err := assemble.Resolve(combinedProfile, []spi.Manifest{dbManifest, jobsManifest, heavyContrib}); err != nil {
		t.Fatalf("resolve combined general + heavy profile: %v", err)
	}
}

func TestBindingsRegisterCleanlyWithoutIO(t *testing.T) {
	setupSink := &fakeSetupSink{}
	if err := jobs.RegisterSetup(jobs.SetupInputs{Setups: setupSink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(setupSink.setups) != 1 || setupSink.setups[0].ID != "jobs" {
		t.Fatalf("unexpected setups: %+v", setupSink.setups)
	}

	if _, err := jobs.BindEnqueuer(jobs.EnqueuerInputs{}); err == nil {
		t.Fatal("expected BindEnqueuer without connection to fail")
	}
	enq, err := jobs.BindEnqueuer(jobs.EnqueuerInputs{Connection: dummyConn{}})
	if err != nil || enq == nil {
		t.Fatalf("BindEnqueuer: (%v, %v)", enq, err)
	}
	var _ jobsport.Enqueuer = enq

	genSettings, err := jobs.LoadGeneralSettings(t.Context(), config.Values{})
	if err != nil {
		t.Fatal(err)
	}
	genUnits := &fakeUnitSink{}
	if err := jobs.BindGeneralWorker(jobs.GeneralWorkerInputs{
		Units:      genUnits,
		Settings:   genSettings,
		Connection: dummyConn{},
		Handlers:   jobs.NewHandlers(),
		Schedules:  jobs.NewSchedules(),
	}); err != nil {
		t.Fatalf("BindGeneralWorker: %v", err)
	}
	if len(genUnits.units) != 1 || genUnits.units[0].ID != "system.jobs.general-worker" {
		t.Fatalf("unexpected general units: %+v", genUnits.units)
	}

	mediaSettings, err := jobs.LoadMediaSettings(t.Context(), config.Values{})
	if err != nil {
		t.Fatal(err)
	}
	mediaUnits := &fakeUnitSink{}
	if err := jobs.BindMediaWorker(jobs.MediaWorkerInputs{
		Units:      mediaUnits,
		Settings:   mediaSettings,
		Connection: dummyConn{},
		Handlers:   jobs.NewHandlers(),
	}); err != nil {
		t.Fatalf("BindMediaWorker: %v", err)
	}
	if len(mediaUnits.units) != 1 || mediaUnits.units[0].ID != "system.jobs.media-worker" {
		t.Fatalf("unexpected media units: %+v", mediaUnits.units)
	}

	heavySettings, err := jobs.LoadHeavySettings(t.Context(), config.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if !heavySettings.Enabled || heavySettings.Concurrency != 2 {
		t.Fatalf("unexpected default heavy settings: %+v", heavySettings)
	}
	heavyUnits := &fakeUnitSink{}
	if err := jobs.BindHeavyWorker(jobs.HeavyWorkerInputs{
		Units:      heavyUnits,
		Settings:   heavySettings,
		Connection: dummyConn{},
		Handlers:   jobs.NewHandlers(),
		Schedules:  jobs.NewSchedules(),
	}); err != nil {
		t.Fatalf("BindHeavyWorker: %v", err)
	}
	if len(heavyUnits.units) != 1 || heavyUnits.units[0].ID != "system.jobs.heavy-worker" {
		t.Fatalf("unexpected heavy units: %+v", heavyUnits.units)
	}
}

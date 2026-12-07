package jobs_test

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	jobsport "github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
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

type fakeDescriptorSink struct {
	descs []storage.DomainDescriptor
}

func (s *fakeDescriptorSink) AddDescriptor(d storage.DomainDescriptor) error {
	s.descs = append(s.descs, d)
	return nil
}

func TestManifestResolvesGeneralAndMediaProfiles(t *testing.T) {
	var jobsManifest spi.Manifest
	if err := manifestfile.Read("extension.json", &jobsManifest); err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	if jobsManifest.Format != spi.NamedFormat || jobsManifest.ID != "system.jobs" || len(jobsManifest.Units) != 5 {
		t.Fatalf("unexpected manifest header: format=%d id=%q units=%d", jobsManifest.Format, jobsManifest.ID, len(jobsManifest.Units))
	}

	storageManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "system.storage",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "system.storage.registry",
			Register: "Register",
			Provides: []spi.Capability{{Name: "datastore.router", Version: spi.Version{Major: 1}, From: "router"}},
			Accepts: []spi.Contribution{{
				Slot:              "storage.descriptors",
				Major:             1,
				Factory:           "NewDescriptors",
				Method:            "AddDescriptor",
				Identity:          "Identity",
				AfterContributors: true,
				To:                "in.Descriptors",
			}},
		}},
	}

	generalProfile := spi.Profile{
		Format: spi.Format,
		ID:     "general-check",
		Selected: []string{
			"system.storage.registry",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.general-worker",
		},
	}
	if _, err := assemble.Resolve(generalProfile, []spi.Manifest{storageManifest, jobsManifest}); err != nil {
		t.Fatalf("resolve general profile: %v", err)
	}

	mediaProfile := spi.Profile{
		Format: spi.Format,
		ID:     "media-check",
		Selected: []string{
			"system.storage.registry",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.media-worker",
		},
	}
	if _, err := assemble.Resolve(mediaProfile, []spi.Manifest{storageManifest, jobsManifest}); err != nil {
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
			"system.storage.registry",
			"system.jobs.setup",
			"system.jobs.enqueuer",
			"system.jobs.heavy-worker",
			"platform.batch.worker",
		},
	}
	if _, err := assemble.Resolve(asyncWorkerProfile, []spi.Manifest{storageManifest, jobsManifest, heavyContrib}); err != nil {
		t.Fatalf("resolve standalone heavy-worker profile: %v", err)
	}
}

func TestBindingsRegisterCleanlyWithoutIO(t *testing.T) {
	descSink := &fakeDescriptorSink{}
	if err := jobs.RegisterSetup(jobs.SetupInputs{Descriptors: descSink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(descSink.descs) != 1 || descSink.descs[0].OwnerID != "system.jobs" || descSink.descs[0].DefaultRole != storage.RoleJobs {
		t.Fatalf("unexpected descriptors: %+v", descSink.descs)
	}

	if _, err := jobs.BindEnqueuer(jobs.EnqueuerInputs{}); err == nil {
		t.Fatal("expected BindEnqueuer without router to fail")
	}
	router := memstore.NewRouter(memstore.New("jobs-mem"), nil)
	enq, err := jobs.BindEnqueuer(jobs.EnqueuerInputs{Router: router})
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
		Units:     genUnits,
		Settings:  genSettings,
		Router:    router,
		Handlers:  jobs.NewHandlers(),
		Schedules: jobs.NewSchedules(),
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
		Units:    mediaUnits,
		Settings: mediaSettings,
		Router:   router,
		Handlers: jobs.NewHandlers(),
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
	heavyUnits := &fakeUnitSink{}
	if err := jobs.BindHeavyWorker(jobs.HeavyWorkerInputs{
		Units:     heavyUnits,
		Settings:  heavySettings,
		Router:    router,
		Handlers:  jobs.NewHandlers(),
		Schedules: jobs.NewSchedules(),
	}); err != nil {
		t.Fatalf("BindHeavyWorker: %v", err)
	}
	if len(heavyUnits.units) != 1 || heavyUnits.units[0].ID != "system.jobs.heavy-worker" {
		t.Fatalf("unexpected heavy units: %+v", heavyUnits.units)
	}
}

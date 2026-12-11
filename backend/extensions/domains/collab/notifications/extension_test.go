package notifications

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type stubDescriptors struct {
	list []storage.DomainDescriptor
}

func (s *stubDescriptors) AddDescriptor(d storage.DomainDescriptor) error {
	s.list = append(s.list, d)
	return nil
}

type stubSchemas struct {
	list []runtimecfg.SchemaSpec
}

func (s *stubSchemas) AddSchema(spec runtimecfg.SchemaSpec) error {
	s.list = append(s.list, spec)
	return nil
}

type stubPushProviders struct {
	list []push.SettingsProvider
}

func (s *stubPushProviders) AddSettingsProvider(p push.SettingsProvider) error {
	s.list = append(s.list, p)
	return nil
}

type stubRuntimeReader struct {
	docs map[string][]byte
}

func (r stubRuntimeReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	raw, ok := r.docs[ns]
	return raw, 1, ok, nil
}

type stubHandlers struct {
	list []jobs.HandlerSpec
}

func (h *stubHandlers) AddHandler(spec jobs.HandlerSpec) error {
	h.list = append(h.list, spec)
	return nil
}

type stubSchedules struct {
	list []jobs.ScheduleSpec
}

func (s *stubSchedules) AddSchedule(spec jobs.ScheduleSpec) error {
	s.list = append(s.list, spec)
	return nil
}

type stubRotators struct {
	list []secrets.EnvelopeRotator
}

func (r *stubRotators) AddRotator(rot secrets.EnvelopeRotator) error {
	r.list = append(r.list, rot)
	return nil
}

func TestExtensionWiringSchemasPushBridgeAndWorker(t *testing.T) {
	ctx := t.Context()

	// 1. Setup descriptor registers all 5 collections.
	descs := &stubDescriptors{}
	if err := RegisterSetup(SetupInputs{Descriptors: descs}); err != nil {
		t.Fatal(err)
	}
	if len(descs.list) != 1 || len(descs.list[0].Collections) != 5 {
		t.Fatalf("expected 5 collections in descriptor, got %+v", descs.list)
	}

	// 2. Schema registration covers new notifications & push.delivery fields.
	schemas := &stubSchemas{}
	if err := RegisterSchema(SchemaInputs{Schemas: schemas}); err != nil {
		t.Fatal(err)
	}
	if len(schemas.list) != 2 {
		t.Fatalf("expected 2 schemas, got %d", len(schemas.list))
	}

	// 3. Push bridge forwards FCM, APNs, VAPID, mobile gateway, and CIDRs.
	pushJSON, _ := json.Marshal(map[string]any{
		"vapidPublicKey":        "pub",
		"vapidPrivateKey":       "priv",
		"vapidSubject":          "mailto:a@b.c",
		"mobileGatewayUrl":      "https://gw.example/",
		"mobileGatewayToken":    "tok",
		"fcmProjectId":          "fcm-proj",
		"fcmServiceAccountJson": `{"client_email":"a@b"}`,
		"apnsKeyId":             "K1",
		"apnsTeamId":            "T1",
		"apnsBundleId":          "app.kanri",
		"apnsAuthKeyP8":         "p8-key",
		"apnsProduction":        true,
		"allowedInternalCidrs":  "10.0.0.0/8, 192.168.0.0/16",
	})
	notifJSON, _ := json.Marshal(map[string]any{
		"digestIntervalMinutes": 30,
	})
	reader := stubRuntimeReader{docs: map[string][]byte{
		"push.delivery": pushJSON,
		"notifications": notifJSON,
	}}
	providers := &stubPushProviders{}
	if err := RegisterPushBridge(PushBridgeInputs{RuntimeCfg: reader, Providers: providers}); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := providers.list[0].Load(ctx)
	if err != nil || !ok {
		t.Fatalf("push bridge load: ok=%v err=%v", ok, err)
	}
	if loaded.FCMProjectID != "fcm-proj" || loaded.APNsKeyID != "K1" || !loaded.APNsProduction || len(loaded.AllowedInternalCIDRs) != 2 {
		t.Fatalf("push bridge did not forward all settings: %+v", loaded)
	}

	// 4. BindStore + RegisterWorker registers all 5 handlers & 2 schedules.
	router := memstore.NewRouter(memstore.New("ext-test"), nil)
	out, err := BindStore(StoreInputs{
		Router:     router,
		RuntimeCfg: reader,
	})
	if err != nil {
		t.Fatal(err)
	}
	handlers := &stubHandlers{}
	schedules := &stubSchedules{}
	if err := RegisterWorker(WorkerInputs{
		Store:      out.Store,
		RuntimeCfg: reader,
		Handlers:   handlers,
		Schedules:  schedules,
	}); err != nil {
		t.Fatal(err)
	}
	if len(handlers.list) != 5 {
		t.Fatalf("expected 5 job handlers, got %d", len(handlers.list))
	}
	if len(schedules.list) != 2 {
		t.Fatalf("expected 2 schedules, got %d", len(schedules.list))
	}
	if got := schedules.list[1].IntervalProvider(ctx); got != 30*time.Minute {
		t.Fatalf("digest schedule interval = %v, want 30m", got)
	}
}

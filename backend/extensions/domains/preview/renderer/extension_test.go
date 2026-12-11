package renderer

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/locales"
)

type schemaCollector struct {
	specs []runtimecfg.SchemaSpec
}

func (c *schemaCollector) AddSchema(s runtimecfg.SchemaSpec) error {
	c.specs = append(c.specs, s)
	return nil
}

type ocrSettingsCollector struct {
	providers []docpreview.OCRSettingsProvider
}

func (c *ocrSettingsCollector) AddOCRSettingsProvider(p docpreview.OCRSettingsProvider) error {
	c.providers = append(c.providers, p)
	return nil
}

type handlerCollector struct {
	specs []jobs.HandlerSpec
}

func (c *handlerCollector) AddHandler(h jobs.HandlerSpec) error {
	c.specs = append(c.specs, h)
	return nil
}

type scheduleCollector struct {
	specs []jobs.ScheduleSpec
}

func (c *scheduleCollector) AddSchedule(s jobs.ScheduleSpec) error {
	c.specs = append(c.specs, s)
	return nil
}

type staticReader map[string]string

func (r staticReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := r[ns]
	if !ok {
		return nil, 0, false, nil
	}
	return []byte(v), 1, true, nil
}

func TestRegisterSchemaAndOCRBridgeAndWorkerQueues(t *testing.T) {
	// 1. RegisterSchema registers both preview.renderer and preview.ocr.
	sc := &schemaCollector{}
	if err := RegisterSchema(SchemaInputs{Schemas: sc}); err != nil {
		t.Fatalf("RegisterSchema err: %v", err)
	}
	var namespaces []string
	for _, s := range sc.specs {
		namespaces = append(namespaces, s.Namespace)
	}
	if !slices.Equal(namespaces, []string{"preview.renderer", "preview.ocr"}) {
		t.Fatalf("registered namespaces = %v; want [preview.renderer preview.ocr]", namespaces)
	}

	// 2. RegisterOCRBridge contributes preview-ocr and loads preview.ocr config dynamically.
	oc := &ocrSettingsCollector{}
	reader := staticReader{
		"preview.ocr": `{"enabled":true,"driver":"tesseract_cli","tesseractBin":"/usr/bin/tesseract","languages":"eng+jpn"}`,
	}
	if err := RegisterOCRBridge(OCRBridgeInputs{RuntimeCfg: reader, Providers: oc}); err != nil {
		t.Fatalf("RegisterOCRBridge err: %v", err)
	}
	if len(oc.providers) != 1 || oc.providers[0].ID != "preview-ocr" {
		t.Fatalf("unexpected OCR settings providers: %+v", oc.providers)
	}
	loaded, ok, err := oc.providers[0].Load(t.Context())
	if err != nil || !ok || !loaded.Enabled || loaded.Driver != "tesseract_cli" || loaded.Languages != "eng+jpn" {
		t.Fatalf("loaded OCR settings = %+v, ok=%v, err=%v", loaded, ok, err)
	}

	// 3. RegisterWorker wires preview.render to general handlers and preview.artifact-evict to heavy handlers/schedules.
	db := memstore.New("preview-worker-reg")
	out, err := BindService(ServiceInputs{Router: memstore.NewRouter(db, nil)})
	if err != nil {
		t.Fatalf("BindService err: %v", err)
	}
	generalHandlers := &handlerCollector{}
	heavyHandlers := &handlerCollector{}
	heavySchedules := &scheduleCollector{}
	if err := RegisterWorker(WorkerInputs{
		Service:       out.Service,
		RuntimeCfg:    reader,
		Handlers:      generalHandlers,
		HeavyHandlers: heavyHandlers,
		Schedules:     heavySchedules,
	}); err != nil {
		t.Fatalf("RegisterWorker err: %v", err)
	}
	if len(generalHandlers.specs) != 1 || generalHandlers.specs[0].ID != "preview.render" || generalHandlers.specs[0].Queue != jobs.QueueGeneral {
		t.Fatalf("general handlers = %+v; want [preview.render on QueueGeneral]", generalHandlers.specs)
	}
	if len(heavyHandlers.specs) != 1 || heavyHandlers.specs[0].ID != "preview.artifact-evict" || heavyHandlers.specs[0].Queue != jobs.QueueHeavy {
		t.Fatalf("heavy handlers = %+v; want [preview.artifact-evict on QueueHeavy]", heavyHandlers.specs)
	}
	if len(heavySchedules.specs) != 1 || heavySchedules.specs[0].ID != "preview.artifact-evict-schedule" || heavySchedules.specs[0].Queue != jobs.QueueHeavy {
		t.Fatalf("heavy schedules = %+v; want [preview.artifact-evict-schedule on QueueHeavy]", heavySchedules.specs)
	}

	// 4. RegisterEventsBridge attaches optional domainevents.Dispatcher post-bus without assembly cycles.
	if err := RegisterEventsBridge(EventsBridgeInputs{Service: out.Service}); err != nil {
		t.Fatalf("RegisterEventsBridge nil events err: %v", err)
	}

	// 5. All 5 locale catalogs validate with 100% key and placeholder alignment.
	keys, err := locales.Catalog().Validate()
	if err != nil {
		t.Fatalf("locales.Catalog().Validate() failed: %v", err)
	}
	if len(keys) != 24 {
		t.Fatalf("expected 24 locale keys, got %d: %v", len(keys), keys)
	}
}

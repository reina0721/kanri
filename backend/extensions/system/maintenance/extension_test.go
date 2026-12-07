package maintenance

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"testing"
	"time"

	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type capture struct {
	unit host.Unit
	err  error
}

func (c *capture) Add(u host.Unit) error { c.unit = u; return c.err }

func TestRegistrationSealsOnlySelectedOwnersBeforeStart(t *testing.T) {
	scope := NewReports()
	selection := port.Retention{ID: "owner", Version: 1, Count: func(context.Context, time.Time) ([]port.Tally, error) { return nil, nil }}
	if err := scope.AddReport(selection); err != nil {
		t.Fatal(err)
	}
	other := NewReports()
	if err := other.AddReport(selection); err != nil {
		t.Fatal("per-release registry leaked", err)
	}
	out := &capture{err: errors.New("test sink refused unit")}
	err := BindMaintenance(Inputs{Units: out, Settings: MaintenanceSettings{Mode: "retention", Report: "owner"}, Inspections: NewInspections(), Repairs: NewRepairs(), Reports: scope})
	if err != out.err || out.unit.ID != "system.maintenance.run" || out.unit.Start == nil {
		t.Fatal("owner or sink result changed", err)
	}
	selection.ID = "another"
	if err := scope.AddReport(selection); err == nil {
		t.Fatal("retained sink mutated registered report")
	}
	if err := other.AddReport(selection); err != nil {
		t.Fatal("unrelated release sealed early")
	}
	indexes := NewInspections()
	if err := indexes.AddInspection(port.Inspection{ID: "original", Version: 1, Inspect: func(context.Context) ([]port.Finding, error) { return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	out.err = nil
	if err := BindMaintenance(Inputs{Units: out, Settings: MaintenanceSettings{Mode: "inspect"}, Inspections: indexes, Repairs: NewRepairs(), Reports: NewReports()}); err != nil {
		t.Fatal("inspect registration acquired unrelated dependencies", err)
	}
}

func TestUnknownMaintenanceActionIdentifiesDeclaredField(t *testing.T) {
	for _, tc := range []struct{ mode, key string }{{"verify", "MAINTENANCE_REPAIR"}, {"retention", "MAINTENANCE_REPORT"}} {
		cfg, err := Load(t.Context(), config.Values{"MAINTENANCE_MODE": tc.mode, tc.key: "unavailable-private-id"})
		if err != nil {
			t.Fatal(err)
		}
		err = BindMaintenance(Inputs{Settings: cfg, Units: &capture{}, Inspections: NewInspections(), Repairs: NewRepairs(), Reports: NewReports()})
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != tc.key || err.Error() != (&config.FieldError{Field: tc.key}).Error() {
			t.Fatal("unregistered action lost selected field or disclosed its value", err)
		}
	}
}

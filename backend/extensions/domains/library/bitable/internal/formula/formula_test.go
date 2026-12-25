package formula

import (
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

func TestEvaluateFormula2AndCycleGuard(t *testing.T) {
	fields := []api.BaseField{
		{FieldID: "f_qty", Name: "Qty", Type: api.FieldNumber},
		{FieldID: "f_price", Name: "Price", Type: api.FieldNumber},
		{
			FieldID: "f_total",
			Name:    "Total",
			Type:    api.FieldFormula,
			Config:  map[string]any{"expression": `ROUND(prop("Qty") * prop("Price"), 2)`},
		},
		{
			FieldID: "f_badge",
			Name:    "Tier",
			Type:    api.FieldFormula,
			Config:  map[string]any{"expression": `IF(prop("Total") >= 100, CONCAT("VIP:", prop("Total")), "STD")`},
		},
	}
	if err := ValidateFormulaDAG(fields); err != nil {
		t.Fatalf("unexpected DAG error: %v", err)
	}

	out := EvaluateRecord(fields, map[string]any{"f_qty": 4.0, "f_price": 29.99}, time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	if out["f_total"] != 119.96 {
		t.Fatalf("expected 119.96, got %#v", out["f_total"])
	}
	if out["f_badge"] != "VIP:119.96" {
		t.Fatalf("expected VIP:119.96, got %#v", out["f_badge"])
	}

	// Negative control: cycle must be rejected!
	cyclic := []api.BaseField{
		{FieldID: "f_a", Name: "A", Type: api.FieldFormula, Config: map[string]any{"expression": `prop("B") + 1`}},
		{FieldID: "f_b", Name: "B", Type: api.FieldFormula, Config: map[string]any{"expression": `prop("A") + 1`}},
	}
	if err := ValidateFormulaDAG(cyclic); !errors.Is(err, api.ErrFormulaCycle) {
		t.Fatalf("expected ErrFormulaCycle, got %v", err)
	}
}

package validation

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/platform/validation/api"
	"reflect"
	"testing"
	"time"
)

type observer struct {
	telemetry.Observer
	samples []telemetry.Sample
}

func (o *observer) Record(_ context.Context, s telemetry.Sample) { o.samples = append(o.samples, s) }

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }
func TestCompletedDTOUsesOneValidationAndOnlyAnExplicitObservationBudget(t *testing.T) {
	type payload struct {
		Value   string `validate:"sample"`
		Omitted string `validate:"required"`
	}
	const key = "VALIDATION_DTO_OBSERVE_BUDGET"
	for _, tc := range []struct{ budget, outcome string }{{"", "unknown"}, {"1h", "within"}, {"1ns", "over"}} {
		settings, err := Load(t.Context(), section{key: tc.budget})
		if err != nil {
			t.Fatal(err)
		}
		o := new(observer)
		rules := NewRules()
		calls := 0
		if err := rules.AddRule(api.Rule{ID: "sample", Valid: func(reflect.Value) bool {
			calls++
			if tc.budget == "1ns" {
				time.Sleep(time.Millisecond)
			}
			return true
		}}); err != nil {
			t.Fatal(err)
		}
		v, err := Bind(ValidationInputs{Settings: settings, Rules: rules, Observer: o})
		if err != nil {
			t.Fatal(err)
		}
		if !v.ValidDTO(payload{}, "Value") || calls != 1 || len(o.samples) != 1 {
			t.Fatal(calls, o.samples)
		}
		if s := o.samples[0]; s.Signal != "input.work" || s.Operation != "dto" || s.Outcome != tc.outcome || s.Duration < 0 {
			t.Fatal(s)
		}
	}
	for _, v := range []string{"-1s", "0", "18446744073709551616h", "synthetic-private-input"} {
		if _, err := Load(t.Context(), section{key: v}); err == nil || err.Error() != "invalid configuration field "+key {
			t.Fatal("unsafe configuration error")
		}
	}
}

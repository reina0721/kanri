package validation

import (
	"github.com/reina0721/kanri/backend/extensions/platform/validation/api"
	"reflect"
	"testing"
)

func TestRuleAndDTOInstancesAreIndependent(t *testing.T) {
	type input struct {
		Value    string `validate:"example"`
		Required string `validate:"required"`
	}
	for _, allow := range []bool{true, false} {
		r := NewRules()
		rule := api.Rule{ID: "example", Valid: func(reflect.Value) bool { return allow }}
		if r.RuleID(rule) != "example" {
			t.Fatal("identity")
		}
		if err := r.AddRule(rule); err != nil {
			t.Fatal(err)
		}
		v, err := Register(r)
		if err != nil {
			t.Fatal(err)
		}
		if v.ValidDTO(input{}) || v.ValidDTO(input{}, "Value") != allow {
			t.Fatal("wrong whole/partial validation")
		}
	}
}

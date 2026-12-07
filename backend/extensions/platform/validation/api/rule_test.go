package api_test

import (
	"github.com/reina0721/kanri/backend/extensions/platform/validation/api"
	"reflect"
	"testing"
)

func TestRuleAcceptsConsumerOwnedPredicate(t *testing.T) {
	r := api.Rule{ID: "flag", Valid: func(v reflect.Value) bool { return v.Kind() == reflect.Bool && v.Bool() }}
	if r.ID != "flag" || !r.Valid(reflect.ValueOf(true)) || r.Valid(reflect.ValueOf(false)) {
		t.Fatal("predicate contract")
	}
}

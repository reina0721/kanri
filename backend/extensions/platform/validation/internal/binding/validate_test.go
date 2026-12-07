package binding

import (
	"github.com/reina0721/kanri/backend/extensions/platform/validation/api"
	"reflect"
	"testing"
)

func TestRuleBindingRejectsInvalidAndDuplicateNames(t *testing.T) {
	yes := func(reflect.Value) bool { return true }
	r := new(Rules)
	for _, bad := range []api.Rule{{ID: "", Valid: yes}, {ID: "a,b", Valid: yes}, {ID: "unbound"}} {
		if err := r.AddRule(bad); err == nil {
			t.Fatalf("accepted %q", bad.ID)
		}
	}
	if err := r.AddRule(api.Rule{ID: "sample", Valid: yes}); err != nil {
		t.Fatal(err)
	}
	if err := r.AddRule(api.Rule{ID: "sample", Valid: yes}); err == nil {
		t.Fatal("accepted duplicate")
	}
	for _, builtin := range []string{"required", "hexcolor", "dive"} {
		r := new(Rules)
		if err := r.AddRule(api.Rule{ID: builtin, Valid: yes}); err != nil {
			t.Fatal(err)
		}
		if _, err := Bind(r); err == nil {
			t.Fatalf("overrode %q", builtin)
		}
	}
	v, err := Bind(r)
	if err != nil {
		t.Fatal(err)
	}
	if !v.ValidHexColor("#fff") || v.ValidHexColor("wrong") {
		t.Fatal("hexcolor")
	}
	if err := r.AddRule(api.Rule{ID: "after", Valid: yes}); err == nil {
		t.Fatal("writable after freeze")
	}
}

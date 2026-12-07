package cachecoord_test

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/extensions/platform/cachecoord"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitSink struct {
	units []host.Unit
}

func (u *unitSink) Add(unit host.Unit) error {
	u.units = append(u.units, unit)
	return nil
}

func TestBindFactoryProvidesTieredCacheAndUnit(t *testing.T) {
	us := &unitSink{}
	out, err := cachecoord.BindFactory(cachecoord.FactoryInputs{Units: us})
	if err != nil {
		t.Fatal(err)
	}
	if len(us.units) != 1 || us.units[0].ID != "platform.cachecoord.factory" {
		t.Fatalf("unexpected units: %+v", us.units)
	}
	var tf cache.TieredFactory = out.Factory
	ns, err := tf.Namespace("test-ns", 16, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ns.GetOrLoad(t.Context(), "a", func(context.Context) ([]byte, time.Duration, error) {
		return []byte("ok"), time.Second, nil
	})
	if err != nil || string(got) != "ok" {
		t.Fatalf("GetOrLoad = %q err=%v", got, err)
	}
	if err := us.units[0].Quiesce(t.Context()); err != nil {
		t.Fatal(err)
	}
}

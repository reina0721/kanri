package pool

import (
	"context"
	"net/http"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/host"
)

type capture struct{ unit host.Unit }

func (c *capture) Add(u host.Unit) error { c.unit = u; return nil }

type borrowed struct{}

func (*borrowed) RoundTrip(*http.Request) (*http.Response, error) { panic("unexpected network call") }
func TestProviderClonesItsTransportAndDoesNotCloseBorrowedTransport(t *testing.T) {
	original := http.DefaultTransport.(*http.Transport)
	var first, second capture
	a, err := Register(&first, original)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Register(&second, original)
	if err != nil {
		t.Fatal(err)
	}
	if a.Transport == original || a.Transport == b.Transport || a.Timeout != 0 || b.Timeout != 0 {
		t.Fatal("transport sharing or timeout")
	}
	app, err := host.New(host.Plan{Units: []host.Unit{first.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	records := app.Resources()
	if len(records) != 1 || records[0].Owner != "system.outboundhttp.client" {
		t.Fatalf("release ownership: %+v", records)
	}
	rt := new(borrowed)
	var other capture
	c, err := Register(&other, rt)
	if err != nil || c.Transport != rt || other.unit.Init != nil {
		t.Fatal("borrowed transport must not obtain a release owner", err)
	}
}

package outboundhttp

import (
	"github.com/reina0721/kanri/backend/kernel/host"
	"testing"
)

type sink struct{ id string }

func (s *sink) Add(u host.Unit) error { s.id = u.ID; return nil }
func TestRegistersClientOwnerWithoutDialing(t *testing.T) {
	var s sink
	c, err := Bind(Inputs{Units: &s})
	if err != nil || c.Client == nil || c.Client.Transport == nil || c.Safe == nil || s.id != "system.outboundhttp.client" {
		t.Fatal(s.id, err)
	}
}

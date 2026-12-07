package invitations

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/testdata/memds"
)

type receiver struct{ item storage.DomainDescriptor }

func (s *receiver) AddDescriptor(item storage.DomainDescriptor) error { s.item = item; return nil }

func TestInvitationContributesDescriptorAndSchemas(t *testing.T) {
	var out receiver
	if err := RegisterSetups(SetupInputs{Descriptors: &out}); err != nil {
		t.Fatal(err)
	}
	if out.item.OwnerID != "domains.invitations" || out.item.Order != 22 || out.item.Group != "identity" {
		t.Fatalf("unexpected descriptor: %+v", out.item)
	}
	st := memds.NewStore("inv")
	ctx := t.Context()
	if err := out.item.Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	reports, err := out.item.Inspect(ctx, st)
	if err != nil || len(reports) != 1 || !reports[0].OK {
		t.Fatalf("unexpected inspect reports: %+v err=%v", reports, err)
	}
}

var _ func(HTTPInputs) error = BindSources

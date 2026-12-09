package verificationtest

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/devices"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/email"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/mailcopy"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/factor"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

type Fixture struct {
	*devices.Actions
	Mail    *email.Sender
	Account *Account
	Capture *MailCapture
	Router  *memds.Router
}

func New(t *testing.T) (*Fixture, *memds.Store) {
	t.Helper()
	st := memds.NewStore("verification-test")
	if err := store.Descriptor().Prepare(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	router := memds.NewRouter(st)
	account := &Account{}
	r := factor.New(router, account)
	p := proof.New(r, settings.Verification{})
	capture := &MailCapture{}
	delivery := r.WithDelivery(nil, statement.New(router.For(store.OwnerID)))
	if err := delivery.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := &email.Sender{Service: p, Deliveries: delivery, Challenges: r, Mailer: capture, Templates: mailcopy.New()}
	return &Fixture{Actions: &devices.Actions{Service: p, Devices: r, MailReadiness: capture}, Mail: m, Account: account, Capture: capture, Router: router}, st
}

// NewSplit constructs a Fixture where verification and accounts live on separate physical stores
// so tests can exercise the split-store compensating Saga paths.
func NewSplit(t *testing.T) (*Fixture, *memds.Store) {
	t.Helper()
	st := memds.NewStore("verification-split")
	acctSt := memds.NewStore("accounts-split")
	if err := store.Descriptor().Prepare(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	router := &memds.Router{
		Default: acctSt,
		ByOwner: map[string]*memds.Store{store.OwnerID: st},
	}
	account := &Account{}
	r := factor.New(router, account)
	p := proof.New(r, settings.Verification{})
	capture := &MailCapture{}
	delivery := r.WithDelivery(nil, statement.New(router.For(store.OwnerID)))
	if err := delivery.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := &email.Sender{Service: p, Deliveries: delivery, Challenges: r, Mailer: capture, Templates: mailcopy.New()}
	return &Fixture{Actions: &devices.Actions{Service: p, Devices: r, MailReadiness: capture}, Mail: m, Account: account, Capture: capture, Router: router}, st
}

func (*MailCapture) Ready(context.Context) (bool, error) { return true, nil }

type MailCapture struct {
	mu    sync.Mutex
	To    string
	Code  string
	Count int
	Fail  bool
}

func (m *MailCapture) SendVerification(_ context.Context, to string, subject, html string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail {
		return errors.New("simulated transport error")
	}
	match := regexp.MustCompile(`>([0-9]{6})<`).FindStringSubmatch(html)
	if len(match) != 2 || !strings.HasPrefix(subject, "Kanri") {
		return errors.New("bad mail rendering")
	}
	m.To, m.Code = to, match[1]
	m.Count++
	return nil
}

func (m *MailCapture) Deliver(ctx context.Context, input api.Message) (api.DeliveryResult, error) {
	return api.DeliveryResult{}, m.SendVerification(ctx, input.Recipient, input.Subject, input.HTML)
}

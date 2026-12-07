package deliveryops

import (
	"bytes"
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"testing"
	"time"
)

type fields map[string]string

func (f fields) Lookup(key string) (string, bool) { v, ok := f[key]; return v, ok }

func TestAcknowledgementRequiresBoundRevisionAndReadCutoff(t *testing.T) {
	const id = "0123456789abcdef01234567"
	const cutoff = "2026-12-02T15:00:00-05:00"
	for _, tc := range []struct {
		input fields
		bad   string
	}{
		{fields{actionKey: "acknowledge", idKey: id, revisionKey: "2"}, beforeKey},
		{fields{actionKey: "acknowledge", idKey: id, beforeKey: cutoff}, revisionKey},
		{fields{actionKey: "list", revisionKey: "2"}, revisionKey},
	} {
		_, err := Load(t.Context(), tc.input)
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != tc.bad {
			t.Fatal("confirmation gate did not identify the missing or inapplicable field", tc.bad)
		}
	}
	s, err := Load(context.Background(), fields{actionKey: "acknowledge", idKey: id, revisionKey: "2", beforeKey: cutoff})
	if err != nil || s.ID != id || s.Revision != 2 || s.Before.Hour() != 20 {
		t.Fatal("acknowledgement lost revision or UTC cutoff")
	}
}

type listed struct {
	rows []statement.Item
	err  error
}

func (l listed) Pending(context.Context, time.Time, string) ([]statement.Item, error) {
	return l.rows, l.err
}
func (listed) Acknowledge(context.Context, string, time.Time, int64) (bool, error) {
	panic("unexpected acknowledge")
}

func TestListWireOwnsReceiptKeysAndEmptyList(t *testing.T) {
	stamp := time.Date(2025, 1, 1, 1, 2, 3, 123456000, time.UTC)
	item := statement.Item{ID: "a", Kind: "factor", Outcome: "reserved", Restoration: "pending", ReservedAt: stamp, Revision: 3}
	const header = `{"action":"list","before":"2025-01-01T01:02:03.123456Z",`
	for _, tt := range []struct {
		name   string
		ledger listed
		body   string
		failed bool
	}{
		{"one", listed{rows: []statement.Item{item}}, header + `"items":[{"id":"a","kind":"factor","outcome":"reserved","restoration":"pending","reservedAt":"2025-01-01T01:02:03.123456Z","revision":3}]}`, false},
		{"empty", listed{}, header + `"items":[]}`, false},
		{"failure", listed{err: errors.New("private")}, header + `"failure":"operation_failed"}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			unit, err := Job(Settings{Action: "list", Before: stamp}, tt.ledger, nil, &output)
			if err != nil {
				t.Fatal(err)
			}
			err = unit.Start(t.Context(), nil, nil)
			if (err != nil) != tt.failed || output.String() != tt.body+"\n" {
				t.Fatalf("report = %q, error %v", output.String(), err)
			}
		})
	}
}

package config_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type revision struct {
	number uint64
	mode   string
}

func (r revision) Number() uint64 { return r.number }
func (r revision) Lookup(k string) (string, bool) {
	if k == "MODE" {
		return r.mode, true
	}
	return "", false
}

type updates []revision

func (u updates) Watch(ctx context.Context, apply func(config.Revision) error) error {
	for _, r := range u {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := apply(r); err != nil {
			return err
		}
	}
	return nil
}
func TestRejectedRevisionKeepsLastAcceptedSection(t *testing.T) {
	var src config.Watcher = updates{{1, "active"}, {2, "invalid"}}
	var active config.Revision
	err := src.Watch(t.Context(), func(r config.Revision) error {
		value, _ := r.Lookup("MODE")
		if value != "active" {
			return &config.FieldError{Field: "MODE"}
		}
		active = r
		return nil
	})
	var field *config.FieldError
	if !errors.As(err, &field) || field.Field != "MODE" || active.Number() != 1 {
		t.Fatal(active, err)
	}
	if _, ok := active.Lookup("OTHER_OWNER"); ok {
		t.Fatal("unrelated field visible")
	}
}

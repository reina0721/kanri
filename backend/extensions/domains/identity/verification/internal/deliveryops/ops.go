// Package deliveryops reports unresolved delivery receipts and records a review of one revision.
package deliveryops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"encoding/hex"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/kernel/host"
	"strings"
)

const (
	actionKey   = "VERIFICATION_DELIVERY_ACTION"
	beforeKey   = "VERIFICATION_DELIVERY_BEFORE"
	idKey       = "VERIFICATION_DELIVERY_ID"
	revisionKey = "VERIFICATION_DELIVERY_REVISION"
	pageSize    = 32
)

type Settings struct {
	Action, ID string
	Before     time.Time
	Revision   int64
}

func Load(ctx context.Context, s config.Section) (Settings, error) {
	cfg := Settings{Action: "list"}
	if value, ok := s.Lookup(actionKey); ok {
		if value != "list" && value != "acknowledge" {
			return cfg, &config.FieldError{Field: actionKey}
		}
		cfg.Action = value
	}
	if value, ok := s.Lookup(beforeKey); ok {
		timestamp, err := time.Parse(time.RFC3339Nano, value)
		if err != nil || timestamp.IsZero() {
			return cfg, &config.FieldError{Field: beforeKey}
		}
		cfg.Before = timestamp.UTC()
	}
	if value, ok := s.Lookup(idKey); ok {
		_, err := hex.DecodeString(value)
		if err != nil || len(value) != 24 || strings.ToLower(value) != value || value == "000000000000000000000000" {
			return cfg, &config.FieldError{Field: idKey}
		}
		cfg.ID = value
	}
	if value, ok := s.Lookup(revisionKey); ok {
		revision, err := strconv.ParseInt(value, 10, 64)
		if cfg.Action != "acknowledge" || err != nil || revision < 1 {
			return cfg, &config.FieldError{Field: revisionKey}
		}
		cfg.Revision = revision
	}
	if cfg.Action == "acknowledge" {
		if cfg.ID == "" {
			return cfg, &config.FieldError{Field: idKey}
		}
		if cfg.Revision == 0 {
			return cfg, &config.FieldError{Field: revisionKey}
		}
	}
	if cfg.ID != "" && cfg.Before.IsZero() {
		return cfg, &config.FieldError{Field: beforeKey}
	}
	return cfg, ctx.Err()
}

type receipts interface {
	Pending(context.Context, time.Time, string) ([]api.Receipt, error)
	Acknowledge(context.Context, string, time.Time, int64) (bool, error)
}

type reportItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Outcome     string    `json:"outcome"`
	Restoration string    `json:"restoration"`
	ReservedAt  time.Time `json:"reservedAt"`
	Revision    int64     `json:"revision"`
}

type report struct {
	Action       string        `json:"action"`
	Before       time.Time     `json:"before"`
	Items        *[]reportItem `json:"items,omitempty"`
	NextAfter    string        `json:"nextAfter,omitempty"`
	Acknowledged *bool         `json:"acknowledged,omitempty"`
	Failure      string        `json:"failure,omitempty"`
}

func Job(s Settings, ledger receipts, source clock.Source, output io.Writer) (host.Unit, error) {
	if ledger == nil || output == nil {
		return host.Unit{}, errors.New("delivery review dependencies unavailable")
	}
	run := func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		now := clock.Now(source).UTC()
		cutoff := s.Before
		if cutoff.IsZero() {
			cutoff = now
		}
		if cutoff.After(now) {
			return &config.FieldError{Field: beforeKey}
		}
		r := report{Action: s.Action, Before: cutoff}
		var err error
		switch s.Action {
		case "list":
			var rows []api.Receipt
			rows, err = ledger.Pending(ctx, cutoff, s.ID)
			if err == nil {
				if len(rows) > pageSize {
					rows = rows[:pageSize]
					r.NextAfter = rows[pageSize-1].ID
				}
				items := make([]reportItem, len(rows))
				for i, row := range rows {
					items[i] = reportItem(row)
				}
				r.Items = &items
			}
		case "acknowledge":
			var ok bool
			ok, err = ledger.Acknowledge(ctx, s.ID, cutoff, s.Revision)
			if err == nil {
				r.Acknowledged = &ok
				if !ok {
					r.Failure = "changed_or_closed"
				}
			}
		default:
			return errors.New("invalid delivery review operation")
		}
		if err != nil {
			r.Failure = "operation_failed"
		}
		if err := json.NewEncoder(output).Encode(r); err != nil {
			return errors.New("delivery review report unavailable")
		}
		if r.Failure != "" {
			return errors.New("delivery review not confirmed")
		}
		return nil
	}
	return host.Unit{ID: "domains.verification.delivery-ops", Start: run}, nil
}

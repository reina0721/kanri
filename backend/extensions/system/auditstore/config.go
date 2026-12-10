package auditstore

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/system/auditstore/internal/store"
)

type Settings = store.Settings

func Load(ctx context.Context, s config.Section) (Settings, error) {
	var result Settings
	result.Database, _ = s.Lookup("AUDIT_DATABASE")
	result.Reader, _ = s.Lookup("AUDIT_READER_USER")
	result.Role, _ = s.Lookup("AUDIT_READER_ROLE")
	result.Journal, _ = s.Lookup("AUDIT_JOURNAL_PATH")
	retention, _ := s.Lookup("AUDIT_RETENTION_DAYS")
	capacity, _ := s.Lookup("AUDIT_JOURNAL_CAPACITY")
	deliveryMode, _ := s.Lookup("AUDIT_DELIVERY_MODE")
	if result == (Settings{}) && retention == "" && capacity == "" {
		return result, ctx.Err()
	}
	switch strings.ToLower(strings.TrimSpace(deliveryMode)) {
	case "", "auto":
		result.DeliveryMode = "auto"
	case "sync_first", "journal_first":
		result.DeliveryMode = strings.ToLower(strings.TrimSpace(deliveryMode))
	default:
		return Settings{}, &config.FieldError{Field: "AUDIT_DELIVERY_MODE"}
	}
	name := func(value string) bool {
		if len(value) == 0 || len(value) > 63 {
			return false
		}
		return strings.IndexFunc(value, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
		}) == -1
	}
	if !name(result.Database) || result.Database == "admin" || result.Database == "local" || result.Database == "config" {
		return Settings{}, &config.FieldError{Field: "AUDIT_DATABASE"}
	}
	if !name(result.Reader) {
		return Settings{}, &config.FieldError{Field: "AUDIT_READER_USER"}
	}
	if !name(result.Role) {
		return Settings{}, &config.FieldError{Field: "AUDIT_READER_ROLE"}
	}
	if !filepath.IsAbs(result.Journal) || filepath.Clean(result.Journal) != result.Journal || filepath.Dir(result.Journal) == result.Journal {
		return Settings{}, &config.FieldError{Field: "AUDIT_JOURNAL_PATH"}
	}
	var err error
	result.Days, err = strconv.Atoi(retention)
	// Retention uses calendar days. Persisted deadlines have millisecond precision.
	if err != nil || result.Days <= 0 || result.Days > 365000 {
		return Settings{}, &config.FieldError{Field: "AUDIT_RETENTION_DAYS"}
	}
	result.Capacity = 10000
	if capacity != "" {
		result.Capacity, err = strconv.Atoi(capacity)
		if err != nil || result.Capacity <= 0 || result.Capacity > 1000000 {
			return Settings{}, &config.FieldError{Field: "AUDIT_JOURNAL_CAPACITY"}
		}
	}
	return result, ctx.Err()
}

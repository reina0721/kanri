package auditstore

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

type sink struct{ unit host.Unit }

func (s *sink) Add(u host.Unit) error { s.unit = u; return nil }
func TestDisabledAndExplicitPolicy(t *testing.T) {
	cfg, err := Load(t.Context(), section{})
	if err != nil {
		t.Fatal(err)
	}
	owner := new(sink)
	out, err := BindClock(Inputs{Units: owner, Settings: cfg})
	if err != nil || owner.unit.Init != nil || owner.unit.Start != nil || out.Sink == nil || out.Reader == nil || !errors.Is(out.Sink.Store(context.Background(), audit.Fact{}), audit.ErrDisabled) {
		t.Fatal("unconfigured storage activated resources")
	}
	if _, err := out.Reader.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, audit.ErrDisabled) {
		t.Fatalf("disabled reader query err = %v, want audit.ErrDisabled", err)
	}
	base := section{"AUDIT_DATABASE": "audit_only", "AUDIT_READER_USER": "reviewer", "AUDIT_READER_ROLE": "facts_reader", "AUDIT_RETENTION_DAYS": "30", "AUDIT_JOURNAL_PATH": filepath.Join(t.TempDir(), "journal.db")}
	cfg, err = Load(t.Context(), base)
	if err != nil || cfg.Days != 30 || cfg.Capacity != 10000 {
		t.Fatal("explicit retention and default technical capacity")
	}
	for _, tc := range []struct{ key, value string }{{"AUDIT_DATABASE", "admin"}, {"AUDIT_READER_USER", ""}, {"AUDIT_READER_ROLE", "any role"}, {"AUDIT_RETENTION_DAYS", "0"}, {"AUDIT_RETENTION_DAYS", "9999999999999"}, {"AUDIT_JOURNAL_PATH", "relative/journal"}, {"AUDIT_JOURNAL_CAPACITY", "0"}} {
		input := maps.Clone(base)
		input[tc.key] = tc.value
		_, err := Load(t.Context(), input)
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != tc.key {
			t.Fatalf("failed to identify %s", tc.key)
		}
	}
}

func TestManifestProvidesSinkAndReader(t *testing.T) {
	var manifest spi.Manifest
	if err := manifestfile.Read("extension.json", &manifest); err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	storageManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "system.storage",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "system.storage.registry",
			Register: "RegisterRegistry",
			Provides: []spi.Capability{{Name: "datastore.router", Version: spi.Version{Major: 1}, From: "router"}},
			Accepts:  []spi.Contribution{{Slot: "storage.descriptors", Major: 1, Factory: "NewDescriptors", Method: "AddDescriptor", Identity: "OwnerID", To: "in.Descriptors"}},
		}},
	}
	logManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "system.logging",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "system.logging.logger",
			Register: "BindLogger",
			Provides: []spi.Capability{{Name: "telemetry.logger", Version: spi.Version{Major: 1}, From: "logger"}},
		}},
	}
	consumerManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "platform.auditquery",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "platform.auditquery.service",
			Register: "Bind",
			Requires: []spi.Need{
				{Name: "audit.sink", Range: spi.Span{Major: 1}, To: "in.Sink"},
				{Name: "audit.reader", Range: spi.Span{Major: 1}, To: "in.Reader"},
			},
		}},
	}
	profile := spi.Profile{
		Format: spi.Format,
		ID:     "audit-reader-check",
		Selected: []string{
			"system.storage.registry",
			"system.logging.logger",
			"system.auditstore.setup",
			"system.auditstore.sink",
			"platform.auditquery.service",
		},
	}
	plan, err := assemble.Resolve(profile, []spi.Manifest{storageManifest, logManifest, manifest, consumerManifest})
	if err != nil {
		t.Fatalf("assemble.Resolve: %v", err)
	}
	if got := plan.Providers["platform.auditquery.service"]["audit.reader@1"]; got != "system.auditstore.sink" {
		t.Fatalf("audit.reader@1 provider = %q, want system.auditstore.sink", got)
	}
}

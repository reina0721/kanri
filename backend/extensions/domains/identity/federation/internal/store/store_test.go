package store

import (
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
)

func TestUpsertProviderAtomicAndEnvelopeEncryptedSecrets(t *testing.T) {
	ctx := t.Context()
	ms := memstore.New("config")
	router := memstore.NewRouter(ms, nil)

	keyEntry, err := secrets.ParseKeyEntry("k1:test-master-secret-key-for-federation", "k1")
	if err != nil {
		t.Fatalf("ParseKeyEntry: %v", err)
	}
	cipher := secrets.NewKeyringCipher(&keyEntry, nil, "test", nil)
	st := NewWithCipher(router.For(OwnerID), cipher)

	created, err := st.UpsertProvider(ctx, api.Provider{
		ProviderID:       "prov-enc-1",
		Kind:             api.KindOIDC,
		Name:             "Corp OIDC",
		Enabled:          true,
		ClientID:         "cid-1",
		ClientSecret:     "super-secret-oidc",
		LDAPBindPassword: "super-secret-ldap",
	})
	if err != nil {
		t.Fatalf("UpsertProvider create: %v", err)
	}
	if created.ClientSecret != "super-secret-oidc" || created.LDAPBindPassword != "super-secret-ldap" {
		t.Fatalf("expected decrypted secrets on return, got %+v", created)
	}

	// Verify raw persisted document stores encrypted envelopes, not plaintext.
	rawDocs, err := datastore.FindAll[providerDoc](ctx, ms.Collection(ColProviders), datastore.Eq("providerId", "prov-enc-1"))
	if err != nil || len(rawDocs) != 1 {
		t.Fatalf("expected 1 raw doc, got %d err=%v", len(rawDocs), err)
	}
	if !strings.HasPrefix(rawDocs[0].ClientSecret, secrets.EnvelopePrefix) || strings.Contains(rawDocs[0].ClientSecret, "super-secret") {
		t.Fatalf("expected ClientSecret encrypted at rest, got %q", rawDocs[0].ClientSecret)
	}
	if !strings.HasPrefix(rawDocs[0].LDAPBindPassword, secrets.EnvelopePrefix) || strings.Contains(rawDocs[0].LDAPBindPassword, "super-secret") {
		t.Fatalf("expected LDAPBindPassword encrypted at rest, got %q", rawDocs[0].LDAPBindPassword)
	}

	// Atomic update with blank secret fields preserves existing encrypted secrets.
	updated, err := st.UpsertProvider(ctx, api.Provider{
		ProviderID: "prov-enc-1",
		Kind:       api.KindOIDC,
		Name:       "Corp OIDC Renamed",
		Enabled:    true,
		ClientID:   "cid-1",
	})
	if err != nil {
		t.Fatalf("UpsertProvider update: %v", err)
	}
	if updated.Name != "Corp OIDC Renamed" || updated.ClientSecret != "super-secret-oidc" || updated.LDAPBindPassword != "super-secret-ldap" {
		t.Fatalf("expected secrets preserved across atomic update, got %+v", updated)
	}

	// Legacy plaintext record is decrypted transparently alongside encrypted records.
	if err := ms.Collection(ColProviders).Insert(ctx, providerDoc{
		ProviderID:   "prov-legacy",
		Kind:         api.KindOIDC,
		Name:         "Legacy Plaintext",
		Enabled:      true,
		ClientSecret: "legacy-plain-secret",
	}); err != nil {
		t.Fatalf("insert legacy doc: %v", err)
	}
	legacy, err := st.GetProvider(ctx, "prov-legacy")
	if err != nil || legacy.ClientSecret != "legacy-plain-secret" {
		t.Fatalf("expected legacy plaintext secret readable, got %q err=%v", legacy.ClientSecret, err)
	}
}

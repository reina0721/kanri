package store

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
)

const (
	OwnerID        = "domains.passkeys"
	ColCredentials = "passkeys_credentials"
	ColChallenges  = "passkeys_challenges"
)

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ColCredentials,
			Indexes: []datastore.IndexSpec{
				{Name: "credId_unique", Keys: []datastore.IndexKey{{Field: "credentialId"}}, Unique: true},
				{Name: "account_idx", Keys: []datastore.IndexKey{{Field: "accountId"}}},
			},
		},
		{
			Collection: ColChallenges,
			Indexes: []datastore.IndexSpec{
				{Name: "challengeId_unique", Keys: []datastore.IndexKey{{Field: "challengeId"}}, Unique: true},
				{Name: "expire_ttl", Keys: []datastore.IndexKey{{Field: "expireDate"}}, TTL: true, ExpireAfter: 0},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ColCredentials, ColChallenges},
		Order:       46,
	}.WithSchemas(Schemas(), nil)
}

type credDoc struct {
	CredentialID    string   `ds:"credentialId"`
	RawIDB64        string   `ds:"rawIdB64"`
	AccountID       string   `ds:"accountId"`
	Name            string   `ds:"name"`
	PublicKeyB64    string   `ds:"publicKeyB64"`
	AttestationType string   `ds:"attestationType"`
	AAGUIDB64       string   `ds:"aaguidB64,omitempty"`
	SignCount       uint32   `ds:"signCount"`
	Transports      []string `ds:"transports,omitempty"`
	BackupEligible  bool     `ds:"backupEligible"`
	BackupState     bool     `ds:"backupState"`
	CreatedAt       int64    `ds:"createdAt"`
	LastUsedAt      *int64   `ds:"lastUsedAt,omitempty"`
}

type challengeDoc struct {
	ChallengeID string    `ds:"challengeId"`
	Kind        string    `ds:"kind"`
	AccountID   string    `ds:"accountId,omitempty"`
	SessionB64  string    `ds:"sessionB64"`
	CreatedAt   int64     `ds:"createdAt"`
	ExpiresAt   int64     `ds:"expiresAt"`
	ExpireDate  time.Time `ds:"expireDate"`
}

type Store struct {
	handle datastore.Handle
}

func New(handle datastore.Handle) *Store {
	return &Store{handle: handle}
}

func (s *Store) ds(ctx context.Context) (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, errors.New("passkeys datastore unavailable")
	}
	return s.handle.Store()
}

// CleanupAccount deletes all FIDO2 credentials and transient challenges belonging to accountID.
func (s *Store) CleanupAccount(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	if _, err := st.Collection(ColCredentials).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return err
	}
	if _, err := st.Collection(ColChallenges).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return err
	}
	return nil
}

func docToCred(d credDoc) api.Credential {
	rawID, _ := base64.RawURLEncoding.DecodeString(d.RawIDB64)
	pubKey, _ := base64.StdEncoding.DecodeString(d.PublicKeyB64)
	aaguid, _ := base64.StdEncoding.DecodeString(d.AAGUIDB64)
	return api.Credential{
		CredentialID:    d.CredentialID,
		RawID:           rawID,
		AccountID:       d.AccountID,
		Name:            d.Name,
		PublicKey:       pubKey,
		AttestationType: d.AttestationType,
		AAGUID:          aaguid,
		SignCount:       d.SignCount,
		Transports:      d.Transports,
		BackupEligible:  d.BackupEligible,
		BackupState:     d.BackupState,
		CreatedAt:       d.CreatedAt,
		LastUsedAt:      d.LastUsedAt,
	}
}

func (s *Store) SaveCredential(ctx context.Context, c api.Credential) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	return st.Collection(ColCredentials).Insert(ctx, credDoc{
		CredentialID:    c.CredentialID,
		RawIDB64:        base64.RawURLEncoding.EncodeToString(c.RawID),
		AccountID:       c.AccountID,
		Name:            c.Name,
		PublicKeyB64:    base64.StdEncoding.EncodeToString(c.PublicKey),
		AttestationType: c.AttestationType,
		AAGUIDB64:       base64.StdEncoding.EncodeToString(c.AAGUID),
		SignCount:       c.SignCount,
		Transports:      c.Transports,
		BackupEligible:  c.BackupEligible,
		BackupState:     c.BackupState,
		CreatedAt:       c.CreatedAt,
		LastUsedAt:      c.LastUsedAt,
	})
}

func (s *Store) GetCredential(ctx context.Context, credentialID string) (api.Credential, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.Credential{}, err
	}
	rows, err := datastore.FindAll[credDoc](ctx, st.Collection(ColCredentials),
		datastore.Eq("credentialId", strings.TrimSpace(credentialID)), datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.Credential{}, err
	}
	if len(rows) == 0 {
		return api.Credential{}, api.ErrNotFound
	}
	return docToCred(rows[0]), nil
}

func (s *Store) ListCredentialsByAccount(ctx context.Context, accountID string) ([]api.Credential, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[credDoc](ctx, st.Collection(ColCredentials),
		datastore.Eq("accountId", strings.TrimSpace(accountID)),
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}))
	if err != nil {
		return nil, err
	}
	out := make([]api.Credential, len(rows))
	for i, r := range rows {
		out[i] = docToCred(r)
	}
	return out, nil
}

func (s *Store) UpdateCredentialUsage(ctx context.Context, credentialID string, signCount uint32, lastUsedAt int64) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	_, err = st.Collection(ColCredentials).UpdateOne(ctx, datastore.Eq("credentialId", strings.TrimSpace(credentialID)),
		datastore.NewUpdate().Set("signCount", signCount).Set("lastUsedAt", lastUsedAt))
	return err
}

func (s *Store) DeleteCredential(ctx context.Context, accountID, credentialID string) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	n, err := st.Collection(ColCredentials).DeleteOne(ctx, datastore.And(
		datastore.Eq("accountId", strings.TrimSpace(accountID)),
		datastore.Eq("credentialId", strings.TrimSpace(credentialID)),
	))
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) SaveChallenge(ctx context.Context, ch api.Challenge) error {
	st, err := s.ds(ctx)
	if err != nil {
		return err
	}
	return st.Collection(ColChallenges).Insert(ctx, challengeDoc{
		ChallengeID: ch.ChallengeID,
		Kind:        ch.Kind,
		AccountID:   ch.AccountID,
		SessionB64:  base64.StdEncoding.EncodeToString(ch.SessionJSON),
		CreatedAt:   ch.CreatedAt,
		ExpiresAt:   ch.ExpiresAt,
		ExpireDate:  time.UnixMilli(ch.ExpiresAt).UTC(),
	})
}

func (s *Store) ConsumeChallenge(ctx context.Context, challengeID string, now int64) (api.Challenge, error) {
	st, err := s.ds(ctx)
	if err != nil {
		return api.Challenge{}, err
	}
	col := st.Collection(ColChallenges)
	rows, err := datastore.FindAll[challengeDoc](ctx, col,
		datastore.Eq("challengeId", strings.TrimSpace(challengeID)), datastore.WithPrimaryRead(), datastore.WithLimit(1))
	if err != nil {
		return api.Challenge{}, err
	}
	if len(rows) == 0 {
		return api.Challenge{}, api.ErrChallengeInvalid
	}
	deleted, err := col.DeleteOne(ctx, datastore.Eq("challengeId", strings.TrimSpace(challengeID)))
	if err != nil || deleted == 0 {
		return api.Challenge{}, api.ErrChallengeInvalid
	}
	d := rows[0]
	if d.ExpiresAt <= now {
		return api.Challenge{}, api.ErrChallengeInvalid
	}
	raw, _ := base64.StdEncoding.DecodeString(d.SessionB64)
	return api.Challenge{
		ChallengeID: d.ChallengeID,
		Kind:        d.Kind,
		AccountID:   d.AccountID,
		SessionJSON: raw,
		CreatedAt:   d.CreatedAt,
		ExpiresAt:   d.ExpiresAt,
	}, nil
}

package store

import (
	"context"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/control"
)

const (
	primaryConfigKey = "site"
	bearerTokenAAD   = "systemupdate:source:bearer_token"
)

type configDocument struct {
	ConfigKey          string    `json:"configKey"`
	Mode               string    `json:"mode"`
	CustomFeedURL      string    `json:"customFeedUrl,omitempty"`
	Channel            string    `json:"channel"`
	AuthMode           string    `json:"authMode"`
	BearerToken        string    `json:"bearerToken,omitempty"`
	SecretResource     string    `json:"secretResource,omitempty"`
	LastSequence       uint64    `json:"lastSequence"`
	UpdatedByAccountID string    `json:"updatedByAccountId,omitempty"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

type operationDocument struct {
	OperationID    string     `json:"operationId"`
	Action         string     `json:"action"`
	FromVersion    string     `json:"fromVersion"`
	TargetVersion  string     `json:"targetVersion"`
	Status         string     `json:"status"`
	FailureReason  string     `json:"failureReason,omitempty"`
	ActorAccountID string     `json:"actorAccountId"`
	CreatedAt      time.Time  `json:"createdAt"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
}

type Repository struct {
	handle datastore.Handle
	cipher secretport.EnvelopeCipher
}

func NewRepository(handle datastore.Handle, ciphers ...secretport.EnvelopeCipher) *Repository {
	var c secretport.EnvelopeCipher
	if len(ciphers) > 0 {
		c = ciphers[0]
	}
	return &Repository{handle: handle, cipher: c}
}

func (r *Repository) sealToken(plain string) (string, error) {
	if plain == "" || r.cipher == nil || !r.cipher.Enabled() {
		return plain, nil
	}
	return r.cipher.Encrypt([]byte(plain), []byte(bearerTokenAAD))
}

func (r *Repository) openToken(stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, secretport.EnvelopePrefix) {
		return stored, nil
	}
	if r.cipher == nil {
		return "", secretport.ErrCipherDisabled
	}
	raw, err := r.cipher.Decrypt(stored, []byte(bearerTokenAAD))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// RotateEnvelopes re-wraps persisted update source bearer tokens onto the active KEK.
func (r *Repository) RotateEnvelopes(ctx context.Context) (secretport.RotationResult, error) {
	res := secretport.RotationResult{Target: "systemupdate"}
	if r.cipher == nil || !r.cipher.Enabled() {
		return res, secretport.ErrCipherDisabled
	}
	st, err := r.store()
	if err != nil {
		res.Error = "store_unavailable"
		return res, err
	}
	var doc configDocument
	found, err := st.Collection(ConfigCollection).FindOne(ctx, datastore.Eq("configKey", primaryConfigKey), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		res.Error = "load_failed"
		return res, err
	}
	if !found || doc.BearerToken == "" {
		return res, nil
	}
	res.Scanned = 1
	plain, err := r.openToken(doc.BearerToken)
	if err != nil {
		res.Failed = 1
		res.Error = "decrypt_failed"
		return res, err
	}
	sealed, err := r.sealToken(plain)
	if err != nil {
		res.Failed = 1
		res.Error = "encrypt_failed"
		return res, err
	}
	doc.BearerToken = sealed
	if _, err := st.Collection(ConfigCollection).Replace(ctx, datastore.Eq("configKey", primaryConfigKey), doc, datastore.WithUpsert(true)); err != nil {
		res.Failed = 1
		res.Error = "save_failed"
		return res, err
	}
	res.Rotated = 1
	return res, nil
}

func (r *Repository) store() (datastore.Store, error) {
	if r == nil || r.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return r.handle.Store()
}

func (r *Repository) LoadConfig(ctx context.Context) (control.SourceRecord, bool, error) {
	st, err := r.store()
	if err != nil {
		return control.SourceRecord{}, false, err
	}
	var doc configDocument
	found, err := st.Collection(ConfigCollection).FindOne(ctx, datastore.Eq("configKey", primaryConfigKey), &doc, datastore.WithOnePrimaryRead())
	if err != nil || !found {
		return control.SourceRecord{}, false, err
	}
	plainToken, err := r.openToken(doc.BearerToken)
	if err != nil {
		return control.SourceRecord{}, false, err
	}
	return control.SourceRecord{
		Mode:               doc.Mode,
		CustomFeedURL:      doc.CustomFeedURL,
		Channel:            doc.Channel,
		AuthMode:           doc.AuthMode,
		BearerToken:        plainToken,
		SecretResource:     doc.SecretResource,
		LastSequence:       doc.LastSequence,
		UpdatedByAccountID: doc.UpdatedByAccountID,
		UpdatedAt:          doc.UpdatedAt,
	}, true, nil
}

func (r *Repository) SaveConfig(ctx context.Context, rec control.SourceRecord) error {
	st, err := r.store()
	if err != nil {
		return err
	}
	sealedToken, err := r.sealToken(rec.BearerToken)
	if err != nil {
		return err
	}
	doc := configDocument{
		ConfigKey:          primaryConfigKey,
		Mode:               rec.Mode,
		CustomFeedURL:      rec.CustomFeedURL,
		Channel:            rec.Channel,
		AuthMode:           rec.AuthMode,
		BearerToken:        sealedToken,
		SecretResource:     rec.SecretResource,
		LastSequence:       rec.LastSequence,
		UpdatedByAccountID: rec.UpdatedByAccountID,
		UpdatedAt:          rec.UpdatedAt,
	}
	_, err = st.Collection(ConfigCollection).Replace(ctx, datastore.Eq("configKey", primaryConfigKey), doc, datastore.WithUpsert(true))
	return err
}

func (r *Repository) AdvanceSequenceWatermark(ctx context.Context, seq uint64) error {
	if seq == 0 {
		return nil
	}
	st, err := r.store()
	if err != nil {
		return nil
	}
	_, err = st.Collection(ConfigCollection).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("configKey", primaryConfigKey), datastore.Lt("lastSequence", int64(seq))),
		datastore.NewUpdate().Set("lastSequence", int64(seq)),
	)
	return err
}

func (r *Repository) CreateOperation(ctx context.Context, op control.OperationRecord) error {
	st, err := r.store()
	if err != nil {
		return err
	}
	return st.Collection(OperationsCollection).Insert(ctx, operationDocument{
		OperationID:    op.OperationID,
		Action:         op.Action,
		FromVersion:    op.FromVersion,
		TargetVersion:  op.TargetVersion,
		Status:         op.Status,
		FailureReason:  op.FailureReason,
		ActorAccountID: op.ActorAccountID,
		CreatedAt:      op.CreatedAt,
		CompletedAt:    op.CompletedAt,
	})
}

func (r *Repository) ReconcilePendingOperations(ctx context.Context, activeVersion, rolledBackFrom, failureReason string, transitionAt time.Time) error {
	st, err := r.store()
	if err != nil {
		return nil
	}
	col := st.Collection(OperationsCollection)
	pending, err := datastore.FindAll[operationDocument](ctx, col, datastore.Eq("status", "switching"), datastore.WithLimit(20), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	if transitionAt.IsZero() {
		transitionAt = time.Now().UTC()
	}
	// rtt-guard:bounded bounded by WithLimit(20) on release switch transition
	for _, op := range pending {
		var nextStatus, nextReason string
		switch {
		case rolledBackFrom != "" && op.TargetVersion == rolledBackFrom:
			nextStatus = "rolled_back"
			nextReason = failureReason
		case activeVersion != "" && op.TargetVersion == activeVersion:
			nextStatus = "succeeded"
		default:
			continue
		}
		_, _ = col.UpdateOne(
			ctx,
			datastore.And(datastore.Eq("operationId", op.OperationID), datastore.Eq("status", "switching")),
			datastore.NewUpdate().Set("status", nextStatus).Set("failureReason", nextReason).Set("completedAt", transitionAt),
		)
	}
	return nil
}

func (r *Repository) ListOperations(ctx context.Context, page, pageSize int) ([]control.OperationRecord, int64, error) {
	st, err := r.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(OperationsCollection)
	total, err := col.Count(ctx, datastore.All())
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []control.OperationRecord{}, 0, nil
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[operationDocument](ctx, col, datastore.All(),
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("operationId")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]control.OperationRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, control.OperationRecord{
			OperationID:    d.OperationID,
			Action:         d.Action,
			FromVersion:    d.FromVersion,
			TargetVersion:  d.TargetVersion,
			Status:         d.Status,
			FailureReason:  d.FailureReason,
			ActorAccountID: d.ActorAccountID,
			CreatedAt:      d.CreatedAt,
			CompletedAt:    d.CompletedAt,
		})
	}
	return out, total, nil
}

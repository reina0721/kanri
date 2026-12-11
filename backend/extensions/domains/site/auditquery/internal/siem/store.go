package siem

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID    = "domains.auditquery"
	colSinks   = "audit_siem_sinks"
	colCursors = "audit_siem_cursors"
	colDLQ     = "audit_siem_dlq"

	KindSyslogRFC5424 = "syslog_rfc5424"
	KindCEF           = "cef"
	KindWebhook       = "webhook"
	KindS3Archive     = "s3_archive"
)

var (
	ErrNotFound     = errors.New("siem sink or dlq entry not found")
	ErrInvalidInput = errors.New("invalid siem sink configuration")
	ErrUnavailable  = errors.New("siem store unavailable")
)

type sinkDoc struct {
	SinkID           string   `ds:"sinkId"`
	Name             string   `ds:"name"`
	Kind             string   `ds:"kind"`
	Enabled          bool     `ds:"enabled"`
	Endpoint         string   `ds:"endpoint,omitempty"`
	Protocol         string   `ds:"protocol,omitempty"` // tcp | udp | tcp+tls
	TLSSkipVerify    bool     `ds:"tlsSkipVerify,omitempty"`
	AuthHeaderName   string   `ds:"authHeaderName,omitempty"`
	SecretCiphertext string   `ds:"secretCiphertext,omitempty"`
	BucketPrefix     string   `ds:"bucketPrefix,omitempty"`
	ActionPrefixes   []string `ds:"actionPrefixes,omitempty"`
	CreatedBy        string   `ds:"createdBy"`
	CreatedAt        int64    `ds:"createdAt"`
	UpdatedAt        int64    `ds:"updatedAt"`
}

type cursorDoc struct {
	SinkID          string `ds:"sinkId"`
	LastSeq         int64  `ds:"lastSeq"`
	DeliveredTotal  int64  `ds:"deliveredTotal"`
	FailedTotal     int64  `ds:"failedTotal"`
	LastDeliveredAt int64  `ds:"lastDeliveredAt,omitempty"`
	LastError       string `ds:"lastError,omitempty"`
	UpdatedAt       int64  `ds:"updatedAt"`
}

type dlqDoc struct {
	DLQID       string `ds:"dlqId"`
	SinkID      string `ds:"sinkId"`
	FromSeq     int64  `ds:"fromSeq"`
	ToSeq       int64  `ds:"toSeq"`
	EventCount  int    `ds:"eventCount"`
	PayloadJSON string `ds:"payloadJson"`
	LastError   string `ds:"lastError"`
	Attempts    int    `ds:"attempts"`
	CreatedAt   int64  `ds:"createdAt"`
	UpdatedAt   int64  `ds:"updatedAt"`
}

// Sink is the public administrative view of one SIEM sink (secret is never returned in plaintext).
type Sink struct {
	SinkID          string
	Name            string
	Kind            string
	Enabled         bool
	Endpoint        string
	Protocol        string
	TLSSkipVerify   bool
	AuthHeaderName  string
	HasSecret       bool
	BucketPrefix    string
	ActionPrefixes  []string
	LastSeq         int64
	DeliveredTotal  int64
	FailedTotal     int64
	LastDeliveredAt int64
	LastError       string
	CreatedBy       string
	CreatedAt       int64
	UpdatedAt       int64
}

type CreateSinkInput struct {
	Name           string
	Kind           string
	Enabled        *bool
	Endpoint       string
	Protocol       string
	TLSSkipVerify  bool
	AuthHeaderName string
	Secret         string
	BucketPrefix   string
	ActionPrefixes []string
	ActorAccountID string
}

type UpdateSinkInput struct {
	SinkID         string
	Name           *string
	Enabled        *bool
	Endpoint       *string
	Protocol       *string
	TLSSkipVerify  *bool
	AuthHeaderName *string
	Secret         *string
	ClearSecret    bool
	BucketPrefix   *string
	ActionPrefixes []string
	HasPrefixes    bool
}

type DLQEntry struct {
	DLQID      string
	SinkID     string
	FromSeq    int64
	ToSeq      int64
	EventCount int
	LastError  string
	Attempts   int
	CreatedAt  int64
	UpdatedAt  int64
}

// Schemas declares the collections and indexes owned by domains.auditquery SIEM forwarding.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colSinks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_siem_sink_id", Keys: []datastore.IndexKey{{Field: "sinkId"}}, Unique: true},
			},
		},
		{
			Collection: colCursors,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_siem_cursor_sink", Keys: []datastore.IndexKey{{Field: "sinkId"}}, Unique: true},
			},
		},
		{
			Collection: colDLQ,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_siem_dlq_id", Keys: []datastore.IndexKey{{Field: "dlqId"}}, Unique: true},
				{Name: "idx_siem_dlq_sink_created", Keys: []datastore.IndexKey{{Field: "sinkId"}, {Field: "createdAt", Desc: true}}},
			},
		},
	}
}

// Descriptor registers domains.auditquery SIEM metadata on the default Data datastore role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "site",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colSinks, colCursors, colDLQ},
		Order:       52,
	}.WithSchemas(Schemas(), nil)
}

func validKind(k string) bool {
	switch k {
	case KindSyslogRFC5424, KindCEF, KindWebhook, KindS3Archive:
		return true
	default:
		return false
	}
}

func validateSinkFields(kind, endpoint, protocol, prefix string) error {
	if !validKind(kind) {
		return ErrInvalidInput
	}
	switch kind {
	case KindSyslogRFC5424, KindCEF:
		if strings.TrimSpace(endpoint) == "" {
			return ErrInvalidInput
		}
		p := strings.ToLower(strings.TrimSpace(protocol))
		if p != "" && p != "tcp" && p != "udp" && p != "tcp+tls" {
			return ErrInvalidInput
		}
	case KindWebhook:
		u, err := url.Parse(strings.TrimSpace(endpoint))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return ErrInvalidInput
		}
	case KindS3Archive:
		if strings.Contains(prefix, "..") {
			return ErrInvalidInput
		}
	}
	return nil
}

func (f *Forwarder) encryptSecret(_ context.Context, sinkID, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if f.cipher == nil || !f.cipher.Enabled() {
		return plain, nil
	}
	return f.cipher.Encrypt([]byte(plain), []byte("siem_sink:"+sinkID))
}

func (f *Forwarder) decryptSecret(_ context.Context, sinkID, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if f.cipher == nil {
		return stored, nil
	}
	plain, err := f.cipher.Decrypt(stored, []byte("siem_sink:"+sinkID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func toSinkView(d sinkDoc, cur *cursorDoc) Sink {
	prefixes := d.ActionPrefixes
	if prefixes == nil {
		prefixes = []string{}
	}
	out := Sink{
		SinkID:         d.SinkID,
		Name:           d.Name,
		Kind:           d.Kind,
		Enabled:        d.Enabled,
		Endpoint:       d.Endpoint,
		Protocol:       d.Protocol,
		TLSSkipVerify:  d.TLSSkipVerify,
		AuthHeaderName: d.AuthHeaderName,
		HasSecret:      strings.TrimSpace(d.SecretCiphertext) != "",
		BucketPrefix:   d.BucketPrefix,
		ActionPrefixes: prefixes,
		CreatedBy:      d.CreatedBy,
		CreatedAt:      d.CreatedAt,
		UpdatedAt:      d.UpdatedAt,
	}
	if cur != nil {
		out.LastSeq = cur.LastSeq
		out.DeliveredTotal = cur.DeliveredTotal
		out.FailedTotal = cur.FailedTotal
		out.LastDeliveredAt = cur.LastDeliveredAt
		out.LastError = cur.LastError
	}
	return out
}

func (f *Forwarder) store() (datastore.Store, error) {
	if f == nil || f.handle == nil {
		return nil, ErrUnavailable
	}
	return f.handle.Store()
}

func (f *Forwarder) ListSinks(ctx context.Context) ([]Sink, error) {
	st, err := f.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[sinkDoc](ctx, st.Collection(colSinks), datastore.All(), datastore.WithSort(datastore.Asc("createdAt")))
	if err != nil {
		return nil, err
	}
	cursors, _ := datastore.FindAll[cursorDoc](ctx, st.Collection(colCursors), datastore.All())
	curMap := make(map[string]*cursorDoc, len(cursors))
	for i := range cursors {
		c := cursors[i]
		curMap[c.SinkID] = &c
	}
	out := make([]Sink, 0, len(docs))
	for _, d := range docs {
		out = append(out, toSinkView(d, curMap[d.SinkID]))
	}
	return out, nil
}

func (f *Forwarder) CreateSink(ctx context.Context, in CreateSinkInput) (Sink, error) {
	name := strings.TrimSpace(in.Name)
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	endpoint := strings.TrimSpace(in.Endpoint)
	protocol := strings.ToLower(strings.TrimSpace(in.Protocol))
	prefix := strings.Trim(strings.TrimSpace(in.BucketPrefix), "/")
	if name == "" || len(name) > 120 {
		return Sink{}, ErrInvalidInput
	}
	if (kind == KindSyslogRFC5424 || kind == KindCEF) && protocol == "" {
		protocol = "tcp+tls"
	}
	if err := validateSinkFields(kind, endpoint, protocol, prefix); err != nil {
		return Sink{}, err
	}
	st, err := f.store()
	if err != nil {
		return Sink{}, err
	}
	now := clock.Now(f.clock).UnixMilli()
	sinkID, err := newUUIDv7(time.UnixMilli(now))
	if err != nil {
		return Sink{}, err
	}
	encSecret, err := f.encryptSecret(ctx, sinkID, strings.TrimSpace(in.Secret))
	if err != nil {
		return Sink{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	doc := sinkDoc{
		SinkID:           sinkID,
		Name:             name,
		Kind:             kind,
		Enabled:          enabled,
		Endpoint:         endpoint,
		Protocol:         protocol,
		TLSSkipVerify:    in.TLSSkipVerify,
		AuthHeaderName:   strings.TrimSpace(in.AuthHeaderName),
		SecretCiphertext: encSecret,
		BucketPrefix:     prefix,
		ActionPrefixes:   cleanPrefixes(in.ActionPrefixes),
		CreatedBy:        in.ActorAccountID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := st.Collection(colSinks).Insert(ctx, doc); err != nil {
		return Sink{}, err
	}
	f.Wake()
	return toSinkView(doc, nil), nil
}

func (f *Forwarder) UpdateSink(ctx context.Context, in UpdateSinkInput) (Sink, error) {
	st, err := f.store()
	if err != nil {
		return Sink{}, err
	}
	var existing sinkDoc
	found, err := st.Collection(colSinks).FindOne(ctx, datastore.Eq("sinkId", strings.TrimSpace(in.SinkID)), &existing)
	if err != nil {
		return Sink{}, err
	}
	if !found {
		return Sink{}, ErrNotFound
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			return Sink{}, ErrInvalidInput
		}
		existing.Name = n
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.Endpoint != nil {
		existing.Endpoint = strings.TrimSpace(*in.Endpoint)
	}
	if in.Protocol != nil {
		existing.Protocol = strings.ToLower(strings.TrimSpace(*in.Protocol))
	}
	if in.TLSSkipVerify != nil {
		existing.TLSSkipVerify = *in.TLSSkipVerify
	}
	if in.AuthHeaderName != nil {
		existing.AuthHeaderName = strings.TrimSpace(*in.AuthHeaderName)
	}
	if in.BucketPrefix != nil {
		existing.BucketPrefix = strings.Trim(strings.TrimSpace(*in.BucketPrefix), "/")
	}
	if in.HasPrefixes {
		existing.ActionPrefixes = cleanPrefixes(in.ActionPrefixes)
	}
	if in.ClearSecret {
		existing.SecretCiphertext = ""
	} else if in.Secret != nil {
		enc, encErr := f.encryptSecret(ctx, existing.SinkID, strings.TrimSpace(*in.Secret))
		if encErr != nil {
			return Sink{}, encErr
		}
		existing.SecretCiphertext = enc
	}
	if err := validateSinkFields(existing.Kind, existing.Endpoint, existing.Protocol, existing.BucketPrefix); err != nil {
		return Sink{}, err
	}
	existing.UpdatedAt = clock.Now(f.clock).UnixMilli()
	if _, err := st.Collection(colSinks).Replace(ctx, datastore.Eq("sinkId", existing.SinkID), existing); err != nil {
		return Sink{}, err
	}
	var cur cursorDoc
	hasCur, _ := st.Collection(colCursors).FindOne(ctx, datastore.Eq("sinkId", existing.SinkID), &cur)
	f.Wake()
	if hasCur {
		return toSinkView(existing, &cur), nil
	}
	return toSinkView(existing, nil), nil
}

func (f *Forwarder) DeleteSink(ctx context.Context, sinkID string) error {
	st, err := f.store()
	if err != nil {
		return err
	}
	id := strings.TrimSpace(sinkID)
	deleted, err := st.Collection(colSinks).DeleteOne(ctx, datastore.Eq("sinkId", id))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	// Best-effort cleanup of cursor and DLQ entries for the deleted sink.
	_, _ = st.Collection(colCursors).DeleteOne(ctx, datastore.Eq("sinkId", id))
	_, _ = st.Collection(colDLQ).DeleteMany(ctx, datastore.Eq("sinkId", id))
	return nil
}

func (f *Forwarder) ListDLQ(ctx context.Context, sinkID string, limit int) ([]DLQEntry, error) {
	st, err := f.store()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	filter := datastore.All()
	if s := strings.TrimSpace(sinkID); s != "" {
		filter = datastore.Eq("sinkId", s)
	}
	docs, err := datastore.FindAll[dlqDoc](ctx, st.Collection(colDLQ), filter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]DLQEntry, 0, len(docs))
	for _, d := range docs {
		out = append(out, DLQEntry{
			DLQID:      d.DLQID,
			SinkID:     d.SinkID,
			FromSeq:    d.FromSeq,
			ToSeq:      d.ToSeq,
			EventCount: d.EventCount,
			LastError:  d.LastError,
			Attempts:   d.Attempts,
			CreatedAt:  d.CreatedAt,
			UpdatedAt:  d.UpdatedAt,
		})
	}
	return out, nil
}

// RotateEnvelopes re-encrypts persisted SIEM sink credentials under the active master key.
func (f *Forwarder) RotateEnvelopes(ctx context.Context) (secretport.RotationResult, error) {
	res := secretport.RotationResult{Target: "auditquery-siem"}
	if f == nil || f.cipher == nil || !f.cipher.Enabled() {
		return res, nil
	}
	st, err := f.store()
	if err != nil {
		return res, err
	}
	sinks, err := datastore.FindAll[sinkDoc](ctx, st.Collection(colSinks), datastore.All())
	if err != nil {
		return res, err
	}
	// rtt-guard:bounded operator-triggered key rotation over small SIEM sink inventory
	for _, sk := range sinks {
		if strings.TrimSpace(sk.SecretCiphertext) == "" {
			continue
		}
		res.Scanned++
		aad := []byte("siem_sink:" + sk.SinkID)
		next, changed, err := f.cipher.Rewrap(sk.SecretCiphertext, aad)
		if err != nil {
			res.Failed++
			res.Error = "rewrap_failed"
			continue
		}
		if !changed {
			continue
		}
		if _, err := st.Collection(colSinks).UpdateOne(ctx, datastore.Eq("sinkId", sk.SinkID),
			datastore.NewUpdate().Set("secretCiphertext", next),
		); err != nil {
			res.Failed++
			res.Error = "persist_failed"
			continue
		}
		res.Rotated++
	}
	return res, nil
}

// Rotator wraps Forwarder as a secrets.EnvelopeRotator contributor.
func (f *Forwarder) Rotator() secretport.EnvelopeRotator {
	return secretport.EnvelopeRotator{
		ID: "auditquery-siem",
		Rotate: func(ctx context.Context) (secretport.RotationResult, error) {
			return f.RotateEnvelopes(ctx)
		},
	}
}

func cleanPrefixes(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func newUUIDv7(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}

package siem

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/RackSec/srslog"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// WebhookSender abstracts SSRF-safe JSON webhook delivery (implemented under internal/http/outbound).
type WebhookSender interface {
	PostJSON(ctx context.Context, endpoint string, body []byte, headers map[string]string) error
}

type Deps struct {
	Handle     datastore.Handle
	Reader     audit.Reader
	Objects    objectstore.Router
	Webhook    WebhookSender
	Cipher     secretport.EnvelopeCipher
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Logger     *slog.Logger
}

type Forwarder struct {
	handle     datastore.Handle
	reader     audit.Reader
	objects    objectstore.Router
	webhook    WebhookSender
	cipher     secretport.EnvelopeCipher
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
	logger     *slog.Logger
	wake       chan struct{}
}

func NewForwarder(d Deps) *Forwarder {
	return &Forwarder{
		handle:     d.Handle,
		reader:     d.Reader,
		objects:    d.Objects,
		webhook:    d.Webhook,
		cipher:     d.Cipher,
		runtimeCfg: d.RuntimeCfg,
		clock:      d.Clock,
		logger:     d.Logger,
		wake:       make(chan struct{}, 1),
	}
}

func (f *Forwarder) Wake() {
	if f == nil || f.wake == nil {
		return
	}
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// Unit returns the supervised host.Unit running the decoupled SIEM forwarder loop.
func (f *Forwarder) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
			if tasks == nil {
				return nil
			}
			return tasks.Go("audit-siem-forwarder", false, f.Run)
		},
	}
}

func (f *Forwarder) Run(ctx context.Context) error {
	for {
		cfg := policy.LoadSIEM(ctx, f.runtimeCfg)
		if cfg.Enabled {
			if err := f.RunOnce(ctx); err != nil && f.logger != nil && ctx.Err() == nil {
				f.logger.WarnContext(ctx, "audit siem forwarding cycle failed", slog.String("error", err.Error()))
			}
		}
		interval := time.Duration(cfg.PollIntervalSeconds) * time.Second
		if interval < 2*time.Second {
			interval = 10 * time.Second
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-f.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// RunOnce executes one forwarding sweep across all enabled SIEM sinks.
func (f *Forwarder) RunOnce(ctx context.Context) error {
	tailer, ok := f.reader.(audit.ChainTailer)
	if !ok || tailer == nil {
		return nil
	}
	st, err := f.store()
	if err != nil {
		return err
	}
	cfg := policy.LoadSIEM(ctx, f.runtimeCfg)
	sinks, err := datastore.FindAll[sinkDoc](ctx, st.Collection(colSinks), datastore.Eq("enabled", true))
	if err != nil || len(sinks) == 0 {
		return err
	}

	var firstErr error
	for _, sk := range sinks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := f.processSink(ctx, st, tailer, sk, cfg); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (f *Forwarder) processSink(ctx context.Context, st datastore.Store, tailer audit.ChainTailer, sk sinkDoc, cfg policy.SIEMConfig) error {
	curCol := st.Collection(colCursors)
	var cur cursorDoc
	found, err := curCol.FindOne(ctx, datastore.Eq("sinkId", sk.SinkID), &cur)
	if err != nil {
		return err
	}
	if !found {
		cur = cursorDoc{SinkID: sk.SinkID}
	}

	facts, err := tailer.TailAfterSeq(ctx, audit.DefaultChainStream, cur.LastSeq, cfg.BatchSize)
	if err != nil || len(facts) == 0 {
		return err
	}
	lastSeq := facts[len(facts)-1].ChainSeq
	filtered := filterFactsByPrefix(facts, sk.ActionPrefixes)
	now := clock.Now(f.clock).UnixMilli()

	if len(filtered) == 0 {
		cur.LastSeq = lastSeq
		cur.UpdatedAt = now
		_, uErr := curCol.Replace(ctx, datastore.Eq("sinkId", sk.SinkID), cur, datastore.WithUpsert(true))
		return uErr
	}

	var delivErr error
	attempts := max(cfg.MaxRetries+1, 1)
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		delivErr = f.deliverBatch(ctx, sk, filtered)
		if delivErr == nil {
			break
		}
		if i+1 < attempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(i+1) * 200 * time.Millisecond):
			}
		}
	}

	if delivErr == nil {
		cur.LastSeq = lastSeq
		cur.DeliveredTotal += int64(len(filtered))
		cur.LastDeliveredAt = now
		cur.LastError = ""
		cur.UpdatedAt = now
		_, uErr := curCol.Replace(ctx, datastore.Eq("sinkId", sk.SinkID), cur, datastore.WithUpsert(true))
		return uErr
	}

	// Exhausted retries: persist dead-letter batch BEFORE advancing cursor so a transient DB
	// error never silently drops audit events from both SIEM and DLQ.
	payload, marshalErr := json.Marshal(filtered)
	if marshalErr != nil {
		return fmt.Errorf("siem dlq marshal: %w (delivery: %v)", marshalErr, delivErr)
	}
	dlqID, idErr := newUUIDv7(time.UnixMilli(now))
	if idErr != nil {
		return fmt.Errorf("siem dlq id: %w (delivery: %v)", idErr, delivErr)
	}
	if dlqErr := st.Collection(colDLQ).Insert(ctx, dlqDoc{
		DLQID:       dlqID,
		SinkID:      sk.SinkID,
		FromSeq:     filtered[0].ChainSeq,
		ToSeq:       filtered[len(filtered)-1].ChainSeq,
		EventCount:  len(filtered),
		PayloadJSON: string(payload),
		LastError:   truncateErr(delivErr.Error()),
		Attempts:    attempts,
		CreatedAt:   now,
		UpdatedAt:   now,
	}); dlqErr != nil {
		return fmt.Errorf("siem dlq insert failed (cursor preserved for retry): %w (delivery: %v)", dlqErr, delivErr)
	}
	cur.LastSeq = lastSeq
	cur.FailedTotal += int64(len(filtered))
	cur.LastError = truncateErr(delivErr.Error())
	cur.UpdatedAt = now
	if _, curErr := curCol.Replace(ctx, datastore.Eq("sinkId", sk.SinkID), cur, datastore.WithUpsert(true)); curErr != nil {
		return fmt.Errorf("siem cursor update after dlq: %w (delivery: %v)", curErr, delivErr)
	}
	return delivErr
}

// TestSink sends a synthetic audit probe event to verify connectivity and credentials.
func (f *Forwarder) TestSink(ctx context.Context, sinkID string) error {
	st, err := f.store()
	if err != nil {
		return err
	}
	var sk sinkDoc
	found, err := st.Collection(colSinks).FindOne(ctx, datastore.Eq("sinkId", strings.TrimSpace(sinkID)), &sk)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	probe := audit.Fact{
		ID:            "00000000000000000000000000000001",
		CorrelationID: "00000000000000000000000000000001",
		Action:        "auditquery.siem.test",
		Outcome:       string(audit.Succeeded),
		OccurredAt:    clock.Now(f.clock).UTC(),
		ChainStream:   audit.DefaultChainStream,
		ChainSeq:      0,
		HashVersion:   audit.CurrentHashVersion,
	}
	return f.deliverBatch(ctx, sk, []audit.Fact{probe})
}

// RetryDLQ re-attempts delivery of one dead-letter batch and removes it on success.
func (f *Forwarder) RetryDLQ(ctx context.Context, dlqID string) error {
	st, err := f.store()
	if err != nil {
		return err
	}
	id := strings.TrimSpace(dlqID)
	var item dlqDoc
	found, err := st.Collection(colDLQ).FindOne(ctx, datastore.Eq("dlqId", id), &item)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	var sk sinkDoc
	skFound, err := st.Collection(colSinks).FindOne(ctx, datastore.Eq("sinkId", item.SinkID), &sk)
	if err != nil {
		return err
	}
	if !skFound {
		return ErrNotFound
	}
	var facts []audit.Fact
	if err := json.Unmarshal([]byte(item.PayloadJSON), &facts); err != nil {
		return err
	}
	now := clock.Now(f.clock).UnixMilli()
	if err := f.deliverBatch(ctx, sk, facts); err != nil {
		// Best-effort DLQ failure metadata update.
		_, _ = st.Collection(colDLQ).UpdateOne(ctx, datastore.Eq("dlqId", id),
			datastore.NewUpdate().Inc("attempts", int64(1)).Set("lastError", truncateErr(err.Error())).Set("updatedAt", now),
		)
		return err
	}
	if _, err := st.Collection(colDLQ).DeleteOne(ctx, datastore.Eq("dlqId", id)); err != nil {
		return err
	}
	// Best-effort delivered counter increment on retry success.
	_, _ = st.Collection(colCursors).UpdateOne(ctx, datastore.Eq("sinkId", sk.SinkID),
		datastore.NewUpdate().Inc("deliveredTotal", int64(len(facts))).Set("lastDeliveredAt", now).Set("lastError", "").Set("updatedAt", now),
	)
	return nil
}

func (f *Forwarder) deliverBatch(ctx context.Context, sk sinkDoc, facts []audit.Fact) error {
	if len(facts) == 0 {
		return nil
	}
	secret, err := f.decryptSecret(ctx, sk.SinkID, sk.SecretCiphertext)
	if err != nil {
		return fmt.Errorf("decrypt siem secret: %w", err)
	}
	switch sk.Kind {
	case KindSyslogRFC5424, KindCEF:
		return f.deliverSyslog(sk, facts)
	case KindWebhook:
		return f.deliverWebhook(ctx, sk, secret, facts)
	case KindS3Archive:
		return f.deliverS3Archive(ctx, sk, facts)
	default:
		return ErrInvalidInput
	}
}

func (f *Forwarder) deliverSyslog(sk sinkDoc, facts []audit.Fact) error {
	proto := strings.ToLower(strings.TrimSpace(sk.Protocol))
	if proto == "" {
		proto = "tcp+tls"
	}
	var (
		w   *srslog.Writer
		err error
	)
	if proto == "tcp+tls" {
		tlsCfg := &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: sk.TLSSkipVerify,
		}
		w, err = srslog.DialWithTLSConfig(proto, sk.Endpoint, srslog.LOG_AUTHPRIV|srslog.LOG_INFO, "kanri", tlsCfg)
	} else {
		w, err = srslog.Dial(proto, sk.Endpoint, srslog.LOG_AUTHPRIV|srslog.LOG_INFO, "kanri")
	}
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort socket teardown after batch transmission.
		_ = w.Close()
	}()
	// Pass pre-formatted RFC 5424 / CEF strings verbatim through srslog transport & framer.
	w.SetFormatter(func(_ srslog.Priority, _, _, content string) string {
		return content
	})
	if proto == "tcp+tls" {
		w.SetFramer(srslog.RFC5425MessageLengthFramer)
	}
	for _, fact := range facts {
		var line string
		if sk.Kind == KindCEF {
			line = FormatCEF(fact)
		} else {
			line = FormatRFC5424(fact, "")
		}
		if _, err := w.Write([]byte(line)); err != nil {
			return err
		}
	}
	return nil
}

type siemEventRecord struct {
	ID            string `json:"id"`
	CorrelationID string `json:"correlationId"`
	Action        string `json:"action"`
	Actor         string `json:"actor,omitempty"`
	Object        string `json:"object,omitempty"`
	Outcome       string `json:"outcome"`
	OccurredAt    string `json:"occurredAt"`
	ChainStream   string `json:"chainStream,omitempty"`
	ChainSeq      int64  `json:"chainSeq,omitempty"`
	PrevHash      string `json:"prevHash,omitempty"`
	EntryHash     string `json:"entryHash,omitempty"`
}

func (f *Forwarder) deliverWebhook(ctx context.Context, sk sinkDoc, secret string, facts []audit.Fact) error {
	if f.webhook == nil {
		return errors.New("outbound webhook sender unavailable")
	}
	items := make([]siemEventRecord, 0, len(facts))
	for _, fact := range facts {
		items = append(items, siemEventRecord{
			ID:            fact.ID,
			CorrelationID: fact.CorrelationID,
			Action:        fact.Action,
			Actor:         fact.Actor,
			Object:        fact.Object,
			Outcome:       fact.Outcome,
			OccurredAt:    fact.OccurredAt.UTC().Format(time.RFC3339Nano),
			ChainStream:   fact.ChainStream,
			ChainSeq:      fact.ChainSeq,
			PrevHash:      fact.PrevHash,
			EntryHash:     fact.EntryHash,
		})
	}
	body, err := json.Marshal(map[string]any{
		"source": "kanri.audit",
		"sentAt": clock.Now(f.clock).UTC().Format(time.RFC3339),
		"count":  len(items),
		"events": items,
	})
	if err != nil {
		return err
	}
	headers := make(map[string]string, 2)
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		headers["X-Kanri-Signature-256"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if hdr := strings.TrimSpace(sk.AuthHeaderName); hdr != "" {
			headers[hdr] = secret
		}
	}
	return f.webhook.PostJSON(ctx, sk.Endpoint, body, headers)
}

func (f *Forwarder) deliverS3Archive(ctx context.Context, sk sinkDoc, facts []audit.Fact) error {
	if f.objects == nil {
		return errors.New("object storage router unavailable for s3 archive")
	}
	objStore, err := f.objects.For(OwnerID)
	if err != nil || objStore == nil {
		objStore, err = f.objects.For("domains.blobs")
		if err != nil || objStore == nil {
			return fmt.Errorf("resolve object store for s3 archive: %w", err)
		}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	for _, fact := range facts {
		line, mErr := json.Marshal(siemEventRecord{
			ID:            fact.ID,
			CorrelationID: fact.CorrelationID,
			Action:        fact.Action,
			Actor:         fact.Actor,
			Object:        fact.Object,
			Outcome:       fact.Outcome,
			OccurredAt:    fact.OccurredAt.UTC().Format(time.RFC3339Nano),
			ChainStream:   fact.ChainStream,
			ChainSeq:      fact.ChainSeq,
			PrevHash:      fact.PrevHash,
			EntryHash:     fact.EntryHash,
		})
		if mErr != nil {
			_ = gz.Close() // Cleanup gzip writer on marshal error.
			return mErr
		}
		if _, wErr := gz.Write(append(line, '\n')); wErr != nil {
			_ = gz.Close() // Cleanup gzip writer on write error.
			return wErr
		}
	}
	if err := gz.Close(); err != nil {
		return err
	}
	now := clock.Now(f.clock).UTC()
	prefix := strings.Trim(sk.BucketPrefix, "/")
	if prefix == "" {
		prefix = "audit-siem"
	}
	fromSeq := facts[0].ChainSeq
	toSeq := facts[len(facts)-1].ChainSeq
	key := fmt.Sprintf("%s/%s/%04d/%02d/%02d/seq-%d-%d-%d.ndjson.gz",
		prefix, sk.SinkID, now.Year(), int(now.Month()), now.Day(), fromSeq, toSeq, now.UnixMilli())
	_, err = objStore.PutObject(ctx, objectstore.PutInput{
		Key:         key,
		Body:        bytes.NewReader(buf.Bytes()),
		Size:        int64(buf.Len()),
		ContentType: "application/gzip",
	})
	return err
}

func filterFactsByPrefix(facts []audit.Fact, prefixes []string) []audit.Fact {
	if len(prefixes) == 0 {
		return facts
	}
	out := make([]audit.Fact, 0, len(facts))
	for _, f := range facts {
		for _, p := range prefixes {
			if strings.HasPrefix(f.Action, p) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

func truncateErr(s string) string {
	if len(s) > 400 {
		return s[:400]
	}
	return s
}

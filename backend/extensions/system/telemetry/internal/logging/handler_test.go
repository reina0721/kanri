package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

type trap struct{ calls *atomic.Int32 }

func (p trap) LogValue() slog.Value { p.calls.Add(1); panic("fixture-secret-value") }
func (p trap) Error() string        { p.calls.Add(1); return "fixture-secret-value" }
func (p trap) MarshalJSON() ([]byte, error) {
	p.calls.Add(1)
	return nil, errors.New("fixture-secret-value")
}

func records(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(buffer.Bytes()))
	var rows []map[string]any
	for decoder.More() {
		var row map[string]any
		if err := decoder.Decode(&row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestFinalOutputFiltersFreeTextGroupsAndArbitraryValues(t *testing.T) {
	const secret = "fixture-secret-value"
	var buffer bytes.Buffer
	var calls atomic.Int32
	value := trap{&calls}
	log := New(&buffer, slog.LevelDebug).Logger()
	scoped := log.With("method", "GET", "cookie", secret, slog.Any("address", value))
	scoped.Info("http request", "path", "/"+secret, "status", 200, "duration", time.Second, "address", "127.0.0.1:8765",
		"status", value, "method", value, slog.Group("private-"+secret, slog.String("method", secret)), slog.Any("error", value),
		slog.Group("", slog.Int("status", 201)), slog.String("correlation_id", secret), slog.Any("request", map[string]string{"token": secret}))
	scoped.WithGroup(secret).With("status", 499).Error("request panicked", "method", secret)
	scoped.Error(strings.Repeat(secret, 100), "method", "GET", "error", value, secret, secret)
	scoped.Info("HTTP listening", "address", "https://name:"+secret+"@host:80/", "tls", true)
	scoped.Info("HTTP listening", "address", "[fe80::1%"+secret+"]:243", "tls", false)
	scoped.Info("http request", "method", secret, "duration", -time.Second, "status", 700)
	scoped.Error("HTTP handlers still running after drain", "count", 3, "error", value)
	if bytes.Contains(buffer.Bytes(), []byte(secret)) || calls.Load() != 0 {
		t.Fatal("unsafe text was serialized or its user-defined method was called")
	}
	rows := records(t, &buffer)
	if len(rows) != 7 {
		t.Fatal("unexpected record count", len(rows))
	}
	if rows[0]["method"] != "GET" || rows[0]["status"] != float64(201) || rows[0]["duration"] != float64(time.Second) || rows[0]["address"] != nil || rows[0]["category"] != "access" {
		t.Fatal(rows[0])
	}
	if rows[1]["method"] != "GET" || rows[1]["status"] != nil || rows[1]["category"] != "fault" {
		t.Fatal(rows[1])
	}
	if rows[2]["msg"] != "unclassified event" || rows[2]["method"] != nil {
		t.Fatal(rows[2])
	}
	if rows[3]["tls"] != true || rows[3]["address"] != nil || rows[4]["address"] != "[fe80::1]:243" {
		t.Fatal("bound address filtration")
	}
	if rows[5]["method"] != "OTHER" || rows[5]["status"] != nil || rows[5]["duration"] != nil {
		t.Fatal(rows[5])
	}
	if rows[6]["count"] != float64(3) {
		t.Fatal(rows[6])
	}
}

func TestContextUsesOnlyFrozenInstanceLabelsAndValidIDs(t *testing.T) {
	const id = "00000000000000000000000000001a2b"
	const trace = "fedcba9876543210fedcba9876543210"
	var first, other bytes.Buffer
	o := New(&first, slog.LevelInfo)
	log := o.Logger()
	reg := log.Handler().(interface{ RegisterOperations([]operation.Info) error })
	declared := []operation.Info{{Owner: "catalog", Name: "GET /search/{id}"}, {Owner: "unsafe", Name: "GET /x?secret=fixture"}}
	if err := reg.RegisterOperations(declared); err != nil {
		t.Fatal(err)
	}
	ctx := operation.With(t.Context(), operation.Info{Owner: declared[0].Owner, Name: declared[0].Name, CorrelationID: id, TraceLink: trace})
	declared[0].Name = "GET /raw/fixture"
	if err := reg.RegisterOperations(declared); err == nil {
		t.Fatal("operation registration was not frozen")
	}
	log.InfoContext(ctx, "http request", "owner", "fixture", "operation", "fixture", "correlation_id", trace)
	New(&other, slog.LevelInfo).Logger().InfoContext(ctx, "http request")
	log.InfoContext(operation.With(ctx, operation.Info{Owner: "catalog", Name: declared[0].Name, CorrelationID: "fixture", TraceLink: strings.Repeat("0", 32)}), "request panicked")
	log.InfoContext(operation.With(ctx, declared[1]), "http request")
	if strings.Contains(first.String(), "fixture") {
		t.Fatal("untrusted operation or caller-supplied attribute escaped")
	}
	a, b := records(t, &first), records(t, &other)
	if a[0]["owner"] != "catalog" || a[0]["operation"] != "GET /search/{id}" || a[0]["correlation_id"] != id || a[0]["trace_id"] != trace {
		t.Fatal(a[0])
	}
	if b[0]["owner"] != nil || b[0]["operation"] != nil || b[0]["correlation_id"] != id || a[1]["correlation_id"] != nil || a[1]["trace_id"] != nil || a[2]["owner"] != nil {
		t.Fatal("instance or context state leaked")
	}
}

func TestVerificationExpiryCopyWarningsAdmitNoFields(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelWarn).Logger().With("address", "127.0.0.1:9876", "count", 13)
	msgs := []string{"general verification email expiry copy mismatch", "two-factor verification email expiry copy mismatch"}
	for _, msg := range msgs {
		log.WarnContext(t.Context(), msg, "method", "POST", "ttl", "fixture-private-duration", "duration", time.Second)
	}
	rows := records(t, &buf)
	if len(rows) != len(msgs) {
		t.Fatal("configuration warning lost")
	}
	for i, r := range rows {
		if r["msg"] != msgs[i] || r["level"] != "WARN" || r["category"] != "configuration" || len(r) != 4 {
			t.Fatal("expected only timestamp, level, static message and category")
		}
	}
}

func TestBoundedAttrsAndSynchronousInstanceLevel(t *testing.T) {
	var b, other bytes.Buffer
	o := New(&b, slog.LevelError)
	log := o.Logger()
	derived := log.With("method", "POST")
	log.Info("HTTP listening", "address", "127.0.0.1:56432")
	if b.Len() != 0 {
		t.Fatal("unexpected log before level change")
	}
	if err := o.SetLevel(slog.LevelInfo); err != nil {
		t.Fatal(err)
	}
	if err := o.SetLevel(slog.Level(15)); err == nil {
		t.Fatal("unrecognized level allowed")
	}
	derived.Info("HTTP listening", "address", "127.0.0.1:56432", "tls", true)
	if row := records(t, &b)[0]; row["address"] != "127.0.0.1:56432" || row["tls"] != true {
		t.Fatal("listener was not synchronously discoverable")
	}
	if New(&other, slog.LevelError).Logger().Enabled(t.Context(), slog.LevelInfo) {
		t.Fatal("level leaked across outputs")
	}
	b.Reset()
	attrs := make([]slog.Attr, maxAttrs+1)
	for i := range attrs {
		attrs[i] = slog.String("unsupported", "fixture-secret-value")
	}
	attrs[maxAttrs] = slog.Int("status", 400)
	deep := slog.Int("status", 403)
	for range 32 {
		deep = slog.GroupAttrs("", deep)
	}
	derived.LogAttrs(t.Context(), slog.LevelInfo, "http request", attrs...)
	derived.LogAttrs(t.Context(), slog.LevelInfo, "http request", deep)
	for _, r := range records(t, &b) {
		if r["method"] != "POST" || r["status"] != nil {
			t.Fatal("attribute budget or bound fields changed")
		}
	}
}

func TestConcurrentLevelAndWrites(t *testing.T) {
	var b bytes.Buffer
	o := New(&b, slog.LevelInfo)
	log := o.Logger()
	var workers sync.WaitGroup
	for i := range 16 {
		workers.Go(func() {
			ctx := operation.With(context.Background(), operation.Info{CorrelationID: fmt.Sprintf("%032x", i+1)})
			for range 20 {
				if err := o.SetLevel(slog.LevelWarn); err != nil {
					t.Error(err)
					return
				}
				log.WarnContext(ctx, "http request", "method", "GET", "status", 200)
			}
		})
	}
	workers.Wait()
	rows := records(t, &b)
	if len(rows) != 320 {
		t.Fatal("lost complete writes", len(rows))
	}
	for _, r := range rows {
		if r["correlation_id"] == nil || r["status"] != float64(200) {
			t.Fatal("interleaved or lost context")
		}
	}
}
func TestSetupFailureAdmitsOnlyStageClassificationAndBudget(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelInfo).Logger()
	log.Error("setup activation failed", "stage", "bootstrap", "reason", "setup.timeout", "timeoutSeconds", 420.5, "target", "fixture-secret", "error", "fixture-secret")
	log.Error("setup activation failed", "stage", "fixture-secret", "reason", "fixture-secret", "timeoutSeconds", math.Inf(1))
	log.Error("http request", "stage", "bootstrap", "reason", "setup.timeout", "timeoutSeconds", 420.5)
	rows := records(t, &buf)
	if len(rows) != 3 || rows[0]["msg"] != "setup activation failed" || rows[0]["category"] != "configuration" || rows[0]["stage"] != "bootstrap" || rows[0]["reason"] != "setup.timeout" || rows[0]["timeoutSeconds"] != 420.5 {
		t.Fatal(rows)
	}
	if strings.Contains(buf.String(), "fixture-secret") || rows[0]["target"] != nil || rows[1]["stage"] != nil || rows[1]["reason"] != nil || rows[1]["timeoutSeconds"] != nil || rows[2]["stage"] != nil || rows[2]["reason"] != nil || rows[2]["timeoutSeconds"] != nil {
		t.Fatal("unexpected setup diagnostic data", rows)
	}
}

package webhooks_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	swh "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

type runtimeSettings string

func (v runtimeSettings) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	return []byte(v), 1, namespace == "integrations.webhooks", nil
}

type sendFunc func(*http.Request, []string, bool) (*http.Response, error)

func (f sendFunc) DoWithPolicy(r *http.Request, cidrs []string, allowHTTP bool) (*http.Response, error) {
	return f(r, cidrs, allowHTTP)
}

type observedBody struct {
	*strings.Reader
	closed bool
}

func (b *observedBody) Close() error {
	b.closed = true
	return nil
}

func TestSignedDeliveryJobRetryAndRedelivery(t *testing.T) {
	ctx := t.Context()
	actor := api.Actor{AccountID: "admin", SuperAdmin: true}
	const target = "https://subscriber.example/webhook"
	const remoteError = "non-2xx response status 503"
	excerpt := strings.Repeat("x", 512)
	var secret, sentID, sentPayload string
	var body *observedBody
	status := http.StatusServiceUnavailable
	client := sendFunc(func(req *http.Request, cidrs []string, allowHTTP bool) (*http.Response, error) {
		if req.URL.String() != target || req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" || req.Header.Get("User-Agent") != "Kanri-Webhooks/1.0" {
			t.Fatalf("outbound request %s %s %v", req.Method, req.URL, req.Header)
		}
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) > 3*time.Second {
			t.Fatalf("expected configured delivery deadline, got %v", deadline)
		}
		if !allowHTTP || !slices.Equal(cidrs, []string{"192.0.2.0/24"}) {
			t.Fatalf("outbound policy %v, %v", cidrs, allowHTTP)
		}
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		sentPayload = string(payload)
		sentID = req.Header.Get("webhook-id")
		if sentID == "" || req.Header.Get("X-Kanri-Delivery") != sentID || req.Header.Get("X-Kanri-Event") != "webhook.test" {
			t.Fatalf("delivery identity and type %v", req.Header)
		}
		verifier, err := swh.NewWebhook(secret)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifier.Verify(payload, req.Header); err != nil {
			t.Fatalf("Standard Webhooks signature: %v", err)
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(payload)
		if req.Header.Get("X-Kanri-Signature-256") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("invalid X-Kanri-Signature-256")
		}
		body = &observedBody{Reader: strings.NewReader(excerpt + "tail")}
		return &http.Response{StatusCode: status, Body: body}, nil
	})
	service, err := webhooks.BindStore(webhooks.StoreInputs{
		Router:     memstore.NewRouter(memstore.New("webhooks"), nil),
		HTTPClient: client,
		RuntimeCfg: runtimeSettings(`{"allowedInternalCidrs":"192.0.2.0/24","allowHttpForAllowedCidrs":true,"deliveryTimeoutSeconds":3,"autoDisableAfterFailures":2}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := service.Create(ctx, api.CreateInput{Actor: actor, URL: target})
	if err != nil {
		t.Fatal(err)
	}
	secret = sub.Secret
	first, err := service.SendTest(ctx, "", sub.WebhookID, actor)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != api.StatusFailed || first.Attempts != 1 || first.StatusCode != status || first.ErrorMessage != remoteError || first.CompletedAt == nil {
		t.Fatalf("first delivery %+v", first)
	}
	if first.DeliveryID != sentID || first.PayloadJSON != sentPayload || first.ResponseSnip != excerpt || body.Len() != len("tail") || !body.closed {
		t.Fatal("sent delivery or bounded response excerpt differs from the log")
	}

	job, err := json.Marshal(map[string]string{"webhookId": sub.WebhookID, "deliveryId": first.DeliveryID})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ExecuteDeliveryJob(ctx, job); err == nil {
		t.Fatal("failed remote delivery must remain retryable")
	}
	subs, err := service.List(ctx, "", actor)
	if err != nil || len(subs) != 1 || subs[0].Enabled || subs[0].ConsecutiveFailures != 2 || subs[0].LastError != remoteError {
		t.Fatalf("subscription at failure threshold %+v, %v", subs, err)
	}
	log, total, err := service.ListDeliveries(ctx, "", sub.WebhookID, 1, 10, actor)
	if err != nil || total != 1 || len(log) != 1 || log[0].Attempts != 2 || log[0].DeliveryID != first.DeliveryID || sentID != first.DeliveryID {
		t.Fatalf("job retry delivery log %+v, %v", log, err)
	}
	status = http.StatusAccepted
	again, err := service.Redeliver(ctx, "", sub.WebhookID, first.DeliveryID, actor)
	if err != nil || again.Status != api.StatusSucceeded || again.Attempts != 1 || again.ErrorMessage != "" || again.StatusCode != status {
		t.Fatalf("manual redelivery %+v, %v", again, err)
	}
	if again.DeliveryID == first.DeliveryID || sentID != again.DeliveryID || again.EventID != first.EventID || sentPayload != first.PayloadJSON {
		t.Fatal("manual redelivery must use a fresh delivery ID and the original event payload")
	}
	subs, err = service.List(ctx, "", actor)
	if err != nil || len(subs) != 1 || subs[0].Enabled || subs[0].ConsecutiveFailures != 0 || subs[0].LastError != "" {
		t.Fatalf("subscription after success %+v, %v", subs, err)
	}
}

func TestMissingOutboundClientRecordsFailure(t *testing.T) {
	service, err := webhooks.BindStore(webhooks.StoreInputs{Router: memstore.NewRouter(memstore.New("webhooks"), nil)})
	if err != nil {
		t.Fatal(err)
	}
	actor := api.Actor{SuperAdmin: true}
	sub, err := service.Create(t.Context(), api.CreateInput{Actor: actor, URL: "https://subscriber.example"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := service.SendTest(t.Context(), "", sub.WebhookID, actor)
	if err != nil || d.Status != api.StatusFailed || d.Attempts != 1 || d.StatusCode != 0 || d.DurationMs != 0 || d.ResponseSnip != "" || d.ErrorMessage != "outbound safe http client unavailable" {
		t.Fatalf("missing-client delivery %+v, %v", d, err)
	}
}

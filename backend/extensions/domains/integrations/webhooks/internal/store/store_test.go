package store

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	swh "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

func TestStandardWebhooksSignAndVerifyRoundTrip(t *testing.T) {
	secret := generateWebhookSecret()
	payload := []byte(`{"id":"evt_1","type":"node.created","spaceId":"sp1"}`)
	ts := time.Now().UTC()
	msgID := "del_12345"

	stdSig, shaHex, err := SignPayload(secret, msgID, ts, payload)
	if err != nil {
		t.Fatalf("SignPayload failed: %v", err)
	}
	if shaHex == "" || stdSig == "" {
		t.Fatalf("expected non-empty signatures")
	}

	wh, err := swh.NewWebhook(secret)
	if err != nil {
		t.Fatalf("NewWebhook failed: %v", err)
	}
	headers := http.Header{}
	headers.Set("webhook-id", msgID)
	headers.Set("webhook-timestamp", strconv.FormatInt(ts.Unix(), 10))
	headers.Set("webhook-signature", stdSig)
	if err := wh.Verify(payload, headers); err != nil {
		t.Fatalf("Standard Webhooks verification failed: %v", err)
	}
}

func TestMatchesEventPatterns(t *testing.T) {
	if !matchesEvent([]string{"node.*"}, "node.created") {
		t.Fatalf("expected prefix wildcard match")
	}
	if matchesEvent([]string{"node.*"}, "acl.changed") {
		t.Fatalf("unexpected match for non-matching prefix")
	}
	if !matchesEvent([]string{"*"}, "approval.approved") {
		t.Fatalf("expected star wildcard match")
	}
}

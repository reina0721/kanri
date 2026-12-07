package acceptance_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/identityhttp"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestInvitationHTTPMongo(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	client := identityhttp.Start(t, ctx, db)
	const accountID = "0194a1b2-0000-7000-8000-000000000009"
	const rawToken = "inv-test-session-token"
	sum := sha256.Sum256([]byte(rawToken))
	const cookie = "kanri_session=" + rawToken
	now := time.Now().UnixMilli()
	if _, err := db.Collection("user-auths").InsertOne(ctx, bson.M{"uid": int64(9), "UUID": accountID, "token": "credential", "userCreateDateTime": now}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Collection("user_sessions").InsertOne(ctx, bson.M{
		"sessionId": "0194a1b2-0000-7000-8000-000000000010",
		"accountId": accountID, "uid": int64(9), "tokenHash": hex.EncodeToString(sum[:]),
		"createdAt": now, "lastSeenAt": now, "expiresAt": now + int64(time.Hour/time.Millisecond),
	}); err != nil {
		t.Fatal(err)
	}
	res, err := client.Send(http.MethodPost, "/api/v1/me/invitations", "", cookie)
	if err != nil || res.Code != http.StatusTooManyRequests {
		t.Fatalf("new account cooldown expected 429, got %d err=%v body=%s", res.Code, err, res.Body)
	}
	if _, err := db.Collection("user-auths").UpdateOne(ctx, bson.M{"UUID": accountID}, bson.M{"$set": bson.M{"userCreateDateTime": time.Now().Add(-8 * 24 * time.Hour).UnixMilli()}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	output := make(chan identityhttp.Response, 2)
	for range 2 {
		wg.Go(func() {
			w, err := client.Send(http.MethodPost, "/api/v1/me/invitations", "", cookie)
			if err != nil {
				t.Error(err)
				return
			}
			output <- w
		})
	}
	wg.Wait()
	close(output)
	created, throttled := 0, 0
	for r := range output {
		switch r.Code {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
			throttled++
		default:
			t.Fatalf("unexpected concurrent status %d: %s", r.Code, r.Body)
		}
	}
	if created != 1 || throttled != 1 {
		t.Fatalf("expected 1 created and 1 throttled, got %d / %d", created, throttled)
	}
	listRes, err := client.Send(http.MethodGet, "/api/v1/me/invitations", "", cookie)
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if err != nil || listRes.Code != http.StatusOK || json.Unmarshal(listRes.Body, &envelope) != nil || len(envelope.Data) != 1 {
		t.Fatalf("unexpected list response: %d %s err=%v", listRes.Code, listRes.Body, err)
	}
}

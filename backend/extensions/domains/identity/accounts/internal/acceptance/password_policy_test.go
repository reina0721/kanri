package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

func TestPasswordPolicyCanRollBackWithoutRewritingOldOrNewHashes(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("policy")
	const email = "cost@example.test"
	const id = "0194a1b2-0000-7000-8000-000000000099"
	light, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := light.Hash(ctx, "previous")
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.Collection(store.ColUserAuths).Insert(ctx, map[string]any{
		"UUID": id, "uid": int64(6), "email": email, "emailLowerCase": email,
		"passwordHashHash": stored, "token": "original", "authenticatorType": "none",
	}); err != nil {
		t.Fatal(err)
	}
	fetch := func() ([]byte, string) {
		t.Helper()
		doc, ok := ds.DumpDoc(store.ColUserAuths, datastore.Eq("UUID", id))
		if !ok {
			t.Fatal("account missing")
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		pwHash, _ := doc["passwordHashHash"].(string)
		return raw, pwHash
	}
	seedProof := func(code string) {
		t.Helper()
		if err := ds.Collection("general-email-verification-codes").Insert(ctx, map[string]any{
			"email": email, "emailLowerCase": email, "exclusive": "forgot-password",
			"verificationCode": code, "verificationCreatedDate": time.Now().UnixMilli(),
			"used": false, "totalVerifierTimesToday": 0, "totalCreateTimesToday": 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	post := func(site *acceptanceSite, path string, body string, cookies int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, site.server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := site.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var reply struct {
			Data map[string]any `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&reply); err != nil || res.StatusCode != 200 || reply.Data == nil || len(res.Cookies()) != cookies {
			t.Fatalf("unexpected %s response status=%d cookies=%d err=%v", path, res.StatusCode, len(res.Cookies()), err)
		}
	}
	readOnlyLogin := func(site *acceptanceSite, pw string) {
		t.Helper()
		before, _ := fetch()
		post(site, "/api/v1/auth/login", `{"email":"cost@example.test","password":"`+pw+`"}`, 1)
		after, _ := fetch()
		if !bytes.Equal(before, after) {
			t.Fatal("login mutated user-auths credentials")
		}
	}
	site, stop := startAcceptanceSite(t, ds, map[string]string{
		"ACCOUNTS_PASSWORD_MEMORY_KIB":    "2048",
		"ACCOUNTS_PASSWORD_TIME":          "2",
		"ACCOUNTS_PASSWORD_THREADS":       "1",
		"ACCOUNTS_PASSWORD_MAX_IN_FLIGHT": "1",
	})
	func() {
		defer stop()
		readOnlyLogin(site, "previous")
		seedProof("123456")
		post(site, "/api/v1/auth/password-reset", `{"email":"cost@example.test","newPassword":"updated-pw","verificationCode":"123456"}`, 0)
		_, value := fetch()
		if !strings.Contains(value, "m=2048,t=2,p=1") {
			t.Fatalf("selected Argon2id params not applied: %s", value)
		}
		readOnlyLogin(site, "updated-pw")
	}()
	rolled, stop := startAcceptanceSite(t, ds, nil)
	defer stop()
	readOnlyLogin(rolled, "updated-pw")
}

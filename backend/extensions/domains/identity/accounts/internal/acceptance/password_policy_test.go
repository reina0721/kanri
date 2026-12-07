package acceptance_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestPasswordPolicyCanRollBackWithoutRewritingOldOrNewHashes(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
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
	users := db.Collection("user-auths")
	if _, err := users.InsertOne(ctx, bson.M{"UUID": id, "uid": int64(6), "email": email, "emailLowerCase": email, "passwordHashHash": stored, "token": "original", "authenticatorType": "none"}); err != nil {
		t.Fatal(err)
	}
	fetch := func() bson.Raw {
		t.Helper()
		data, err := users.FindOne(ctx, bson.M{"UUID": id}).Raw()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	seedProof := func(code string) {
		t.Helper()
		_, err := db.Collection("general-email-verification-codes").InsertOne(ctx, bson.M{"email": email, "emailLowerCase": email, "exclusive": "forgot-password", "verificationCode": code, "verificationCreatedDate": time.Now().UnixMilli(), "used": false, "totalVerifierTimesToday": 0, "totalCreateTimesToday": 1})
		if err != nil {
			t.Fatal(err)
		}
	}
	post := func(site *fixtures.Server, path string, body string, cookies int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, site.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := site.Client().Do(req)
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
	readOnlyLogin := func(site *fixtures.Server, pw string) {
		t.Helper()
		before := fetch()
		post(site, "/api/v1/auth/login", `{"email":"cost@example.test","password":"`+pw+`"}`, 1)
		if !bytes.Equal(before, fetch()) {
			t.Fatal("login mutated user-auths credentials")
		}
	}
	site, stop := fixtures.Open(t, "dev", db, map[string]string{"ACCOUNTS_PASSWORD_MEMORY_KIB": "2048", "ACCOUNTS_PASSWORD_TIME": "2", "ACCOUNTS_PASSWORD_THREADS": "1", "ACCOUNTS_PASSWORD_MAX_IN_FLIGHT": "1"})
	func() {
		defer stop()
		readOnlyLogin(site, "previous")
		seedProof("123456")
		post(site, "/api/v1/auth/password-reset", `{"email":"cost@example.test","newPassword":"updated","verificationCode":"123456"}`, 0)
		value := fetch().Lookup("passwordHashHash").StringValue()
		if !strings.Contains(value, "m=2048,t=2,p=1") {
			t.Fatalf("selected Argon2id params not applied: %s", value)
		}
		readOnlyLogin(site, "updated")
	}()
	rolled, stop := fixtures.Open(t, "dev", db, nil)
	defer stop()
	readOnlyLogin(rolled, "updated")
}

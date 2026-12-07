package acceptance_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/identityhttp"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestAccountHTTPMongo(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	client := identityhttp.Start(t, ctx, db)
	send := func(method, path, body, cookie string) (int, map[string]any, []*http.Cookie) {
		t.Helper()
		res, err := client.Send(method, path, body, cookie)
		if err != nil {
			t.Fatal(err)
		}
		var parsed map[string]any
		if len(res.Body) > 0 {
			_ = json.Unmarshal(res.Body, &parsed)
		}
		return res.Code, parsed, res.Cookies
	}
	collection := db.Collection("user-auths")
	proof := func(coll string, selector bson.M, purpose, code string) {
		t.Helper()
		row := bson.M{"exclusive": purpose, "verificationCode": code, "verificationCreatedDate": time.Now().UnixMilli(), "used": false, "totalVerifierTimesToday": 0, "totalCreateTimesToday": 1}
		for k, v := range selector {
			row[k] = v
		}
		if address, ok := selector["emailLowerCase"]; ok {
			row["email"] = address
		}
		if _, err := db.Collection(coll).ReplaceOne(ctx, selector, row, options.Replace().SetUpsert(true)); err != nil {
			t.Fatal(err)
		}
	}
	const invite = "INV1-A001-B002"
	const email = "Member@example.test"
	const general = "general-email-verification-codes"
	const bound = "general-2fa-email-verification-codes"
	if _, err := db.Collection("user-invitation-codes").InsertOne(ctx, bson.M{"invitationCode": invite, "creatorUid": 0, "disabled": false}); err != nil {
		t.Fatal(err)
	}
	proof(general, bson.M{"emailLowerCase": strings.ToLower(email)}, "registration", "123456")
	req := `{"email":"` + email + `","username":"member","verificationCode":"123456","password":"first-password","passwordHint":"hint","invitationCode":"` + invite + `"}`
	status, reply, sets := send("POST", "/api/v1/auth/register", req, "")
	if status != 201 || len(sets) != 1 || sets[0].Name != "kanri_session" {
		t.Fatalf("registration status=%d cookies=%d body=%v", status, len(sets), reply)
	}
	data := reply["data"].(map[string]any)
	accountID := data["accountId"].(string)
	sessionCookie := sets[0].Name + "=" + sets[0].Value
	for _, name := range []string{"user-auths", "user-settings", "user-infos"} {
		if n, err := db.Collection(name).CountDocuments(ctx, bson.M{"UUID": accountID, "uid": 1}); err != nil || n != 1 {
			t.Fatal("missing", name)
		}
	}
	status, reply, _ = send("GET", "/api/v1/accounts/availability?email=MEMBER%40example.test", "", "")
	if status != 200 || reply["data"].(map[string]any)["available"] != false {
		t.Fatalf("availability mismatch: status=%d body=%v", status, reply)
	}
	status, reply, _ = send("GET", "/api/v1/auth/session", "", sessionCookie)
	if status != 200 || reply["data"].(map[string]any)["authenticated"] != true {
		t.Fatalf("session status failed: %d %v", status, reply)
	}
	status, _, sets = send("POST", "/api/v1/auth/login", `{"email":"`+email+`","password":"wrong"}`, "")
	if status != 401 || len(sets) != 0 {
		t.Fatalf("wrong password status=%d cookies=%d", status, len(sets))
	}
	var account struct {
		Password string `bson:"passwordHashHash"`
	}
	if err := collection.FindOne(ctx, bson.M{"UUID": accountID}).Decode(&account); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(account.Password, "$argon2id$v=19$") {
		t.Fatalf("expected Argon2id hash, got %s", account.Password)
	}
	pw, _ := credentials.NewPasswords(credentials.PasswordSettings{}, nil)
	if err := pw.Compare(ctx, account.Password, "first-password"); err != nil {
		t.Fatalf("stored Argon2id hash did not verify: %v", err)
	}
	proof(bound, bson.M{"uuid": accountID}, "update-email", "111111")
	proof(general, bson.M{"emailLowerCase": "new@example.test"}, "update-email", "222222")
	status, _, _ = send("PATCH", "/api/v1/me/email", `{"oldEmail":"Member@example.test","newEmail":"new@example.test","password":"first-password","oldVerificationCode":"111111","newVerificationCode":"222222"}`, sessionCookie)
	if status != 200 {
		t.Fatalf("email change failed: %d", status)
	}
	proof(bound, bson.M{"uuid": accountID}, "update-password", "333333")
	status, _, _ = send("PATCH", "/api/v1/me/password", `{"oldPassword":"first-password","newPassword":"next-password","verificationCode":"333333"}`, sessionCookie)
	if status != 200 {
		t.Fatalf("password change failed: %d", status)
	}
	proof(general, bson.M{"emailLowerCase": "new@example.test"}, "forgot-password", "444444")
	status, _, _ = send("POST", "/api/v1/auth/password-reset", `{"email":"new@example.test","newPassword":"last-password","verificationCode":"444444"}`, "")
	if status != 200 {
		t.Fatalf("password reset failed: %d", status)
	}
	status, reply, _ = send("GET", "/api/v1/auth/session", "", sessionCookie)
	if status != 200 || reply["data"].(map[string]any)["authenticated"] != false {
		t.Fatalf("password reset did not revoke existing session: %v", reply)
	}
}

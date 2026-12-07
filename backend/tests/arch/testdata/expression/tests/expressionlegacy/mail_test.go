package expressionlegacy_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/integrations/mailreceipt"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestFrozenDeliveryThroughRegisterMail(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	site := fixtures.Start(t, "dev", db)
	const recipient = "fixture@example.test"
	const payload = `{"email":"fixture@example.test","exclusiveBusinessName":"registration","clientLanguage":"ii","mailTemplate":"SendLoginVerificationCode"}`
	response, err := site.Client().Post(site.URL+"/user/sendGeneralEmailVerificationCode", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body struct{ Success bool }
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil || !body.Success || response.StatusCode != http.StatusOK {
		t.Fatal("legacy mail request failed", err)
	}
	var stored struct {
		Code string `bson:"verificationCode"`
	}
	if err := db.Collection("general-email-verification-codes").FindOne(ctx, bson.M{"emailLowerCase": recipient}).Decode(&stored); err != nil || len(stored.Code) != 6 {
		t.Fatal("no committed six-digit code", err)
	}
	var golden map[string]map[string]struct{ Subject, HTML string }
	raw, err := os.ReadFile("verification-mail.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	want := golden["en"]["SendLoginVerificationCode"]
	if len(mailreceipt.Sent) != 1 {
		t.Fatal("request did not deliver exactly once")
	}
	got := <-mailreceipt.Sent
	if got.Recipient != recipient || got.Subject != want.Subject || got.HTML != strings.ReplaceAll(want.HTML, "001239", stored.Code) {
		t.Fatal("sender changed the frozen subject, HTML or committed code")
	}
}

package maillocale_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/integrations/mailreceipt"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type site struct {
	server *fixtures.Server
	db     *mongo.Database
}

type request struct {
	site                     site
	name                     string
	accountUID               int64
	language                 *string
	header, locale           string
	oldDuration, newDuration string
}

func (r request) recipient() string { return r.name + "@example.test" }

func (r request) send(t *testing.T, repeat bool) {
	t.Helper()
	path := "/user/sendGeneralEmailVerificationCode"
	input := map[string]string{"email": r.recipient(), "exclusiveBusinessName": "login"}
	prefix := "发送通用邮箱验证码"
	expected := map[string]any{"success": !repeat, "isCoolingDown": repeat, "isMaxDailyCreateAttempts": false, "isMaxDailyVerifierAttempts": false}
	if r.accountUID != 0 {
		path = "/user/sendGeneral2FAEmailVerificationCode"
		prefix = "发送通用 2FA 邮箱验证码"
		expected["isUsingOtherVerificationMethodOtherThanEmail"] = false
		delete(input, "email")
		if !repeat {
			_, err := r.site.db.Collection("user-auths").InsertOne(t.Context(), bson.M{
				"UUID": r.name, "uid": r.accountUID, "email": r.recipient(), "emailLowerCase": r.recipient(),
				"token": "fixture-" + r.name, "authenticatorType": "email",
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	expected["message"] = prefix + "成功"
	if repeat {
		expected["message"] = prefix + "失败，操作过于频繁，请稍后再试"
	}
	if r.language != nil {
		input["clientLanguage"] = *r.language
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.site.server.URL+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Language", r.header)
	if r.accountUID != 0 {
		req.AddCookie(&http.Cookie{Name: "uuid", Value: r.name})
		req.AddCookie(&http.Cookie{Name: "token", Value: "fixture-" + r.name})
	}
	resp, err := r.site.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || resp.StatusCode != 200 || !reflect.DeepEqual(got, expected) {
		t.Fatal("mail response changed its status, business result or fields", err)
	}
}

type goldenMail struct{ Subject, HTML string }

func (r request) check(t *testing.T, got mailreceipt.Message, golden map[string]map[string]goldenMail) {
	t.Helper()
	collection, key, owner, scenario := "general-email-verification-codes", "emailLowerCase", r.recipient(), "SendGeneralEmailVerificationCode"
	if r.accountUID != 0 {
		collection, key, owner, scenario = "general-2fa-email-verification-codes", "uuid", r.name, "SendGeneral2FAEmailVerificationCode"
	}
	var stored struct {
		Code  string `bson:"verificationCode"`
		Sends int    `bson:"totalCreateTimesToday"`
	}
	if err := r.site.db.Collection(collection).FindOne(t.Context(), bson.M{key: owner}).Decode(&stored); err != nil || len(stored.Code) != 6 || stored.Sends != 1 {
		t.Fatal("mail delivery did not match one persisted reservation", err)
	}
	want := golden[r.locale][scenario]
	html := strings.ReplaceAll(want.HTML, "001239", stored.Code)
	if r.newDuration != "" {
		if strings.Count(html, r.oldDuration) != 1 {
			t.Fatal("expected expiry phrase missing from independent golden")
		}
		html = strings.Replace(html, r.oldDuration, r.newDuration, 1)
	}
	if got.Recipient != r.recipient() || got.Subject != want.Subject || got.HTML != html {
		t.Fatal("wrong recipient, language, committed code or expiry copy", r.name)
	}
}

func TestMailLocaleAcrossInstancesAndVersionRollback(t *testing.T) {
	raw, err := os.ReadFile("verification-mail.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]map[string]goldenMail
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	_, aDB := mongotest.MongoDatabase(t, 0)
	_, bDB := mongotest.MongoDatabase(t, 0)
	settings := map[string]string{"GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS": "75", "GENERAL_2FA_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS": "125"}
	a := site{fixtures.StartWithConfig(t, "dev", aDB, settings), aDB}
	v2 := maps.Clone(settings)
	v2["VERIFICATION_MAIL_EXPIRY_COPY"] = "v2"
	current, closeCurrent := fixtures.Open(t, "dev", bDB, v2)
	stopCurrent := sync.OnceFunc(closeCurrent)
	t.Cleanup(stopCurrent)
	b := site{current, bDB}

	pair := func(label string, cases ...request) {
		t.Helper()
		t.Run(label, func(t *testing.T) {
			t.Run("concurrent", func(t *testing.T) {
				for _, tc := range cases {
					t.Run(tc.name, func(t *testing.T) {
						t.Parallel()
						tc.send(t, false)
					})
				}
			})
			if len(mailreceipt.Sent) != len(cases) {
				t.Fatal("each response must correspond to one completed delivery")
			}
			received := map[string]mailreceipt.Message{}
			for range cases {
				message := <-mailreceipt.Sent
				received[message.Recipient] = message
			}
			for _, tc := range cases {
				tc.send(t, true)
				tc.check(t, received[tc.recipient()], golden)
			}
			if len(mailreceipt.Sent) != 0 {
				t.Fatal("cooldown response repeated a delivery")
			}
		})
	}
	pair("two instances",
		request{site: a, name: "missing", header: "fr", locale: "zh-Hans-CN"},
		request{site: b, name: "factor-japanese", accountUID: 101, language: new("ja_JP"), header: "en", locale: "ja", oldDuration: "30分", newDuration: "125ミリ秒"},
	)
	pair("both endpoints",
		request{site: a, name: "factor-indonesia", accountUID: 102, language: new("in_ID"), header: "fr", locale: "id"},
		request{site: b, name: "ordinary-english", language: new("ii"), header: "ja", locale: "en", oldDuration: "30 minutes", newDuration: "75 milliseconds"},
	)
	pair("one instance concurrent aliases",
		request{site: a, name: "wrong-case", language: new("EN-us"), header: "en", locale: "zh-Hans-CN"},
		request{site: a, name: "english-alias", language: new("ii"), header: "zh-CN", locale: "en"},
	)
	stopCurrent()
	rollback := maps.Clone(settings)
	rollback["VERIFICATION_MAIL_EXPIRY_COPY"] = "v1"
	restored := site{fixtures.StartWithConfig(t, "dev", bDB, rollback), bDB}
	previous := request{site: restored, name: "ordinary-english", language: new("ii"), header: "ja"}
	previous.send(t, true)
	if len(mailreceipt.Sent) != 0 {
		t.Fatal("returning to v1 redelivered the v2 reservation")
	}
	pair("explicit v1 rollback",
		request{site: restored, name: "restored-english", language: new("en-US"), header: "ja", locale: "en"},
		request{site: restored, name: "explicit-empty", accountUID: 103, language: new(""), header: "fr", locale: "zh-Hans-CN"},
	)
}

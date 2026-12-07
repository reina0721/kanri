package identityreplacement_test

import (
	"encoding/json"
	"io"
	"maps"
	"net"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/crypto/bcrypt"
)

func TestUnknownProofFailuresOverHTTP(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := socket.Addr().String()
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	site := fixtures.StartWithConfig(t, "dev", db, map[string]string{"TELEMETRY_METRICS_LISTEN": address})
	hash, err := bcrypt.GenerateFromPassword([]byte("digest"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	const email = "proof@example.test"
	accounts := db.Collection("user-auths")
	if _, err = accounts.InsertOne(ctx, bson.M{"UUID": "reader", "uid": int64(24), "email": email, "emailLowerCase": email, "passwordHashHash": string(hash), "token": "original", "userDataBootstrapHint": "hint", "authenticatorType": "email"}); err != nil {
		t.Fatal(err)
	}

	const safe = "验证码错误、已过期或已达到尝试上限"
	for _, tc := range []struct{ path, input, prefix, factor string }{
		{"/user/login", `{"email":"proof@example.test","passwordHash":"digest","verificationCode":"123456"}`, "登录失败，邮箱验证码验证失败：", "email"},
		{"/user/login", `{"email":"proof@example.test","passwordHash":"digest","clientOtp":"123456"}`, "登录失败，TOTP 验证失败：", "totp"},
		{"/user/forgot/password", `{"email":"proof@example.test","newPasswordHash":"changed","verificationCode":"123456"}`, "找回密码时出错，验证失败：", ""},
	} {
		want := map[string]any{"success": false, "message": tc.prefix + safe}
		if tc.factor != "" {
			if _, err := accounts.UpdateOne(ctx, bson.M{"UUID": "reader"}, bson.M{"$set": bson.M{"authenticatorType": tc.factor}}); err != nil {
				t.Fatal(err)
			}
			want["authenticatorType"] = tc.factor
		}
		res, err := site.Client().Post(site.URL+tc.path, "application/json", strings.NewReader(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		err = json.NewDecoder(res.Body).Decode(&got)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || len(res.Cookies()) != 0 || !maps.Equal(got, want) {
			t.Fatal("replacement proof changed public reply or cookies", tc.path, tc.factor)
		}
	}
	if n, err := accounts.CountDocuments(ctx, bson.M{"UUID": "reader", "token": "original", "userDataBootstrapHint": "hint", "passwordHashHash": string(hash)}); err != nil || n != 1 {
		t.Fatal("failed proof changed credentials", err)
	}
	res, err := site.Client().Get("http://" + address + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	content, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 || !strings.Contains(string(content), `kanri_observations_total{operation="POST",outcome="server_error",signal="http.server"} 3`+"\n") || strings.Contains(string(content), "private-proof-provider-fixture") {
		t.Fatal("replacement failures were not recorded once each with a safe category")
	}
}

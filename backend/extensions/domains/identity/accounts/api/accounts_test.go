package api_test

import (
	"encoding/json"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"testing"
)

func TestCredentialsAreNeverSerializedIntoWireReplies(t *testing.T) {
	uid := int64(8)
	hint := "private"
	record := api.Credentials{UUID: "account", UID: &uid, Token: "token", Hint: "bootstrap", Email: "a@example.test", Password: "hash", PasswordHint: &hint, Factor: "email", Roles: []string{"user"}}
	raw, err := json.Marshal(record)
	if err != nil || string(raw) != "{}" {
		t.Fatalf("credential serialization exposed fields: %s (%v)", raw, err)
	}
}

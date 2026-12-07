package signin

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestSignInCommandsDoNotSerializeCredentialMaterial(t *testing.T) {
	private := "private-proof"
	input := Input{Email: private, Password: private, OTP: private, Code: private}
	body, err := json.Marshal(input)
	if err != nil || string(body) != "{}" {
		t.Fatalf("command JSON %q, error %v", body, err)
	}
	result := Result{Decision: Authenticated, Cause: errors.New(private), PasswordHint: &private, Token: private}
	body, err = json.Marshal(result)
	var public map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &public) != nil || string(public["Decision"]) != "1" {
		t.Fatalf("decision JSON %q, error %v", body, err)
	}
	for _, field := range []string{"Cause", "Token", "PasswordHint"} {
		if _, present := public[field]; present {
			t.Fatalf("%s exposed by decision JSON", field)
		}
	}
}

package secrets_test

import (
	"encoding/json"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

func TestResourceReadStatesNeverSerializeTheirText(t *testing.T) {
	for state, want := range map[secrets.State]string{secrets.Unbound: `{"State":0}`, secrets.Absent: `{"State":1}`, secrets.Present: `{"State":2}`} {
		raw, err := json.Marshal(secrets.Text{State: state, Value: "sensitive test value"})
		if err != nil || string(raw) != want {
			t.Fatalf("state %d: %q, %v", state, raw, err)
		}
	}
}

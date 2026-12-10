package magiclink

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

func TestDeploymentWebOrigin(t *testing.T) {
	for _, tt := range []struct{ web, want string }{
		{"", "https://example.test"},
		{"https://files.example.test:8443/", "https://files.example.test:8443"},
		{"https://user:password@files.example.test", ""},
		{"javascript:alert(1)", ""},
		{"https://files.example.test/?next=evil", ""},
	} {
		got, err := LoadSettings(t.Context(), config.Values{"KANRI_WEB_URL": tt.web, "SERVER_ROOT_URL": ".example.test"})
		if (err != nil) != (tt.want == "") || got.RootURL != tt.want {
			t.Errorf("web=%q: got %+v, %v, want %q", tt.web, got, err, tt.want)
		}
	}
}

package service

import (
	"slices"
	"testing"

	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/config"
)

func TestBuildWebAuthnDerivesFromTrustedOriginNotClientOrigin(t *testing.T) {
	wa, err := BuildWebAuthn(cfgpkg.Settings{RPDisplayName: "Kanri"}, "https://docs.corp.example/app", "evil-host.example", "http")
	if err != nil {
		t.Fatalf("BuildWebAuthn: %v", err)
	}
	if wa.Config.RPID != "docs.corp.example" {
		t.Fatalf("expected RPID derived from publicBaseUrl, got %q", wa.Config.RPID)
	}
	if !slices.Equal(wa.Config.RPOrigins, []string{"https://docs.corp.example"}) {
		t.Fatalf("expected RPOrigins=[https://docs.corp.example], got %v", wa.Config.RPOrigins)
	}
}

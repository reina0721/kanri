package cookie

import (
	"context"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

// Settings configures session cookie domain scope and plain-HTTP compatibility.
type Settings struct {
	Domain            string
	AllowInsecureHTTP bool
}

func Domain(ctx context.Context, section configport.Section) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	mode, _ := section.Lookup("SERVER_ENV")
	if mode == "" || mode == "dev" {
		return "", nil
	}
	name, _ := section.Lookup("SERVER_ROOT_URL")
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), ".")), nil
}

// LoadSettings parses session cookie scope and validates transport security constraints.
func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	domain, err := Domain(ctx, section)
	if err != nil {
		return Settings{}, err
	}
	allowInsecure := false
	if raw, _ := section.Lookup("AUTH_SESSION_COOKIE_SECURE"); strings.TrimSpace(raw) != "" {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true":
			allowInsecure = false
		case "false":
			allowInsecure = true
		default:
			return Settings{}, &configport.FieldError{Field: "AUTH_SESSION_COOKIE_SECURE"}
		}
	}
	if allowInsecure {
		tlsMode, _ := section.Lookup("SERVER_TLS_MODE")
		if strings.EqualFold(strings.TrimSpace(tlsMode), "direct") {
			return Settings{}, &configport.FieldError{Field: "AUTH_SESSION_COOKIE_SECURE"}
		}
	}
	return Settings{Domain: domain, AllowInsecureHTTP: allowInsecure}, nil
}

package cors

import (
	"context"
	"net/url"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Settings struct {
	Environment, RootDomain string
	AllowedOrigins          []string
	AllowPlainHTTPSameHost  bool
	SecurityHSTSHeader      string
	SecurityFrameOptions    string
	SecurityReferrerPolicy  string
	SecurityPermissions     string
}

func Load(ctx context.Context, s config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	environment, _ := s.Lookup("SERVER_ENV")
	if environment == "" {
		environment = "dev"
	}
	root, _ := s.Lookup("SERVER_ROOT_URL")
	cookieSecure, _ := s.Lookup("AUTH_SESSION_COOKIE_SECURE")
	tlsMode, _ := s.Lookup("SERVER_TLS_MODE")
	allowPlainHTTP := strings.EqualFold(strings.TrimSpace(cookieSecure), "false") &&
		(strings.TrimSpace(tlsMode) == "" || strings.EqualFold(strings.TrimSpace(tlsMode), "proxy"))
	result := Settings{
		Environment:            environment,
		RootDomain:             strings.ToLower(strings.TrimPrefix(strings.TrimSpace(root), ".")),
		AllowPlainHTTPSameHost: allowPlainHTTP,
	}
	origins, _ := s.Lookup("CORS_ALLOWED_ORIGINS")
	for item := range strings.SplitSeq(origins, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		u, ok := HTTPOrigin(item)
		if !ok || strings.Contains(u.Host, "*") {
			return Settings{}, &config.FieldError{Field: "CORS_ALLOWED_ORIGINS"}
		}
		result.AllowedOrigins = append(result.AllowedOrigins, strings.ToLower(item))
	}
	for _, field := range []struct {
		key string
		dst *string
	}{
		{"SECURITY_HSTS_HEADER", &result.SecurityHSTSHeader},
		{"SECURITY_FRAME_OPTIONS", &result.SecurityFrameOptions},
		{"SECURITY_REFERRER_POLICY", &result.SecurityReferrerPolicy},
		{"SECURITY_PERMISSIONS_POLICY", &result.SecurityPermissions},
	} {
		val, _ := s.Lookup(field.key)
		val = strings.TrimSpace(val)
		if strings.ContainsAny(val, "\r\n") {
			return Settings{}, &config.FieldError{Field: field.key}
		}
		*field.dst = val
	}
	return result, nil
}

// HTTPOrigin accepts a bare HTTP(S) origin for credentialed requests.
func HTTPOrigin(raw string) (*url.URL, bool) {
	if raw == "" {
		return nil, false
	}
	u, err := url.Parse(raw)
	return u, err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

package client

import (
	"context"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

const DefaultMaxBundleBytes int64 = 512 << 20 // 512 MiB

type Settings struct {
	Budget            dependency.Policy
	DefaultFeedURL    string
	TrustedKeys       []release.PublicKey
	AllowedCIDRs      []netip.Prefix
	AllowInsecureHTTP bool
	MaxBundleBytes    int64
}

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	budget, err := dependency.LoadPolicy(s, "UPDATE_FEED_DEPENDENCY_POLICY")
	if err != nil {
		return Settings{}, err
	}

	var allowInsecure bool
	if raw, ok := s.Lookup("UPDATE_ALLOW_INSECURE_HTTP"); ok && strings.TrimSpace(raw) != "" {
		parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return Settings{}, &configport.FieldError{Field: "UPDATE_ALLOW_INSECURE_HTTP"}
		}
		allowInsecure = parsed
	}

	defaultURL, _ := s.Lookup("UPDATE_DEFAULT_FEED_URL")
	defaultURL = strings.TrimSpace(defaultURL)
	if defaultURL != "" {
		if _, err := normalizeFeedRoot(defaultURL, "stable", allowInsecure); err != nil {
			return Settings{}, &configport.FieldError{Field: "UPDATE_DEFAULT_FEED_URL"}
		}
	}

	rawKeys, _ := s.Lookup("UPDATE_TRUSTED_PUBLIC_KEYS")
	keys, err := release.ParseTrustedKeys(rawKeys)
	if err != nil {
		return Settings{}, &configport.FieldError{Field: "UPDATE_TRUSTED_PUBLIC_KEYS"}
	}

	var cidrs []netip.Prefix
	if rawCIDRs, ok := s.Lookup("UPDATE_ALLOWED_PRIVATE_CIDRS"); ok && strings.TrimSpace(rawCIDRs) != "" {
		for tok := range strings.FieldsFuncSeq(rawCIDRs, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
			pfx, err := netip.ParsePrefix(strings.TrimSpace(tok))
			if err != nil {
				return Settings{}, &configport.FieldError{Field: "UPDATE_ALLOWED_PRIVATE_CIDRS"}
			}
			cidrs = append(cidrs, pfx.Masked())
		}
	}

	maxBytes := DefaultMaxBundleBytes
	if rawMax, ok := s.Lookup("UPDATE_MAX_BUNDLE_BYTES"); ok && strings.TrimSpace(rawMax) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(rawMax), 10, 64)
		if err != nil || n <= 0 || n > (4<<30) {
			return Settings{}, &configport.FieldError{Field: "UPDATE_MAX_BUNDLE_BYTES"}
		}
		maxBytes = n
	}

	return Settings{
		Budget:            budget,
		DefaultFeedURL:    defaultURL,
		TrustedKeys:       keys,
		AllowedCIDRs:      cidrs,
		AllowInsecureHTTP: allowInsecure,
		MaxBundleBytes:    maxBytes,
	}, nil
}

func normalizeFeedRoot(rawURL string, channel string, allowInsecureHTTP bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || strings.ContainsAny(trimmed, " \\\r\n\t#") {
		return nil, release.NewError(release.ErrInvalidEndpoint, "empty or malformed feed URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
		return nil, release.NewError(release.ErrInvalidEndpoint, "invalid feed URL structure")
	}
	if u.Scheme != "https" && !(allowInsecureHTTP && u.Scheme == "http") {
		return nil, release.NewError(release.ErrInvalidEndpoint, "feed URL requires https scheme")
	}
	cleanPath := u.Path
	if cleanPath == "" {
		cleanPath = "/"
	}
	// Tolerate operators pasting the full .../channels/<channel>.json URL directly.
	suffix := "/channels/" + channel + ".json"
	if channel != "" && strings.HasSuffix(cleanPath, suffix) {
		cleanPath = strings.TrimSuffix(cleanPath, suffix) + "/"
	}
	if !strings.HasSuffix(cleanPath, "/") {
		cleanPath += "/"
	}
	for seg := range strings.SplitSeq(strings.Trim(cleanPath, "/"), "/") {
		if seg == "." || seg == ".." {
			return nil, release.NewError(release.ErrInvalidEndpoint, "dot segment in feed root URL")
		}
	}
	u.Path = cleanPath
	u.RawPath = ""
	return u, nil
}

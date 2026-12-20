package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Budget struct {
	Mode                 string  `json:"mode"`
	RatePerSecond        float64 `json:"ratePerSecond"`
	Burst                int     `json:"burst"`
	PeerRatePerSecond    float64 `json:"peerRatePerSecond"`
	PeerBurst            int     `json:"peerBurst"`
	AccountRatePerSecond float64 `json:"accountRatePerSecond"`
	AccountBurst         int     `json:"accountBurst"`
	MaxInFlight          int     `json:"maxInFlight"`
	MaxKeys              int     `json:"maxKeys"`
	IdleTTL              string  `json:"idleTTL"`
	idle                 time.Duration
}

func (b Budget) effectivePeerQuota() (float64, int) {
	if b.PeerRatePerSecond > 0 {
		return b.PeerRatePerSecond, b.PeerBurst
	}
	return b.RatePerSecond, b.Burst
}

func (b Budget) effectiveAccountQuota() (float64, int) {
	if b.AccountRatePerSecond > 0 {
		return b.AccountRatePerSecond, b.AccountBurst
	}
	return b.RatePerSecond, b.Burst
}

type Settings struct {
	budgets           map[admission.Class]Budget
	proxies           []netip.Prefix
	origins           map[string]bool
	enforce           map[admission.Class]bool
	allowInsecureHTTP bool
}

func validRatePair(ratePerSec float64, burst int) bool {
	if math.IsNaN(ratePerSec) || math.IsInf(ratePerSec, 0) || ratePerSec < 0 || burst < 0 {
		return false
	}
	return (ratePerSec > 0) == (burst > 0)
}

func Load(ctx context.Context, section config.Section) (Settings, error) {
	s := Settings{budgets: make(map[admission.Class]Budget), origins: make(map[string]bool), enforce: make(map[admission.Class]bool)}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	defaultMode := "observe"
	if rawMode, _ := section.Lookup("ADMISSION_DEFAULT_MODE"); strings.TrimSpace(rawMode) != "" {
		m := strings.ToLower(strings.TrimSpace(rawMode))
		if m != "observe" && m != "enforce" {
			return s, &config.FieldError{Field: "ADMISSION_DEFAULT_MODE"}
		}
		defaultMode = m
	}
	for _, input := range [...]struct {
		class admission.Class
		key   string
	}{
		{admission.Login, "ADMISSION_LOGIN_POLICY"},
		{admission.Register, "ADMISSION_REGISTER_POLICY"},
		{admission.Mail, "ADMISSION_MAIL_POLICY"},
		{admission.Signing, "ADMISSION_SIGNING_POLICY"},
		{admission.Credentials, "ADMISSION_CREDENTIALS_POLICY"},
		{admission.Guarded, "ADMISSION_GUARDED_POLICY"},
		{admission.Interaction, "ADMISSION_INTERACTION_POLICY"},
		{admission.Lookup, "ADMISSION_LOOKUP_POLICY"},
		{admission.OpenAPI, "ADMISSION_OPENAPI_POLICY"},
	} {
		key := input.key
		raw, _ := section.Lookup(key)
		if raw == "" {
			continue
		}
		p := Budget{Mode: defaultMode, MaxKeys: 1024, IdleTTL: "10m"}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if !strings.HasPrefix(strings.TrimSpace(raw), "{") || dec.Decode(&p) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
			return s, &config.FieldError{Field: key}
		}
		ttl, err := time.ParseDuration(p.IdleTTL)
		if err != nil || ttl <= 0 || p.MaxKeys <= 0 || p.MaxKeys > 65536 || (p.Mode != "observe" && p.Mode != "enforce") ||
			!validRatePair(p.RatePerSecond, p.Burst) ||
			!validRatePair(p.PeerRatePerSecond, p.PeerBurst) ||
			!validRatePair(p.AccountRatePerSecond, p.AccountBurst) ||
			p.MaxInFlight < 0 {
			return s, &config.FieldError{Field: key}
		}
		p.idle = ttl
		s.budgets[input.class] = p
	}
	list := func(key string, add func(string) bool) error {
		raw, _ := section.Lookup(key)
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		for item := range strings.SplitSeq(raw, ",") {
			if !add(strings.TrimSpace(item)) {
				return &config.FieldError{Field: key}
			}
		}
		return nil
	}
	if err := list("ADMISSION_TRUSTED_PROXIES", func(v string) bool {
		p, err := netip.ParsePrefix(v)
		if err == nil {
			s.proxies = append(s.proxies, p.Masked())
		}
		return err == nil
	}); err != nil {
		return s, err
	}
	if err := list("ADMISSION_ALLOWED_ORIGINS", func(v string) bool {
		key := originKey(v)
		if key != "" {
			s.origins[key] = true
		}
		return key != ""
	}); err != nil {
		return s, err
	}
	if err := list("ADMISSION_ENFORCE_ORIGIN", func(v string) bool {
		c := admission.Class(v)
		if !known(c) {
			return false
		}
		s.enforce[c] = true
		return true
	}); err != nil {
		return s, err
	}
	if raw, _ := section.Lookup("AUTH_SESSION_COOKIE_SECURE"); strings.TrimSpace(raw) != "" {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true":
			s.allowInsecureHTTP = false
		case "false":
			s.allowInsecureHTTP = true
		default:
			return s, &config.FieldError{Field: "AUTH_SESSION_COOKIE_SECURE"}
		}
	}
	if s.allowInsecureHTTP {
		if tlsMode, _ := section.Lookup("SERVER_TLS_MODE"); strings.EqualFold(strings.TrimSpace(tlsMode), "direct") {
			return s, &config.FieldError{Field: "AUTH_SESSION_COOKIE_SECURE"}
		}
	}
	return s, nil
}

func known(c admission.Class) bool {
	switch c {
	case admission.Login, admission.Register, admission.Mail, admission.Signing,
		admission.Credentials, admission.Guarded, admission.Interaction, admission.Lookup, admission.OpenAPI:
		return true
	}
	return false
}

// Only serialized origins are accepted. Empty queries/fragments, wildcard
// suffixes and combined header values are not single browser origins.
func originKey(raw string) string {
	if len(raw) > 512 || strings.ContainsAny(raw, "?#*@,\\ \t\r\n") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" || u.Path != "" || strings.ContainsAny(u.Host, "*%\\,") || strings.ContainsAny(raw, "?#") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if a, err := netip.ParseAddr(host); err == nil {
		host = a.String()
	} else {
		for _, b := range []byte(host) {
			if (b < 'a' || b > 'z') && (b < '0' || b > '9') && b != '.' && b != '-' {
				return ""
			}
		}
	}
	port := u.Port()
	if port == "" {
		if strings.HasSuffix(u.Host, ":") {
			return ""
		}
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return ""
	}
	return u.Scheme + "\x00" + host + "\x00" + strconv.FormatUint(number, 10)
}

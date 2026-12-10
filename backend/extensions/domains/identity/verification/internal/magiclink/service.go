package magiclink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

const (
	DefaultTTL        = 15 * time.Minute
	defaultBaseOrigin = "https://localhost"
)

var emailPattern = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9._-]+\.[a-zA-Z0-9._-]{2,}$`)

type Settings struct {
	RootURL string
}

func LoadSettings(ctx context.Context, section configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	if raw, _ := section.Lookup("KANRI_WEB_URL"); strings.TrimSpace(raw) != "" {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || (u.Path != "" && u.Path != "/") || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
			return Settings{}, configport.InvalidField(section, "KANRI_WEB_URL")
		}
		return Settings{RootURL: u.Scheme + "://" + u.Host}, nil
	}
	raw, _ := section.Lookup("SERVER_ROOT_URL")
	return Settings{RootURL: normalizeRootURL(raw)}, nil
}

func normalizeRootURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return defaultBaseOrigin
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		return trimmed
	}
	host := strings.TrimPrefix(trimmed, ".")
	if host == "" {
		return defaultBaseOrigin
	}
	return "https://" + host
}

type TemplateRenderer interface {
	RenderMagicLink(accepted []string, actionURL string, ttl time.Duration) (api.Email, error)
	RenderLoginAlert(accepted []string, maskedIP, region, userAgent, occurredAt string) (api.Email, error)
}

type Service struct {
	Store       api.MagicLinkStorage
	Templates   TemplateRenderer
	Mailer      api.Delivery
	Admission   admission.Policy
	Clock       clock.Source
	Settings    Settings
	RuntimeCfg  runtimecfg.Reader
	RandomBytes io.Reader
}

type IssueOutcome uint8

const (
	IssueFailed IssueOutcome = iota
	IssueSent
	IssueInvalidInput
	IssueOriginDenied
	IssueRateLimited
	IssueDeliveryFailed
	IssueDisabled
)

type IssueResult struct {
	Outcome           IssueOutcome
	RetryAfterSeconds int
	ExpiresInSeconds  int
	Cause             error
}

func (s *Service) now() time.Time {
	return clock.Now(s.Clock).UTC()
}

func (s *Service) newRawToken() (string, error) {
	reader := s.RandomBytes
	if reader == nil {
		reader = rand.Reader
	}
	var buf [32]byte
	if _, err := io.ReadFull(reader, buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Service) magicLinkAllowed(ctx context.Context) bool {
	if s.RuntimeCfg == nil {
		return true
	}
	type loginPolicy struct {
		AllowMagicLinkLogin bool `json:"allowMagicLinkLogin"`
	}
	loaded, _, err := runtimecfg.Load(ctx, s.RuntimeCfg, "security.login", loginPolicy{AllowMagicLinkLogin: true})
	if err != nil {
		return false
	}
	return loaded.AllowMagicLinkLogin
}

func (s *Service) magicLinkURL(ctx context.Context, rawToken string) string {
	base := normalizeRootURL(s.Settings.RootURL)
	if s.RuntimeCfg != nil {
		type brandingPolicy struct {
			PublicBaseURL string `json:"publicBaseUrl"`
		}
		if loaded, _, err := runtimecfg.Load(ctx, s.RuntimeCfg, "site.branding", brandingPolicy{}); err == nil && strings.TrimSpace(loaded.PublicBaseURL) != "" {
			base = normalizeRootURL(loaded.PublicBaseURL)
		}
	}
	return base + "/auth/magic-link?token=" + url.QueryEscape(rawToken)
}

// IssueAndSend generates a single-use magic login token, persists only its SHA-256 digest,
// and delivers the localized magic-link email. Enumeration-safe: never checks account existence.
func (s *Service) IssueAndSend(ctx context.Context, email string, acceptedLocales []string) IssueResult {
	if s.Mailer == nil {
		return IssueResult{Outcome: IssueDisabled}
	}
	available, err := s.Mailer.Ready(ctx)
	if err != nil {
		return IssueResult{Outcome: IssueFailed, Cause: err}
	}
	if !available || !s.magicLinkAllowed(ctx) {
		return IssueResult{Outcome: IssueDisabled}
	}
	email = strings.TrimSpace(email)
	if !emailPattern.MatchString(email) {
		return IssueResult{Outcome: IssueInvalidInput}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Mail) {
		return IssueResult{Outcome: IssueOriginDenied}
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Mail, admission.Subject{})
	if !allowed {
		return IssueResult{Outcome: IssueRateLimited, RetryAfterSeconds: retryAfter}
	}
	defer release()

	if s.Store == nil || s.Templates == nil || s.Mailer == nil {
		return IssueResult{Outcome: IssueFailed, Cause: errors.New("magic link dependencies unavailable")}
	}
	rawToken, err := s.newRawToken()
	if err != nil {
		return IssueResult{Outcome: IssueFailed, Cause: err}
	}
	now := s.now()
	expiresAt := now.Add(DefaultTTL)
	tokenHash := hashToken(rawToken)
	record := api.MagicLinkTokenRecord{
		TokenHash:      tokenHash,
		EmailLowerCase: strings.ToLower(email),
		CreatedAt:      now,
		ExpiresAt:      expiresAt,
	}
	if err := s.Store.InsertMagicLink(ctx, record); err != nil {
		return IssueResult{Outcome: IssueFailed, Cause: err}
	}
	rendered, err := s.Templates.RenderMagicLink(acceptedLocales, s.magicLinkURL(ctx, rawToken), DefaultTTL)
	if err != nil {
		_ = s.Store.DeleteUnusedMagicLink(ctx, tokenHash) // best-effort cleanup of unsent magic-link token
		return IssueResult{Outcome: IssueFailed, Cause: err}
	}
	if _, err := s.Mailer.Deliver(ctx, api.Message{
		Recipient: email,
		Subject:   rendered.Subject,
		Text:      rendered.Text,
		HTML:      rendered.HTML,
	}); err != nil {
		_ = s.Store.DeleteUnusedMagicLink(ctx, tokenHash) // best-effort cleanup when mail delivery fails
		return IssueResult{Outcome: IssueDeliveryFailed, Cause: err}
	}
	return IssueResult{
		Outcome:          IssueSent,
		ExpiresInSeconds: int(DefaultTTL / time.Second),
	}
}

// ConsumeMagicLink atomically verifies and marks a single-use magic-link token consumed.
func (s *Service) ConsumeMagicLink(ctx context.Context, rawToken string) (api.MagicLinkResult, bool, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return api.MagicLinkResult{}, false, nil
	}
	if s.Store == nil {
		return api.MagicLinkResult{}, false, errors.New("magic link storage unavailable")
	}
	return s.Store.ConsumeMagicLink(ctx, hashToken(rawToken), s.now())
}

// SendLoginAlert renders and sends an anomalous login notification email.
func (s *Service) SendLoginAlert(ctx context.Context, in api.LoginAlertInput) error {
	recipient := strings.TrimSpace(in.RecipientEmail)
	if !emailPattern.MatchString(recipient) {
		return errors.New("invalid login alert recipient email")
	}
	if s.Templates == nil || s.Mailer == nil {
		return errors.New("security alert delivery unavailable")
	}
	accepted := []string{"en"}
	if loc := strings.TrimSpace(in.Locale); loc != "" {
		accepted = []string{loc}
	}
	maskedIP := strings.TrimSpace(in.MaskedIP)
	if maskedIP == "" {
		maskedIP = "-"
	}
	region := strings.TrimSpace(in.Region)
	if region == "" {
		region = "-"
	}
	userAgent := strings.TrimSpace(in.UserAgent)
	if userAgent == "" {
		userAgent = "-"
	}
	occurredAt := strings.TrimSpace(in.OccurredAt)
	if occurredAt == "" {
		occurredAt = s.now().Format(time.RFC3339)
	}
	rendered, err := s.Templates.RenderLoginAlert(accepted, maskedIP, region, userAgent, occurredAt)
	if err != nil {
		return err
	}
	_, err = s.Mailer.Deliver(ctx, api.Message{
		Recipient: recipient,
		Subject:   rendered.Subject,
		Text:      rendered.Text,
		HTML:      rendered.HTML,
	})
	return err
}

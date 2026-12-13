// Package issuer implements the narrow pats.issuer@1 capability for verified
// token issuance flows such as RFC 8252 desktop browser authorization.
package issuer

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/resolver"
)

const (
	maxTokenNameRunes = 80
	defaultExpiryDays = 90
	millisPerDay      = int64(24 * time.Hour / time.Millisecond)
)

var auditTokenCreate = audit.Define("pats.token.create")

// Options configures a Service instance.
type Options struct {
	Store      api.Store
	RuntimeCfg runtimecfg.Reader
	Audit      audit.Recorder
	Clock      clock.Source
	Random     io.Reader
}

// Service implements api.Issuer enforcing runtime PAT policies.
type Service struct {
	store      api.Store
	runtimeCfg runtimecfg.Reader
	audit      audit.Recorder
	clock      clock.Source
	random     io.Reader
}

// New constructs a PAT Issuer service without performing I/O.
func New(opts Options) *Service {
	return &Service{
		store:      opts.Store,
		runtimeCfg: opts.RuntimeCfg,
		audit:      opts.Audit,
		clock:      opts.Clock,
		random:     opts.Random,
	}
}

// IssueForAccount validates scopes/expiry against live pats runtimecfg and mints a kr_pat_ token.
func (s *Service) IssueForAccount(ctx context.Context, in api.IssueTokenInput) (api.IssuedToken, error) {
	if s == nil || s.store == nil {
		return api.IssuedToken{}, api.ErrClosed
	}
	cfg := config.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.IssuedToken{}, api.ErrDisabled
	}
	accountID := strings.TrimSpace(in.AccountID)
	name := strings.TrimSpace(in.Name)
	if accountID == "" || name == "" || utf8.RuneCountInString(name) > maxTokenNameRunes {
		return api.IssuedToken{}, api.ErrInvalidInput
	}
	allowed := config.ParseAllowedScopes(cfg.AllowedScopes)
	normalizedScopes := make([]string, 0, len(in.Scopes))
	for _, rawScope := range in.Scopes {
		sc := strings.TrimSpace(rawScope)
		if sc == "" || !slices.Contains(allowed, sc) {
			return api.IssuedToken{}, api.ErrInvalidScope
		}
		if !slices.Contains(normalizedScopes, sc) {
			normalizedScopes = append(normalizedScopes, sc)
		}
	}
	if len(normalizedScopes) == 0 {
		return api.IssuedToken{}, api.ErrInvalidScope
	}
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UTC().UnixMilli()
	}
	days := in.ExpiresInDays
	if days <= 0 {
		days = min(defaultExpiryDays, cfg.MaxExpiryDays)
	}
	if days > cfg.MaxExpiryDays {
		days = cfg.MaxExpiryDays
	}
	if days < 1 {
		return api.IssuedToken{}, api.ErrInvalidExpiry
	}
	expiresAt := now + int64(days)*millisPerDay

	rawToken, prefix, hash, err := resolver.GenerateToken(s.random)
	if err != nil {
		return api.IssuedToken{}, err
	}
	rec, err := s.store.CreateToken(ctx, api.CreateTokenInput{
		AccountID:   accountID,
		UID:         in.UID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      normalizedScopes,
		ExpiresAt:   expiresAt,
		MaxActive:   cfg.MaxTokensPerUser,
		Now:         now,
	})
	if err != nil {
		return api.IssuedToken{}, err
	}
	_ = audit.Emit(ctx, s.audit, audit.Event{
		Action:  auditTokenCreate,
		Actor:   audit.UUID(accountID),
		Object:  audit.Ref("pat", rec.TokenID),
		Outcome: audit.Succeeded,
	})
	return api.IssuedToken{
		TokenID:     rec.TokenID,
		TokenPrefix: rec.TokenPrefix,
		RawToken:    rawToken,
		Scopes:      rec.Scopes,
		ExpiresAt:   rec.ExpiresAt,
	}, nil
}

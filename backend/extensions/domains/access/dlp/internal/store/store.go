package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

const (
	OwnerID              = "domains.dlp"
	colGrants            = "dlp_stepup_grants"
	colChallenges        = "dlp_stepup_challenges"
	colSensitivityLabels = "dlp_sensitivity_labels"
	colScanEvents        = "dlp_scan_events"

	challengeTTL         = 10 * time.Minute
	maxChallengeAttempts = 5
)

// Structural cross-leaf ports (zero cross-leaf Go imports).

type StepUpTOTPVerifier interface {
	VerifyStepUpTOTP(ctx context.Context, uuid, code string) error
}

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
}

type MailMessage = struct{ Recipient, Subject, Text, HTML string }
type MailDeliveryResult = struct{ Stage string }

type MailDelivery interface {
	Deliver(context.Context, MailMessage) (MailDeliveryResult, error)
}

type grantDoc struct {
	GrantKey  string `ds:"grantKey"`
	AccountID string `ds:"accountId"`
	SessionID string `ds:"sessionId"`
	Scope     string `ds:"scope"`
	TargetID  string `ds:"targetId"`
	Method    string `ds:"method"`
	CreatedAt int64  `ds:"createdAt"`
	ExpiresAt int64  `ds:"expiresAt"`
}

type challengeDoc struct {
	ChallengeKey string `ds:"challengeKey"`
	AccountID    string `ds:"accountId"`
	SessionID    string `ds:"sessionId"`
	CodeHash     string `ds:"codeHash"`
	Attempts     int    `ds:"attempts"`
	Used         bool   `ds:"used"`
	CreatedAt    int64  `ds:"createdAt"`
	ExpiresAt    int64  `ds:"expiresAt"`
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colGrants,
			Indexes: []datastore.IndexSpec{
				{Name: "grantKey_unique", Keys: []datastore.IndexKey{{Field: "grantKey"}}, Unique: true},
				{Name: "account_session", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "sessionId"}}},
				{Name: "expiresAt_idx", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
		{
			Collection: colChallenges,
			Indexes: []datastore.IndexSpec{
				{Name: "challengeKey_unique", Keys: []datastore.IndexKey{{Field: "challengeKey"}}, Unique: true},
				{Name: "expiresAt_idx", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
		{
			Collection: colSensitivityLabels,
			Indexes: []datastore.IndexSpec{
				{Name: "labelId_unique", Keys: []datastore.IndexKey{{Field: "labelId"}}, Unique: true},
				{Name: "key_unique", Keys: []datastore.IndexKey{{Field: "key"}}, Unique: true},
				{Name: "enabled_rank", Keys: []datastore.IndexKey{{Field: "enabled"}, {Field: "rank", Desc: true}}},
			},
		},
		{
			Collection: colScanEvents,
			Indexes: []datastore.IndexSpec{
				{Name: "eventId_unique", Keys: []datastore.IndexKey{{Field: "eventId"}}, Unique: true},
				{Name: "createdAt_desc", Keys: []datastore.IndexKey{{Field: "createdAt", Desc: true}}},
				{Name: "sha256_idx", Keys: []datastore.IndexKey{{Field: "sha256"}}},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "access",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colGrants, colChallenges, colSensitivityLabels, colScanEvents},
		Order:       45,
	}.WithSchemas(Schemas(), nil)
}

type Store struct {
	handle     datastore.Handle
	runtimeCfg runtimecfg.Reader
	proofs     StepUpTOTPVerifier
	accounts   AccountDirectory
	mailer     MailDelivery
	clock      clock.Source
}

func New(
	handle datastore.Handle,
	runtimeCfg runtimecfg.Reader,
	proofs StepUpTOTPVerifier,
	accounts AccountDirectory,
	mailer MailDelivery,
	clk clock.Source,
) *Store {
	return &Store{
		handle:     handle,
		runtimeCfg: runtimeCfg,
		proofs:     proofs,
		accounts:   accounts,
		mailer:     mailer,
		clock:      clk,
	}
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil || st == nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) CheckDownloadIP(ctx context.Context, clientIP string, nodeAllowedCIDRs []string) api.CheckIPResult {
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return api.CheckIPResult{Allowed: false, Reason: "download_policy_unavailable"}
	}
	res := policy.EvaluateIP(
		clientIP,
		api.IPScopeDownload,
		cfg.DownloadDeniedCIDRs,
		cfg.TrustedInternalCIDRs,
		cfg.DownloadAllowedCIDRs,
		nodeAllowedCIDRs,
		false,
	)
	if !res.Allowed {
		return api.CheckIPResult{Allowed: false, Reason: res.Reason}
	}
	return api.CheckIPResult{Allowed: true}
}

func (s *Store) CheckSyncIP(ctx context.Context, clientIP string) api.CheckIPResult {
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return api.CheckIPResult{Allowed: false, Reason: "sync_policy_unavailable"}
	}
	res := policy.EvaluateIP(
		clientIP,
		api.IPScopeSync,
		cfg.SyncDeniedCIDRs,
		cfg.TrustedInternalCIDRs,
		cfg.SyncAllowedCIDRs,
		nil,
		false,
	)
	if !res.Allowed {
		return api.CheckIPResult{Allowed: false, Reason: res.Reason}
	}
	return api.CheckIPResult{Allowed: true}
}

func (s *Store) EvaluateIP(ctx context.Context, in api.IPTestInput) (api.IPTestResult, error) {
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = api.IPScopeDownload
	}
	if scope != api.IPScopeDownload && scope != api.IPScopeSync {
		return api.IPTestResult{}, api.ErrInvalidInput
	}
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return api.IPTestResult{}, err
	}
	allowed := cfg.DownloadAllowedCIDRs
	denied := cfg.DownloadDeniedCIDRs
	nodeAllowed := in.NodeAllowedCIDRs
	if scope == api.IPScopeSync {
		allowed = cfg.SyncAllowedCIDRs
		denied = cfg.SyncDeniedCIDRs
		nodeAllowed = nil
	}
	trusted := cfg.TrustedInternalCIDRs
	if in.HasOverrideAllowed {
		allowed = in.OverrideAllowedCIDRs
	}
	if in.HasOverrideDenied {
		denied = in.OverrideDeniedCIDRs
	}
	if in.HasOverrideTrusted {
		trusted = in.OverrideTrustedInternalCIDRs
	}
	return policy.EvaluateIP(in.ClientIP, scope, denied, trusted, allowed, nodeAllowed, true), nil
}

func (s *Store) SensitivityLabelsEnabled(ctx context.Context) bool {
	return policy.Load(ctx, s.runtimeCfg).SensitivityLabelsEnabled
}

func (s *Store) RequireStepUpOnACLChange(ctx context.Context) bool {
	return policy.Load(ctx, s.runtimeCfg).RequireStepUpOnACLChange
}

func (s *Store) RequireStepUpOnSensitiveDownload(ctx context.Context) bool {
	return policy.Load(ctx, s.runtimeCfg).RequireStepUpOnSensitiveDownload
}

func (s *Store) CheckStepUp(ctx context.Context, accountID, sessionID, scope, targetID string) (api.StepUpStatus, error) {
	if accountID == "" || sessionID == "" || strings.HasPrefix(sessionID, "pat:") {
		return api.StepUpStatus{Verified: false}, nil
	}
	st, err := s.store()
	if err != nil {
		return api.StepUpStatus{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	docs, err := datastore.FindAll[grantDoc](
		ctx,
		st.Collection(colGrants),
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.In("sessionId", sessionID, "*"),
			datastore.Gt("expiresAt", now),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.StepUpStatus{}, err
	}
	var best api.StepUpStatus
	for _, d := range docs {
		scopeMatch := d.Scope == api.ScopeAll || d.Scope == scope
		targetMatch := d.TargetID == "" || d.TargetID == targetID
		if scopeMatch && targetMatch && d.ExpiresAt > best.ExpiresAt {
			best = api.StepUpStatus{
				Verified:  true,
				Method:    d.Method,
				ExpiresAt: d.ExpiresAt,
			}
		}
	}
	return best, nil
}

func (s *Store) GetStatus(ctx context.Context, accountID, sessionID, clientIP string) (api.StatusView, error) {
	cfg := policy.Load(ctx, s.runtimeCfg)
	view := api.StatusView{
		ClientIP:                         clientIP,
		DownloadIPAllowed:                s.CheckDownloadIP(ctx, clientIP, nil).Allowed,
		SyncIPAllowed:                    s.CheckSyncIP(ctx, clientIP).Allowed,
		RequireStepUpOnACLChange:         cfg.RequireStepUpOnACLChange,
		RequireStepUpOnSensitiveDownload: cfg.RequireStepUpOnSensitiveDownload,
		StepUpTTLMinutes:                 cfg.StepUpTTLMinutes,
		ActiveGrants:                     []api.GrantInfo{},
	}
	if accountID == "" || sessionID == "" {
		return view, nil
	}
	st, err := s.store()
	if err != nil {
		return view, err
	}
	now := clock.Now(s.clock).UnixMilli()
	docs, err := datastore.FindAll[grantDoc](
		ctx,
		st.Collection(colGrants),
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.In("sessionId", sessionID, "*"),
			datastore.Gt("expiresAt", now),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return view, err
	}
	for _, d := range docs {
		view.ActiveGrants = append(view.ActiveGrants, api.GrantInfo{
			Scope:     d.Scope,
			TargetID:  d.TargetID,
			Method:    d.Method,
			ExpiresAt: d.ExpiresAt,
		})
	}
	return view, nil
}

func (s *Store) SendStepUpEmailCode(ctx context.Context, accountID, sessionID string, now int64) (int64, error) {
	if accountID == "" || sessionID == "" || strings.HasPrefix(sessionID, "pat:") {
		return 0, api.ErrForbidden
	}
	if s.accounts == nil || s.mailer == nil {
		return 0, api.ErrMailUnavailable
	}
	acct, found, err := s.accounts.ByAccountID(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if !found || strings.TrimSpace(acct.Email) == "" {
		return 0, api.ErrMailUnavailable
	}
	code, err := generateSixDigitCode()
	if err != nil {
		return 0, err
	}
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	cfg := policy.Load(ctx, s.runtimeCfg)
	cooldownMs := int64(cfg.StepUpEmailCooldownSeconds) * 1000
	if cooldownMs > 0 {
		recent, qErr := datastore.FindAll[challengeDoc](
			ctx,
			st.Collection(colChallenges),
			datastore.Eq("accountId", accountID),
			datastore.WithSort(datastore.Desc("createdAt")),
			datastore.WithLimit(1),
			datastore.WithPrimaryRead(),
		)
		if qErr == nil && len(recent) > 0 && now >= recent[0].CreatedAt && now-recent[0].CreatedAt < cooldownMs {
			return 0, api.ErrRateLimited
		}
	}
	expiresAt := now + challengeTTL.Milliseconds()
	key := accountID + ":" + sessionID
	upd := datastore.NewUpdate().
		Set("challengeKey", key).
		Set("accountId", accountID).
		Set("sessionId", sessionID).
		Set("codeHash", hashCode(accountID, sessionID, code)).
		Set("attempts", 0).
		Set("used", false).
		Set("createdAt", now).
		Set("expiresAt", expiresAt)
	if _, err := st.Collection(colChallenges).UpdateOne(ctx, datastore.Eq("challengeKey", key), upd, datastore.WithUpsert(true)); err != nil {
		return 0, err
	}
	msg := MailMessage{
		Recipient: acct.Email,
		Subject:   "Kanri Step-Up Security Verification Code",
		Text:      fmt.Sprintf("Your Kanri step-up security verification code is: %s\nThis code expires in 10 minutes.", code),
		HTML:      fmt.Sprintf("<p>Your Kanri step-up security verification code is: <strong>%s</strong></p><p>This code expires in 10 minutes.</p>", code),
	}
	if _, err := s.mailer.Deliver(ctx, msg); err != nil {
		return 0, api.ErrMailUnavailable
	}
	return expiresAt, nil
}

func (s *Store) VerifyStepUp(ctx context.Context, in api.VerifyStepUpInput) (api.StepUpStatus, error) {
	if in.AccountID == "" || in.SessionID == "" || strings.HasPrefix(in.SessionID, "pat:") {
		return api.StepUpStatus{}, api.ErrForbidden
	}
	code := strings.TrimSpace(in.Code)
	if len(code) < 6 || len(code) > 12 {
		return api.StepUpStatus{}, api.ErrInvalidInput
	}
	scope := normalizeScope(in.Scope)
	if scope == "" {
		return api.StepUpStatus{}, api.ErrInvalidInput
	}
	method := strings.ToLower(strings.TrimSpace(in.Method))
	switch method {
	case api.MethodTOTP:
		if s.proofs == nil {
			return api.StepUpStatus{}, api.ErrUnavailable
		}
		if err := s.proofs.VerifyStepUpTOTP(ctx, in.AccountID, code); err != nil {
			return api.StepUpStatus{}, api.ErrCodeInvalid
		}
	case api.MethodEmail:
		if err := s.verifyEmailChallenge(ctx, in.AccountID, in.SessionID, code, in.Now); err != nil {
			return api.StepUpStatus{}, err
		}
	default:
		return api.StepUpStatus{}, api.ErrInvalidInput
	}

	st, err := s.store()
	if err != nil {
		return api.StepUpStatus{}, err
	}
	cfg := policy.Load(ctx, s.runtimeCfg)
	expiresAt := in.Now + int64(cfg.StepUpTTLMinutes)*int64(time.Minute/time.Millisecond)
	targetID := strings.TrimSpace(in.TargetID)
	grantKey := in.AccountID + ":" + in.SessionID + ":" + scope + ":" + targetID
	upd := datastore.NewUpdate().
		Set("grantKey", grantKey).
		Set("accountId", in.AccountID).
		Set("sessionId", in.SessionID).
		Set("scope", scope).
		Set("targetId", targetID).
		Set("method", method).
		Set("createdAt", in.Now).
		Set("expiresAt", expiresAt)
	if _, err := st.Collection(colGrants).UpdateOne(ctx, datastore.Eq("grantKey", grantKey), upd, datastore.WithUpsert(true)); err != nil {
		return api.StepUpStatus{}, err
	}
	return api.StepUpStatus{
		Verified:  true,
		Method:    method,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *Store) verifyEmailChallenge(ctx context.Context, accountID, sessionID, code string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	key := accountID + ":" + sessionID
	col := st.Collection(colChallenges)
	var doc challengeDoc
	found, err := col.FindOne(ctx, datastore.Eq("challengeKey", key), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found || doc.Used {
		return api.ErrCodeInvalid
	}
	if doc.ExpiresAt <= now {
		return api.ErrCodeExpired
	}
	if doc.Attempts >= maxChallengeAttempts {
		return api.ErrTooManyAttempts
	}
	wantHash := hashCode(accountID, sessionID, code)
	if subtle.ConstantTimeCompare([]byte(doc.CodeHash), []byte(wantHash)) != 1 {
		_, _ = col.UpdateOne(ctx, datastore.Eq("challengeKey", key), datastore.NewUpdate().Inc("attempts", int64(1)))
		return api.ErrCodeInvalid
	}
	matched, err := col.UpdateOne(
		ctx,
		datastore.And(datastore.Eq("challengeKey", key), datastore.Eq("used", false)),
		datastore.NewUpdate().Set("used", true),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrCodeInvalid
	}
	return nil
}

func normalizeScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", api.ScopeAll:
		return api.ScopeAll
	case api.ScopeDownload:
		return api.ScopeDownload
	case api.ScopeACLChange:
		return api.ScopeACLChange
	default:
		return ""
	}
}

func generateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func hashCode(accountID, sessionID, code string) string {
	sum := sha256.Sum256([]byte(accountID + "|" + sessionID + "|" + code))
	return hex.EncodeToString(sum[:])
}

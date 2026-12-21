package store

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

type scanFindingDoc struct {
	Rule     string `ds:"rule"`
	Category string `ds:"category"`
	Severity string `ds:"severity"`
	Snippet  string `ds:"snippet,omitempty"`
}

type scanEventDoc struct {
	EventID   string           `ds:"eventId"`
	Scanner   string           `ds:"scanner"`
	SHA256    string           `ds:"sha256"`
	Filename  string           `ds:"filename,omitempty"`
	MIMEType  string           `ds:"mimeType,omitempty"`
	SizeBytes int64            `ds:"sizeBytes"`
	ActorID   string           `ds:"actorId,omitempty"`
	Action    string           `ds:"action"`
	Summary   string           `ds:"summary"`
	Findings  []scanFindingDoc `ds:"findings,omitempty"`
	CreatedAt int64            `ds:"createdAt"`
}

func (s *Store) RecordScanEvent(ctx context.Context, ev api.ScanEvent) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	if strings.TrimSpace(ev.EventID) == "" {
		id, _ := uuid.NewV7()
		ev.EventID = id.String()
	}
	if ev.CreatedAt == 0 {
		ev.CreatedAt = clock.Now(s.clock).UnixMilli()
	}
	findings := make([]scanFindingDoc, len(ev.Findings))
	for i, f := range ev.Findings {
		findings[i] = scanFindingDoc(f)
	}
	return st.Collection(colScanEvents).Insert(ctx, scanEventDoc{
		EventID:   ev.EventID,
		Scanner:   ev.Scanner,
		SHA256:    ev.SHA256,
		Filename:  ev.Filename,
		MIMEType:  ev.MIMEType,
		SizeBytes: ev.SizeBytes,
		ActorID:   ev.ActorID,
		Action:    ev.Action,
		Summary:   ev.Summary,
		Findings:  findings,
		CreatedAt: ev.CreatedAt,
	})
}

func (s *Store) ListScanEvents(ctx context.Context, scannerFilter, actionFilter string, limit int) ([]api.ScanEvent, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var conds []datastore.Filter
	if sc := strings.TrimSpace(scannerFilter); sc != "" {
		conds = append(conds, datastore.Eq("scanner", sc))
	}
	if act := strings.TrimSpace(actionFilter); act != "" {
		conds = append(conds, datastore.Eq("action", act))
	}
	filter := datastore.All()
	if len(conds) == 1 {
		filter = conds[0]
	} else if len(conds) > 1 {
		filter = datastore.And(conds...)
	}
	rows, err := datastore.FindAll[scanEventDoc](ctx, st.Collection(colScanEvents), filter,
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.ScanEvent, 0, len(rows))
	for _, r := range rows {
		findings := make([]api.ScanFinding, len(r.Findings))
		for i, f := range r.Findings {
			findings[i] = api.ScanFinding(f)
		}
		out = append(out, api.ScanEvent{
			EventID:   r.EventID,
			Scanner:   r.Scanner,
			SHA256:    r.SHA256,
			Filename:  r.Filename,
			MIMEType:  r.MIMEType,
			SizeBytes: r.SizeBytes,
			ActorID:   r.ActorID,
			Action:    r.Action,
			Summary:   r.Summary,
			Findings:  findings,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// IssueStepUpGrant implements dlp.stepup-grant@1 for passkeys and biometric step-up verification.
func (s *Store) IssueStepUpGrant(ctx context.Context, accountID, method string) (api.StepUpGrantResult, error) {
	return s.issueStepUpGrantForSession(ctx, accountID, "*", method)
}

// IssueSessionStepUpGrant binds a Passkey/biometric step-up grant strictly to a single active session.
func (s *Store) IssueSessionStepUpGrant(ctx context.Context, accountID, sessionID, method string) (api.StepUpGrantResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return api.StepUpGrantResult{}, api.ErrInvalidInput
	}
	return s.issueStepUpGrantForSession(ctx, accountID, sessionID, method)
}

func (s *Store) issueStepUpGrantForSession(ctx context.Context, accountID, sessionID, method string) (api.StepUpGrantResult, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return api.StepUpGrantResult{}, api.ErrInvalidInput
	}
	if strings.TrimSpace(method) == "" {
		method = api.MethodPasskey
	}
	st, err := s.store()
	if err != nil {
		return api.StepUpGrantResult{}, err
	}
	cfg := policy.Load(ctx, s.runtimeCfg)
	now := clock.Now(s.clock)
	expiresAt := now.Add(time.Duration(cfg.StepUpTTLMinutes) * time.Minute).UnixMilli()
	grantKey := accountID + "|" + sessionID + "|" + api.ScopeAll + "|"
	var out grantDoc
	_, err = st.Collection(colGrants).FindOneAndUpdate(
		ctx,
		datastore.Eq("grantKey", grantKey),
		datastore.NewUpdate().
			Set("grantKey", grantKey).
			Set("accountId", accountID).
			Set("sessionId", sessionID).
			Set("scope", api.ScopeAll).
			Set("targetId", "").
			Set("method", method).
			Set("createdAt", now.UnixMilli()).
			Set("expiresAt", expiresAt),
		&out,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.StepUpGrantResult{}, err
	}
	return api.StepUpGrantResult{
		Granted:   true,
		ExpiresAt: expiresAt,
		Method:    method,
	}, nil
}

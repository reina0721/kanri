package session

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

const (
	QuizPassTTL              = 30 * time.Minute
	QuizPassThresholdPercent = 80
)

var (
	ErrInvalidPolicyInput = errors.New("invalid registration policy or quiz input")
	ErrPolicyStoreAbsent  = errors.New("registration policy storage unavailable")
)

// PublicQuizQuestion is the domain projection of an entrance quiz question without CorrectIndex.
type PublicQuizQuestion struct {
	QuestionID string
	Prompt     string
	Options    []string
}

// QuizSubmitResult describes the grading outcome and optional single-use pass token.
type QuizSubmitResult struct {
	Passed        bool
	Score         int
	Correct       int
	Total         int
	QuizPassToken string
	ExpiresAt     int64
}

func (s *Accounts) GetRegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		return api.RegistrationPolicy{Mode: api.RegistrationModeInviteOnly}, nil
	}
	return ps.GetRegistrationPolicy(ctx)
}

func (s *Accounts) UpdateRegistrationPolicy(ctx context.Context, actor access.Principal, mode string) (api.RegistrationPolicy, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case api.RegistrationModeInviteOnly, api.RegistrationModeOpen, api.RegistrationModeQuizPass, api.RegistrationModeClosed:
	default:
		return api.RegistrationPolicy{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.registration_policy.update"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("registration_policy", "default"),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		event.Outcome = audit.Failed
		return api.RegistrationPolicy{}, ErrPolicyStoreAbsent
	}
	res, err := ps.SetRegistrationPolicy(ctx, mode, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		return api.RegistrationPolicy{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

func (s *Accounts) GetEntranceQuiz(ctx context.Context) ([]PublicQuizQuestion, error) {
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		return nil, ErrPolicyStoreAbsent
	}
	questions, err := ps.ListQuizQuestions(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]PublicQuizQuestion, 0, len(questions))
	for _, q := range questions {
		out = append(out, PublicQuizQuestion{
			QuestionID: q.QuestionID,
			Prompt:     q.Prompt,
			Options:    append([]string(nil), q.Options...),
		})
	}
	shuffleQuestions(out)
	return out, nil
}

func shuffleQuestions(items []PublicQuizQuestion) {
	for i := len(items) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return
		}
		j := int(n.Int64())
		items[i], items[j] = items[j], items[i]
	}
}

func (s *Accounts) SubmitEntranceQuiz(ctx context.Context, answers map[string]int) (QuizSubmitResult, error) {
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		return QuizSubmitResult{}, ErrPolicyStoreAbsent
	}
	questions, err := ps.ListQuizQuestions(ctx, true)
	if err != nil {
		return QuizSubmitResult{}, err
	}
	if len(questions) == 0 {
		return QuizSubmitResult{}, ErrPolicyStoreAbsent
	}
	correct := 0
	for _, q := range questions {
		if ans, answered := answers[q.QuestionID]; answered && ans == q.CorrectIndex {
			correct++
		}
	}
	total := len(questions)
	score := (correct * 100) / total
	passed := correct*100 >= QuizPassThresholdPercent*total
	result := QuizSubmitResult{
		Passed:  passed,
		Score:   score,
		Correct: correct,
		Total:   total,
	}
	if !passed {
		return result, nil
	}
	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		return QuizSubmitResult{}, err
	}
	now := clock.Now(s.Clock).UnixMilli()
	expiresAt := now + QuizPassTTL.Milliseconds()
	if err := ps.CreateQuizPass(ctx, credentials.HashSessionToken(rawToken), score, true, now, expiresAt); err != nil {
		return QuizSubmitResult{}, err
	}
	result.QuizPassToken = rawToken
	result.ExpiresAt = expiresAt
	return result, nil
}

func (s *Accounts) UpdateEntranceQuiz(ctx context.Context, actor access.Principal, questions []api.QuizQuestion) ([]api.QuizQuestion, error) {
	if len(questions) == 0 || len(questions) > 100 {
		return nil, ErrInvalidPolicyInput
	}
	seen := make(map[string]bool, len(questions))
	cleaned := make([]api.QuizQuestion, 0, len(questions))
	for _, q := range questions {
		id := strings.TrimSpace(q.QuestionID)
		prompt := strings.TrimSpace(q.Prompt)
		if id == "" || len(id) > 64 || seen[id] || prompt == "" || utf8.RuneCountInString(prompt) > 500 {
			return nil, ErrInvalidPolicyInput
		}
		if len(q.Options) < 2 || len(q.Options) > 10 {
			return nil, ErrInvalidPolicyInput
		}
		opts := make([]string, 0, len(q.Options))
		for _, opt := range q.Options {
			trimmed := strings.TrimSpace(opt)
			if trimmed == "" || utf8.RuneCountInString(trimmed) > 300 {
				return nil, ErrInvalidPolicyInput
			}
			opts = append(opts, trimmed)
		}
		if q.CorrectIndex < 0 || q.CorrectIndex >= len(opts) {
			return nil, ErrInvalidPolicyInput
		}
		seen[id] = true
		cleaned = append(cleaned, api.QuizQuestion{
			QuestionID:   id,
			Prompt:       prompt,
			Options:      opts,
			CorrectIndex: q.CorrectIndex,
			Active:       q.Active,
		})
	}
	event := audit.Event{
		Action:  audit.Define("accounts.entrance_quiz.update"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("entrance_quiz", "bank"),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		event.Outcome = audit.Failed
		return nil, ErrPolicyStoreAbsent
	}
	updated, err := ps.ReplaceQuizQuestions(ctx, cleaned, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		event.Outcome = audit.WriteFailure(err)
		return nil, err
	}
	event.Outcome = audit.Succeeded
	return updated, nil
}

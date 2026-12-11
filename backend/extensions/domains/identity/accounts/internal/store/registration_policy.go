package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

const registrationPolicyDefaultID = "default"

type registrationPolicyDoc struct {
	ID        string `ds:"_id"`
	Mode      string `ds:"mode"`
	UpdatedAt int64  `ds:"updatedAt"`
	UpdatedBy string `ds:"updatedBy,omitempty"`
}

type quizQuestionDoc struct {
	QuestionID   string   `ds:"questionId"`
	Prompt       string   `ds:"prompt"`
	Options      []string `ds:"options"`
	CorrectIndex int      `ds:"correctIndex"`
	Active       bool     `ds:"active"`
	Order        int      `ds:"order"`
	UpdatedAt    int64    `ds:"updatedAt,omitempty"`
	UpdatedBy    string   `ds:"updatedBy,omitempty"`
}

type quizPassDoc struct {
	TokenHash     string    `ds:"tokenHash"`
	Score         int       `ds:"score"`
	Passed        bool      `ds:"passed"`
	UsedAt        *int64    `ds:"usedAt,omitempty"`
	CreatedAt     int64     `ds:"createdAt"`
	ExpiresAt     int64     `ds:"expiresAt"`
	ExpiresAtDate time.Time `ds:"expiresAtDate"`
}

// GetRegistrationPolicy returns the active registration admission policy, defaulting to invite_only.
func (s *Store) GetRegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	col, err := s.col(ColRegistrationPolicies)
	if err != nil {
		return api.RegistrationPolicy{}, err
	}
	var doc registrationPolicyDoc
	found, err := col.FindOne(ctx, datastore.Eq("_id", registrationPolicyDefaultID), &doc)
	if err != nil {
		return api.RegistrationPolicy{}, err
	}
	if !found {
		return api.RegistrationPolicy{Mode: api.RegistrationModeInviteOnly}, nil
	}
	mode := doc.Mode
	if mode == "" {
		mode = api.RegistrationModeInviteOnly
	}
	return api.RegistrationPolicy{
		Mode:      mode,
		UpdatedAt: doc.UpdatedAt,
		UpdatedBy: doc.UpdatedBy,
	}, nil
}

// SetRegistrationPolicy upserts the singleton registration policy document.
func (s *Store) SetRegistrationPolicy(ctx context.Context, mode, updatedBy string, now int64) (api.RegistrationPolicy, error) {
	switch mode {
	case api.RegistrationModeInviteOnly, api.RegistrationModeOpen, api.RegistrationModeQuizPass, api.RegistrationModeClosed:
	default:
		return api.RegistrationPolicy{}, errors.New("invalid registration mode")
	}
	col, err := s.col(ColRegistrationPolicies)
	if err != nil {
		return api.RegistrationPolicy{}, err
	}
	doc := registrationPolicyDoc{
		ID:        registrationPolicyDefaultID,
		Mode:      mode,
		UpdatedAt: now,
		UpdatedBy: updatedBy,
	}
	if _, err := col.Replace(ctx,
		datastore.Eq("_id", registrationPolicyDefaultID),
		doc,
		datastore.WithUpsert(true),
	); err != nil {
		return api.RegistrationPolicy{}, err
	}
	return api.RegistrationPolicy{
		Mode:      doc.Mode,
		UpdatedAt: doc.UpdatedAt,
		UpdatedBy: doc.UpdatedBy,
	}, nil
}

// ListQuizQuestions returns entrance quiz questions from entrance-quiz-bank.
// When activeOnly is true and the bank has no active questions configured, returns built-in defaults.
func (s *Store) ListQuizQuestions(ctx context.Context, activeOnly bool) ([]api.QuizQuestion, error) {
	col, err := s.col(ColEntranceQuizBank)
	if err != nil {
		return nil, err
	}
	filter := datastore.All()
	if activeOnly {
		filter = datastore.Eq("active", true)
	}
	docs, err := datastore.FindAll[quizQuestionDoc](ctx, col, filter,
		datastore.WithSort(datastore.Asc("order"), datastore.Asc("questionId")),
		datastore.WithLimit(200),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.QuizQuestion, 0, len(docs))
	for _, doc := range docs {
		out = append(out, api.QuizQuestion{
			QuestionID:   doc.QuestionID,
			Prompt:       doc.Prompt,
			Options:      doc.Options,
			CorrectIndex: doc.CorrectIndex,
			Active:       doc.Active,
		})
	}
	if activeOnly && len(out) == 0 {
		return defaultEntranceQuizQuestions(), nil
	}
	return out, nil
}

// ReplaceQuizQuestions replaces all questions in entrance-quiz-bank atomically.
func (s *Store) ReplaceQuizQuestions(ctx context.Context, questions []api.QuizQuestion, updatedBy string, now int64) ([]api.QuizQuestion, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs := make([]any, 0, len(questions))
	normalized := make([]api.QuizQuestion, 0, len(questions))
	for i, q := range questions {
		item := api.QuizQuestion{
			QuestionID:   strings.TrimSpace(q.QuestionID),
			Prompt:       strings.TrimSpace(q.Prompt),
			Options:      append([]string(nil), q.Options...),
			CorrectIndex: q.CorrectIndex,
			Active:       q.Active,
		}
		normalized = append(normalized, item)
		docs = append(docs, quizQuestionDoc{
			QuestionID:   item.QuestionID,
			Prompt:       item.Prompt,
			Options:      item.Options,
			CorrectIndex: item.CorrectIndex,
			Active:       item.Active,
			Order:        i,
			UpdatedAt:    now,
			UpdatedBy:    updatedBy,
		})
	}
	if err := st.WithinTx(ctx, func(wctx context.Context) error {
		col := st.Collection(ColEntranceQuizBank)
		if _, err := col.DeleteMany(wctx, datastore.All()); err != nil {
			return err
		}
		if len(docs) == 0 {
			return nil
		}
		batch := make([]any, len(docs))
		for i := range docs {
			batch[i] = docs[i]
		}
		return datastore.InsertBatch(wctx, st, ColEntranceQuizBank, batch)
	}); err != nil {
		return nil, err
	}
	return normalized, nil
}

// CreateQuizPass stores a hashed single-use entrance quiz pass with TTL expiry.
func (s *Store) CreateQuizPass(ctx context.Context, tokenHash string, score int, passed bool, now, expiresAt int64) error {
	col, err := s.col(ColEntranceQuizPasses)
	if err != nil {
		return err
	}
	doc := quizPassDoc{
		TokenHash:     tokenHash,
		Score:         score,
		Passed:        passed,
		CreatedAt:     now,
		ExpiresAt:     expiresAt,
		ExpiresAtDate: time.UnixMilli(expiresAt).UTC(),
	}
	return col.Insert(ctx, doc)
}

// CheckQuizPass reports whether a hashed quiz pass is currently valid and unused without consuming it.
func (s *Store) CheckQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	col, err := s.col(ColEntranceQuizPasses)
	if err != nil {
		return false, err
	}
	var doc quizPassDoc
	return col.FindOne(ctx,
		datastore.And(
			datastore.Eq("tokenHash", tokenHash),
			datastore.Eq("passed", true),
			datastore.Eq("usedAt", nil),
			datastore.Gt("expiresAt", now),
		),
		&doc,
	)
}

// ConsumeQuizPass atomically marks a valid unused quiz pass as consumed via compare-and-swap.
func (s *Store) ConsumeQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	col, err := s.col(ColEntranceQuizPasses)
	if err != nil {
		return false, err
	}
	var consumed quizPassDoc
	return col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("tokenHash", tokenHash),
			datastore.Eq("passed", true),
			datastore.Eq("usedAt", nil),
			datastore.Gt("expiresAt", now),
		),
		datastore.NewUpdate().Set("usedAt", now),
		&consumed,
		datastore.WithReturnAfter(false),
	)
}

func defaultEntranceQuizQuestions() []api.QuizQuestion {
	return []api.QuizQuestion{
		{
			QuestionID: "default-q1",
			Prompt:     "How should you handle disagreements in video comments or community threads?",
			Options: []string{
				"Attack the author personally and encourage others to harass them",
				"Discuss constructively, respect others, and report rule violations",
				"Spam unrelated links to bury the thread",
				"Share the author's private contact information",
			},
			CorrectIndex: 1,
			Active:       true,
		},
		{
			QuestionID: "default-q2",
			Prompt:     "When uploading a video or reposting a derivative work created by someone else, what is required?",
			Options: []string{
				"Remove original credits and claim full authorship",
				"Obtain authorization or follow the license terms and credit the original creator",
				"Re-encode at lower bitrate so detection fails",
				"Upload without tags or attribution",
			},
			CorrectIndex: 1,
			Active:       true,
		},
		{
			QuestionID: "default-q3",
			Prompt:     "Which practice best protects your Kanri account security?",
			Options: []string{
				"Reuse the same short password across all websites",
				"Share your email verification codes with friends",
				"Use a unique strong password, enable 2FA, and keep verification codes private",
				"Post your session cookies in bug reports",
			},
			CorrectIndex: 2,
			Active:       true,
		},
		{
			QuestionID: "default-q4",
			Prompt:     "What should you do when you spot spoilers or age-restricted themes in community posts?",
			Options: []string{
				"Use appropriate content ratings and spoiler warnings where applicable",
				"Put major plot spoilers directly in titles to get more clicks",
				"Ignore all rating labels",
				"Bypass moderation filters using obfuscated symbols",
			},
			CorrectIndex: 0,
			Active:       true,
		},
		{
			QuestionID: "default-q5",
			Prompt:     "What is the proper etiquette for danmaku (scrolling bullet comments)?",
			Options: []string{
				"Flood the screen with large repetitive text to block the video",
				"Keep comments relevant, avoid spoilers, and avoid covering subtitles",
				"Post advertisements and phishing URLs",
				"Use offensive slurs to provoke arguments",
			},
			CorrectIndex: 1,
			Active:       true,
		},
	}
}

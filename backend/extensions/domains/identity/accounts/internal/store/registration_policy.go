package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const registrationPolicyDefaultID = "default"

type registrationPolicyDoc struct {
	ID        string `bson:"_id"`
	Mode      string `bson:"mode"`
	UpdatedAt int64  `bson:"updatedAt"`
	UpdatedBy string `bson:"updatedBy,omitempty"`
}

type quizQuestionDoc struct {
	QuestionID   string   `bson:"questionId"`
	Prompt       string   `bson:"prompt"`
	Options      []string `bson:"options"`
	CorrectIndex int      `bson:"correctIndex"`
	Active       bool     `bson:"active"`
	Order        int      `bson:"order"`
	UpdatedAt    int64    `bson:"updatedAt,omitempty"`
	UpdatedBy    string   `bson:"updatedBy,omitempty"`
}

type quizPassDoc struct {
	TokenHash     string    `bson:"tokenHash"`
	Score         int       `bson:"score"`
	Passed        bool      `bson:"passed"`
	UsedAt        *int64    `bson:"usedAt,omitempty"`
	CreatedAt     int64     `bson:"createdAt"`
	ExpiresAt     int64     `bson:"expiresAt"`
	ExpiresAtDate time.Time `bson:"expiresAtDate"`
}

func (s *Store) registrationPolicies() *mongo.Collection {
	return dbconn.Database(s.db).Collection("registration-policies", options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) entranceQuizBank() *mongo.Collection {
	return dbconn.Database(s.db).Collection("entrance-quiz-bank", options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) entranceQuizPasses() *mongo.Collection {
	return dbconn.Database(s.db).Collection("entrance-quiz-passes", options.Collection().SetReadPreference(readpref.Primary()))
}

// GetRegistrationPolicy returns the active registration admission policy, defaulting to invite_only.
func (s *Store) GetRegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	var doc registrationPolicyDoc
	err := s.registrationPolicies().FindOne(ctx, bson.M{"_id": registrationPolicyDefaultID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.RegistrationPolicy{Mode: api.RegistrationModeInviteOnly}, nil
	}
	if err != nil {
		return api.RegistrationPolicy{}, err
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
	case api.RegistrationModeInviteOnly, api.RegistrationModeOpen, api.RegistrationModeQuizPass:
	default:
		return api.RegistrationPolicy{}, errors.New("invalid registration mode")
	}
	doc := registrationPolicyDoc{
		ID:        registrationPolicyDefaultID,
		Mode:      mode,
		UpdatedAt: now,
		UpdatedBy: updatedBy,
	}
	if _, err := s.registrationPolicies().ReplaceOne(ctx,
		bson.M{"_id": registrationPolicyDefaultID},
		doc,
		options.Replace().SetUpsert(true),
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
	filter := bson.M{}
	if activeOnly {
		filter["active"] = true
	}
	cur, err := s.entranceQuizBank().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "order", Value: 1}, {Key: "questionId", Value: 1}}).SetLimit(200))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.QuizQuestion, 0, 16)
	for cur.Next(ctx) {
		var doc quizQuestionDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		out = append(out, api.QuizQuestion{
			QuestionID:   doc.QuestionID,
			Prompt:       doc.Prompt,
			Options:      doc.Options,
			CorrectIndex: doc.CorrectIndex,
			Active:       doc.Active,
		})
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	if activeOnly && len(out) == 0 {
		return defaultEntranceQuizQuestions(), nil
	}
	return out, nil
}

// ReplaceQuizQuestions replaces all questions in entrance-quiz-bank atomically when a transactor is available.
func (s *Store) ReplaceQuizQuestions(ctx context.Context, questions []api.QuizQuestion, updatedBy string, now int64) ([]api.QuizQuestion, error) {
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
	write := func(wctx context.Context) error {
		if _, err := s.entranceQuizBank().DeleteMany(wctx, bson.M{}); err != nil {
			return err
		}
		if len(docs) == 0 {
			return nil
		}
		_, err := s.entranceQuizBank().InsertMany(wctx, docs)
		return err
	}
	if s.tx != nil {
		if err := s.tx.Within(ctx, write); err != nil {
			return nil, err
		}
	} else {
		if err := write(ctx); err != nil {
			return nil, err
		}
	}
	return normalized, nil
}

// CreateQuizPass stores a hashed single-use entrance quiz pass with TTL expiry.
func (s *Store) CreateQuizPass(ctx context.Context, tokenHash string, score int, passed bool, now, expiresAt int64) error {
	doc := quizPassDoc{
		TokenHash:     tokenHash,
		Score:         score,
		Passed:        passed,
		CreatedAt:     now,
		ExpiresAt:     expiresAt,
		ExpiresAtDate: time.UnixMilli(expiresAt).UTC(),
	}
	_, err := s.entranceQuizPasses().InsertOne(ctx, doc)
	return err
}

// CheckQuizPass reports whether a hashed quiz pass is currently valid and unused without consuming it.
func (s *Store) CheckQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	err := s.entranceQuizPasses().FindOne(ctx,
		bson.M{"tokenHash": tokenHash, "passed": true, "usedAt": nil, "expiresAt": bson.M{"$gt": now}},
		options.FindOne().SetProjection(bson.M{"_id": 1}),
	).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return err == nil, err
}

// ConsumeQuizPass atomically marks a valid unused quiz pass as consumed via compare-and-swap.
func (s *Store) ConsumeQuizPass(ctx context.Context, tokenHash string, now int64) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	var consumed quizPassDoc
	err := s.entranceQuizPasses().FindOneAndUpdate(ctx,
		bson.M{"tokenHash": tokenHash, "passed": true, "usedAt": nil, "expiresAt": bson.M{"$gt": now}},
		bson.M{"$set": bson.M{"usedAt": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before).SetProjection(bson.M{"tokenHash": 1}),
	).Decode(&consumed)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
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

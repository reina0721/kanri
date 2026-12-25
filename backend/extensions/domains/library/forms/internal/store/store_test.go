package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
)

func openTestFormsStore(t *testing.T) (*Store, datastore.Handle) {
	t.Helper()
	ms := memstore.New("forms")
	router := memstore.NewRouter(ms, nil)
	h := router.For(OwnerID)
	return New(Deps{Handle: h}), h
}

func TestFormsQuizAnswerKeyZeroLeakAndScoringAndCloneIsolation(t *testing.T) {
	st, h := openTestFormsStore(t)
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	// 1. Save a quiz_exam form with answer key, explanation, and an attachment question.
	saved, err := st.SaveForm(ctx, "sp1", "n_form1", api.FormDefinition{
		Title: "Onboarding Security Quiz",
		Mode:  api.FormModeQuizExam,
		ScoringConfig: api.ScoringConfig{
			Enabled:             true,
			TotalPoints:         100,
			PassingScore:        60,
			RevealScoreOnSubmit: true,
			RevealAnswers:       true,
			Bands:               []api.ScoreBand{{MinScore: 60, MaxScore: 100, Label: "Passed", Feedback: "Great job!"}},
		},
		Questions: []api.FormQuestion{
			{
				QuestionID:        "q1",
				PageID:            "page_1",
				Type:              api.QSingleChoice,
				Title:             "Which protocol encrypts HTTPS?",
				Required:          true,
				Points:            100,
				AnswerExplanation: "TLS encrypts HTTPS traffic.",
				Options: []api.QuestionOption{
					{OptionID: "opt_a", Label: "TLS", IsCorrect: true, Points: 100},
					{OptionID: "opt_b", Label: "FTP", IsCorrect: false, Points: 0},
				},
			},
			{
				QuestionID: "q2",
				PageID:     "page_1",
				Type:       api.QAttachment,
				Title:      "Upload signed NDA",
				Validation: api.QuestionValidation{AllowedMIMEs: []string{"application/pdf"}, MaxFileBytes: 1024 * 1024},
			},
		},
	}, admin, 1000)
	if err != nil {
		t.Fatalf("SaveForm: %v", err)
	}

	// 2. Open public anonymous collection with max 1 per user.
	status := "collecting"
	scope := "public_anonymous"
	maxPerUser := 1
	pol, err := st.UpdatePolicy(ctx, "sp1", "n_form1", api.UpdatePolicyInput{
		Status:                &status,
		AccessScope:           &scope,
		MaxSubmissionsPerUser: &maxPerUser,
	}, admin, 1001)
	if err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}

	// 3. Public GET MUST strictly strip answer keys and explanations before submission!
	pubView, err := st.GetPublicForm(ctx, pol.ShareToken, "", nil)
	if err != nil {
		t.Fatalf("GetPublicForm: %v", err)
	}
	if pubView.Questions[0].AnswerExplanation != "" {
		t.Fatalf("expected stripped AnswerExplanation, got %q", pubView.Questions[0].AnswerExplanation)
	}
	for _, opt := range pubView.Questions[0].Options {
		if opt.IsCorrect || opt.Points != 0 {
			t.Fatalf("answer key leaked in public view: %+v", opt)
		}
	}

	// 4. Guest upload grant succeeds ONLY for attachment question, denied for non-attachment question.
	grant, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "q2", nil, 1002)
	if err != nil || grant.Token == "" || grant.MaxBytes != 1024*1024 {
		t.Fatalf("IssueGuestUploadGrant(q2) = %+v, %v", grant, err)
	}
	if _, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "q1", nil, 1003); err != api.ErrUploadGrantDenied {
		t.Fatalf("expected ErrUploadGrantDenied for non-attachment question, got %v", err)
	}

	// 5. Submit quiz answer and verify server-side auto-scoring + submission limit enforcement.
	sub, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "guest_1", map[string]any{"q1": "opt_a"}, 42, nil, 1004)
	if err != nil {
		t.Fatalf("SubmitPublicForm: %v", err)
	}
	if sub.QuizResult == nil || sub.QuizResult.TotalEarned != 100 || !sub.QuizResult.Passed || sub.QuizResult.BandLabel != "Passed" {
		t.Fatalf("unexpected quiz result: %+v", sub.QuizResult)
	}
	if _, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "guest_1", map[string]any{"q1": "opt_b"}, 10, nil, 1005); err != api.ErrSubmissionLimit {
		t.Fatalf("expected ErrSubmissionLimit on duplicate guest submit, got %v", err)
	}

	// 6. Lifecycle hook deep-clone creates independent schema with fresh empty submissions & new share token!
	hook := NewNodeLifecycleHook(h)
	if err := hook.CloneNodeData(ctx, "sp1", "n_form1", "sp1", "n_form2", "u_admin", 1010); err != nil {
		t.Fatalf("CloneNodeData: %v", err)
	}
	clonedDef, err := st.GetForm(ctx, "sp1", "n_form2", admin)
	if err != nil || clonedDef.FormID == saved.FormID || len(clonedDef.Questions) != 2 {
		t.Fatalf("cloned form mismatch: %+v, %v", clonedDef, err)
	}
	clonedPol, _ := st.GetPolicy(ctx, "sp1", "n_form2", admin)
	if clonedPol.ShareToken == pol.ShareToken || clonedPol.Status != "draft" {
		t.Fatalf("cloned policy must have fresh token & draft status: %+v", clonedPol)
	}
	clonedSubs, total, _ := st.ListSubmissions(ctx, "sp1", "n_form2", admin, 1, 20)
	if total != 0 || len(clonedSubs) != 0 {
		t.Fatalf("cloned form must have 0 submissions, got %d", total)
	}
}

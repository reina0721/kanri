package store

import (
	"context"
	"strings"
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

func TestFormsSurveyIntakeAndUploadGrantAndCloneIsolation(t *testing.T) {
	st, h := openTestFormsStore(t)
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	// 0. Reject removed quiz_exam mode cleanly.
	if _, err := st.SaveForm(ctx, "sp1", "n_form1", api.FormDefinition{
		Title: "Legacy Quiz",
		Mode:  api.FormMode("quiz_exam"),
	}, admin, 999); err != api.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput for removed quiz_exam mode, got %v", err)
	}

	// 1. Save a survey form with NPS, choice, and attachment questions.
	saved, err := st.SaveForm(ctx, "sp1", "n_form1", api.FormDefinition{
		Title: "Product Feedback Survey",
		Mode:  api.FormModeSurvey,
		Questions: []api.FormQuestion{
			{
				QuestionID: "q1",
				PageID:     "page_1",
				Type:       api.QSingleChoice,
				Title:      "Favorite workspace feature?",
				Required:   true,
				Options: []api.QuestionOption{
					{OptionID: "opt_a", Label: "Cloud Docs"},
					{OptionID: "opt_b", Label: "Kanri Base"},
				},
			},
			{
				QuestionID: "q2",
				PageID:     "page_1",
				Type:       api.QAttachment,
				Title:      "Upload screenshot",
				Validation: api.QuestionValidation{AllowedMIMEs: []string{"image/png"}, MaxFileBytes: 1024 * 1024},
			},
			{
				QuestionID: "q3",
				PageID:     "page_1",
				Type:       api.QNPS,
				Title:      "How likely are you to recommend Kanri?",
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

	// 3. Public GET returns clean schema.
	pubView, err := st.GetPublicForm(ctx, pol.ShareToken, "", nil)
	if err != nil || pubView.Mode != api.FormModeSurvey || len(pubView.Questions) != 3 {
		t.Fatalf("GetPublicForm: %+v, %v", pubView, err)
	}

	// 4. Guest upload grant succeeds ONLY for attachment question, denied for non-attachment question.
	grant, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "q2", nil, 1002)
	if err != nil || grant.Token == "" || grant.MaxBytes != 1024*1024 {
		t.Fatalf("IssueGuestUploadGrant(q2) = %+v, %v", grant, err)
	}
	if _, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "q1", nil, 1003); err != api.ErrUploadGrantDenied {
		t.Fatalf("expected ErrUploadGrantDenied for non-attachment question, got %v", err)
	}

	// 5. Submit response with formula-injection payload & verify anonymous identity stripping + limit.
	sub, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "guest_1", map[string]any{
		"q1": "=cmd|' /C calc'!A0",
		"q3": float64(10),
	}, 42, &admin, 1004)
	if err != nil {
		t.Fatalf("SubmitPublicForm: %v", err)
	}
	if sub.SubmitterAccountID != "" {
		t.Fatalf("expected empty SubmitterAccountID in public_anonymous mode, got %q", sub.SubmitterAccountID)
	}
	if _, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "guest_1", map[string]any{"q1": "opt_b"}, 10, nil, 1005); err != api.ErrSubmissionLimit {
		t.Fatalf("expected ErrSubmissionLimit on duplicate guest submit, got %v", err)
	}

	// 6. Export CSV escapes formula-injection leading characters.
	csvBytes, _, err := st.ExportSubmissionsCSV(ctx, "sp1", "n_form1", admin)
	if err != nil {
		t.Fatalf("ExportSubmissionsCSV: %v", err)
	}
	if !strings.Contains(string(csvBytes), "'=cmd") {
		t.Fatalf("expected CSV formula escaping, got:\n%s", string(csvBytes))
	}

	// 7. Analytics calculates NPS cleanly.
	analytics, err := st.GetAnalytics(ctx, "sp1", "n_form1", admin)
	if err != nil || analytics.TotalSubmissions != 1 {
		t.Fatalf("GetAnalytics: %+v, %v", analytics, err)
	}

	// 8. Lifecycle hook deep-clone creates independent schema with fresh empty submissions & new share token.
	hook := NewNodeLifecycleHook(h)
	if err := hook.CloneNodeData(ctx, "sp1", "n_form1", "sp1", "n_form2", "u_admin", 1010); err != nil {
		t.Fatalf("CloneNodeData: %v", err)
	}
	clonedDef, err := st.GetForm(ctx, "sp1", "n_form2", admin)
	if err != nil || clonedDef.FormID == saved.FormID || len(clonedDef.Questions) != 3 {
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

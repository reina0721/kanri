package store

import (
	"context"
	"strings"
	"testing"
	"time"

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
	pubView, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, nil)
	if err != nil || pubView.Mode != api.FormModeSurvey || len(pubView.Questions) != 3 || pubView.EffectiveState != "accepting" {
		t.Fatalf("GetPublicForm: %+v, %v", pubView, err)
	}

	// 4. Guest upload grant succeeds ONLY for attachment question, denied for non-attachment question.
	grant, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "", "q2", nil, 1002)
	if err != nil || grant.Token == "" || grant.MaxBytes != 1024*1024 {
		t.Fatalf("IssueGuestUploadGrant(q2) = %+v, %v", grant, err)
	}
	if _, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "", "q1", nil, 1003); err != api.ErrUploadGrantDenied {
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

func TestAdminListFormsFilteringAndPagination(t *testing.T) {
	st, _ := openTestFormsStore(t)
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	type seed struct {
		spaceID     string
		nodeID      string
		title       string
		intro       string
		status      string
		accessScope string
		ts          int64
	}
	seeds := []seed{
		{spaceID: "sp_alpha", nodeID: "n1", title: "Product Feedback Survey", intro: "Quarterly NPS pulse", status: "collecting", accessScope: "public_anonymous", ts: 1001},
		{spaceID: "sp_alpha", nodeID: "n2", title: "Vendor Intake Form", intro: "Security onboarding checklist", status: "paused", accessScope: "org_authenticated", ts: 1002},
		{spaceID: "sp_alpha", nodeID: "n3", title: "Bug Triage Intake", intro: "Customer escalation queue", status: "collecting", accessScope: "org_authenticated", ts: 1003},
		{spaceID: "sp_beta", nodeID: "n4", title: "Beta Feedback Form", intro: "Early access impressions", status: "closed", accessScope: "public_anonymous", ts: 1004},
		{spaceID: "sp_beta", nodeID: "n5", title: "Release Signoff", intro: "Pre-launch readiness check", status: "collecting", accessScope: "org_scoped_teams_roles", ts: 1005},
	}

	shareTokens := make(map[string]string, len(seeds))
	for _, sd := range seeds {
		if _, err := st.SaveForm(ctx, sd.spaceID, sd.nodeID, api.FormDefinition{
			Title:        sd.title,
			Mode:         api.FormModeSurvey,
			HeaderConfig: api.FormHeaderConfig{Intro: sd.intro},
		}, admin, sd.ts); err != nil {
			t.Fatalf("SaveForm(%s/%s): %v", sd.spaceID, sd.nodeID, err)
		}
		status := sd.status
		scope := sd.accessScope
		pol, err := st.UpdatePolicy(ctx, sd.spaceID, sd.nodeID, api.UpdatePolicyInput{
			Status:      &status,
			AccessScope: &scope,
		}, admin, sd.ts)
		if err != nil {
			t.Fatalf("UpdatePolicy(%s/%s): %v", sd.spaceID, sd.nodeID, err)
		}
		shareTokens[sd.nodeID] = pol.ShareToken
	}

	// 1. Filter by spaceId + verify descending updatedAt order and pagination.
	page1, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		SpaceID:  "sp_alpha",
		Page:     1,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("AdminListForms(sp_alpha, page 1): %v", err)
	}
	if page1.Total != 3 || page1.Page != 1 || page1.PageSize != 2 || len(page1.Items) != 2 {
		t.Fatalf("unexpected page1 result: %+v", page1)
	}
	if page1.Items[0].NodeID != "n3" || page1.Items[1].NodeID != "n2" {
		t.Fatalf("expected updatedAt DESC order [n3, n2], got [%s, %s]", page1.Items[0].NodeID, page1.Items[1].NodeID)
	}

	page2, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		SpaceID:  "sp_alpha",
		Page:     2,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("AdminListForms(sp_alpha, page 2): %v", err)
	}
	if page2.Total != 3 || len(page2.Items) != 1 || page2.Items[0].NodeID != "n1" {
		t.Fatalf("unexpected page2 result: %+v", page2)
	}

	// 2. Case-insensitive q match on title across spaces, with pagination.
	qTitle, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		Query:    "FEEDBACK",
		Page:     1,
		PageSize: 1,
	})
	if err != nil {
		t.Fatalf("AdminListForms(q=FEEDBACK): %v", err)
	}
	if qTitle.Total != 2 || len(qTitle.Items) != 1 || qTitle.Items[0].NodeID != "n4" {
		t.Fatalf("expected 2 total and n4 on page 1 for q=FEEDBACK, got %+v", qTitle)
	}
	qTitlePage2, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		Query:    "FEEDBACK",
		Page:     2,
		PageSize: 1,
	})
	if err != nil || qTitlePage2.Total != 2 || len(qTitlePage2.Items) != 1 || qTitlePage2.Items[0].NodeID != "n1" {
		t.Fatalf("expected n1 on page 2 for q=FEEDBACK, got %+v, err=%v", qTitlePage2, err)
	}
	qTitleOutOfRange, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		Query:    "FEEDBACK",
		Page:     5,
		PageSize: 1,
	})
	if err != nil || qTitleOutOfRange.Total != 2 || qTitleOutOfRange.Items == nil || len(qTitleOutOfRange.Items) != 0 {
		t.Fatalf("expected empty non-nil slice with total=2 on out-of-range page, got %+v, err=%v", qTitleOutOfRange, err)
	}

	// 3. Case-insensitive q match on description (HeaderConfig.Intro).
	qDesc, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		Query: "ONBOARDING",
	})
	if err != nil || qDesc.Total != 1 || len(qDesc.Items) != 1 || qDesc.Items[0].NodeID != "n2" {
		t.Fatalf("expected n2 for description query ONBOARDING, got %+v, err=%v", qDesc, err)
	}

	// 4. Case-insensitive q match on share slug (shareToken).
	slugNeedle := strings.ToUpper(shareTokens["n5"][4:12])
	qSlug, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		Query: slugNeedle,
	})
	if err != nil || qSlug.Total != 1 || len(qSlug.Items) != 1 || qSlug.Items[0].NodeID != "n5" {
		t.Fatalf("expected n5 for slug query %q, got %+v, err=%v", slugNeedle, qSlug, err)
	}

	// 5. Combined spaceId + status + accessScope + q filters.
	combined, err := st.AdminListForms(ctx, api.AdminListFormsFilter{
		SpaceID:     "sp_alpha",
		Status:      "collecting",
		AccessScope: "org_authenticated",
		Query:       "triage",
		Page:        1,
		PageSize:    10,
	})
	if err != nil || combined.Total != 1 || len(combined.Items) != 1 || combined.Items[0].NodeID != "n3" {
		t.Fatalf("unexpected combined filter result: %+v, err=%v", combined, err)
	}
}

type stubACL struct {
	allowed map[string][]string // accountID -> capabilities
}

func (a stubACL) Evaluate(_ context.Context, in EvaluateInput) (Decision, error) {
	return Decision{Capabilities: a.allowed[in.AccountID]}, nil
}

type fixedClock struct{ ms int64 }

func (c *fixedClock) Now() time.Time { return time.UnixMilli(c.ms).UTC() }

func TestPublicFormPreviewEffectiveStatesACLAndValidation(t *testing.T) {
	ms := memstore.New("forms_sec")
	router := memstore.NewRouter(ms, nil)
	clk := &fixedClock{ms: 10_000}
	acl := stubACL{allowed: map[string][]string{
		"u_editor": {capPreview, capEdit},
		"u_viewer": {capPreview},
	}}
	st := New(Deps{
		Handle: router.For(OwnerID),
		ACL:    acl,
		Clock:  clk,
	})
	ctx := context.Background()
	editor := api.Actor{AccountID: "u_editor"}
	viewer := api.Actor{AccountID: "u_viewer"}
	outsider := api.Actor{AccountID: "u_outsider"}

	if _, err := st.SaveForm(ctx, "sp1", "n1", api.FormDefinition{
		Title:        "Secret Draft Survey",
		Mode:         api.FormModeSurvey,
		HeaderConfig: api.FormHeaderConfig{Intro: "Please tell us what you think"},
		Pages:        []api.FormPage{{PageID: "p1", Title: "Page 1", OrderIndex: 0}},
		Questions: []api.FormQuestion{
			{QuestionID: "q_req", PageID: "p1", Type: api.QShortText, Title: "Required Name", Required: true},
			{QuestionID: "q_cond", PageID: "p1", Type: api.QShortText, Title: "Conditional Followup", Required: true},
			{QuestionID: "q_att", PageID: "p1", Type: api.QAttachment, Title: "Attachment", Validation: api.QuestionValidation{AllowedMIMEs: []string{"text/plain"}, MaxFileBytes: 1024}},
		},
		LogicRules: []api.FormLogicRule{
			{
				RuleID:    "r1",
				MatchMode: "all",
				Conditions: []api.LogicCondition{
					{QuestionID: "q_req", Operator: "eq", Value: "vip"},
				},
				Actions: []api.LogicAction{
					{Type: "show_question", TargetID: "q_cond"},
				},
			},
		},
	}, editor, 10_000); err != nil {
		t.Fatalf("SaveForm: %v", err)
	}

	pol, err := st.GetPolicy(ctx, "sp1", "n1", editor)
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}

	// 1. Draft preview: authorized editor gets full schema with IsPreview=true & effectiveState=draft;
	// unauthorized outsider or anonymous gets ErrForbidden.
	prevView, err := st.GetPublicForm(ctx, pol.ShareToken, "", true, &editor)
	if err != nil || !prevView.IsPreview || prevView.EffectiveState != "draft" || len(prevView.Questions) != 3 {
		t.Fatalf("expected authorized preview to return full draft schema, got %+v, err=%v", prevView, err)
	}
	if _, err := st.GetPublicForm(ctx, pol.ShareToken, "", true, nil); err != api.ErrForbidden {
		t.Fatalf("expected ErrForbidden for anonymous preview, got %v", err)
	}
	if _, err := st.GetPublicForm(ctx, pol.ShareToken, "", true, &outsider); err != api.ErrForbidden {
		t.Fatalf("expected ErrForbidden for unauthorized preview, got %v", err)
	}

	// 2. Non-preview GET on draft NEVER leaks questions/pages/logicRules.
	draftPublic, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &viewer)
	if err != nil {
		t.Fatalf("GetPublicForm(draft): %v", err)
	}
	if draftPublic.EffectiveState != "draft" || len(draftPublic.Questions) != 0 || len(draftPublic.Pages) != 0 || len(draftPublic.LogicRules) != 0 {
		t.Fatalf("draft public GET must not leak schema: %+v", draftPublic)
	}

	// 3. Reject closesAt <= opensAt in UpdatePolicy.
	badOpen := int64(20_000)
	badClose := int64(20_000)
	if _, err := st.UpdatePolicy(ctx, "sp1", "n1", api.UpdatePolicyInput{
		OpensAt:  &badOpen,
		ClosesAt: &badClose,
	}, editor, 10_000); err != api.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput for closesAt <= opensAt, got %v", err)
	}

	// 4. Test scheduled, paused, expired, and org_scoped_teams_roles ACL enforcement.
	collecting := "collecting"
	scoped := "org_scoped_teams_roles"
	opensAt := int64(15_000)
	closesAt := int64(25_000)
	if _, err := st.UpdatePolicy(ctx, "sp1", "n1", api.UpdatePolicyInput{
		Status:      &collecting,
		AccessScope: &scoped,
		OpensAt:     &opensAt,
		ClosesAt:    &closesAt,
	}, editor, 10_000); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}

	// Anonymous and outsider are forbidden under org_scoped_teams_roles.
	if _, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, nil); err != api.ErrForbidden {
		t.Fatalf("expected ErrForbidden for anonymous on org_scoped_teams_roles, got %v", err)
	}
	if _, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &outsider); err != api.ErrForbidden {
		t.Fatalf("expected ErrForbidden for outsider on org_scoped_teams_roles, got %v", err)
	}

	// Scheduled (now=10_000 < opensAt=15_000): viewer gets effectiveState=scheduled and zero leaked questions.
	schedView, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &viewer)
	if err != nil || schedView.EffectiveState != "scheduled" || len(schedView.Questions) != 0 || schedView.OpensAt != opensAt {
		t.Fatalf("expected scheduled lightweight view, got %+v, err=%v", schedView, err)
	}

	// Accepting window (now=20_000): viewer gets full schema.
	clk.ms = 20_000
	accView, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &viewer)
	if err != nil || accView.EffectiveState != "accepting" || len(accView.Questions) != 3 {
		t.Fatalf("expected accepting full view, got %+v, err=%v", accView, err)
	}

	// Server-side required field validation: missing unconditional q_req fails; omitting conditional q_cond succeeds.
	if _, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "", map[string]any{}, 5, &viewer, 20_000); err != api.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput when unconditional required field is missing, got %v", err)
	}
	if _, err := st.SubmitPublicForm(ctx, pol.ShareToken, "", "", map[string]any{"q_req": "Alice"}, 5, &viewer, 20_000); err != nil {
		t.Fatalf("expected submit to succeed when conditional required field is omitted, got %v", err)
	}

	// Expired (now=30_000 > closesAt=25_000): effectiveState=expired and zero leaked questions.
	clk.ms = 30_000
	expView, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &viewer)
	if err != nil || expView.EffectiveState != "expired" || len(expView.Questions) != 0 {
		t.Fatalf("expected expired lightweight view, got %+v, err=%v", expView, err)
	}

	// Paused: effectiveState=paused and zero leaked questions.
	paused := "paused"
	if _, err := st.UpdatePolicy(ctx, "sp1", "n1", api.UpdatePolicyInput{Status: &paused}, editor, 30_000); err != nil {
		t.Fatalf("UpdatePolicy(paused): %v", err)
	}
	pausedView, err := st.GetPublicForm(ctx, pol.ShareToken, "", false, &viewer)
	if err != nil || pausedView.EffectiveState != "paused" || len(pausedView.Questions) != 0 {
		t.Fatalf("expected paused lightweight view, got %+v, err=%v", pausedView, err)
	}

	// Upload guest attachment + verify AdminListForms attachment stats.
	zero := int64(0)
	if _, err := st.UpdatePolicy(ctx, "sp1", "n1", api.UpdatePolicyInput{
		Status:   &collecting,
		OpensAt:  &zero,
		ClosesAt: &zero,
	}, editor, 31_000); err != nil {
		t.Fatalf("UpdatePolicy(reopen): %v", err)
	}
	grant, err := st.IssueGuestUploadGrant(ctx, pol.ShareToken, "", "q_att", &viewer, 31_000)
	if err != nil {
		t.Fatalf("IssueGuestUploadGrant: %v", err)
	}
	upRes, err := st.UploadGuestAttachment(ctx, pol.ShareToken, grant.Token, "hello.txt", "text/plain", strings.NewReader("hello world"), 11, 31_001)
	if err != nil || upRes.SizeBytes != 11 || upRes.SHA256 == "" || upRes.StorageKey == "" {
		t.Fatalf("UploadGuestAttachment: %+v, err=%v", upRes, err)
	}
	adminList, err := st.AdminListForms(ctx, api.AdminListFormsFilter{SpaceID: "sp1"})
	if err != nil || len(adminList.Items) != 1 || adminList.Items[0].GuestAttachmentCount != 1 || adminList.Items[0].GuestAttachmentBytes != 11 {
		t.Fatalf("expected guest attachment stats in AdminListForms, got %+v, err=%v", adminList, err)
	}
}

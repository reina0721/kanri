package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/store"
)

type testPermCheck struct {
	allowed map[string]bool
}

func (p testPermCheck) AllowedPermission(_ context.Context, _ access.Principal, permission string) (bool, error) {
	return p.allowed[permission], nil
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message},
	})
}

func (testResponder) Decode(_ http.ResponseWriter, r *http.Request, dst any) bool {
	return json.NewDecoder(r.Body).Decode(dst) == nil
}

func TestAdminListFormsHTTPQueryParamsAndPagination(t *testing.T) {
	ms := memstore.New("forms_http")
	router := memstore.NewRouter(ms, nil)
	st := store.New(store.Deps{Handle: router.For(store.OwnerID)})

	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	for _, f := range []struct {
		spaceID string
		nodeID  string
		title   string
		status  string
		scope   string
		ts      int64
	}{
		{"sp1", "n1", "Customer NPS Alpha", "collecting", "public_anonymous", 2001},
		{"sp1", "n2", "Customer NPS Beta", "collecting", "public_anonymous", 2002},
		{"sp1", "n3", "Customer NPS Gamma", "paused", "org_authenticated", 2003},
		{"sp2", "n4", "Customer NPS Delta", "collecting", "public_anonymous", 2004},
	} {
		if _, err := st.SaveForm(ctx, f.spaceID, f.nodeID, api.FormDefinition{
			Title: f.title,
			Mode:  api.FormModeSurvey,
		}, admin, f.ts); err != nil {
			t.Fatalf("SaveForm: %v", err)
		}
		status := f.status
		scope := f.scope
		if _, err := st.UpdatePolicy(ctx, f.spaceID, f.nodeID, api.UpdatePolicyInput{
			Status:      &status,
			AccessScope: &scope,
		}, admin, f.ts); err != nil {
			t.Fatalf("UpdatePolicy: %v", err)
		}
	}

	h := Handlers{
		Store:     st,
		PermCheck: testPermCheck{allowed: map[string]bool{"admin.shares.read": true}},
		Responder: testResponder{},
	}

	// Forbidden when caller lacks admin.shares.read.
	denied := Handlers{
		Store:     st,
		PermCheck: testPermCheck{allowed: map[string]bool{}},
		Responder: testResponder{},
	}
	recDenied := httptest.NewRecorder()
	reqDenied := httptest.NewRequest(http.MethodGet, "/api/v1/admin/forms", nil)
	denied.adminListForms(recDenied, reqDenied, access.Principal{AccountID: "u_user"})
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without admin.shares.read, got %d", recDenied.Code)
	}

	// Query with spaceId, q, status, accessScope, page=1, pageSize=1.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/forms?spaceId=sp1&q=nps&status=collecting&accessScope=public_anonymous&page=1&pageSize=1", nil)
	h.adminListForms(rec, req, access.Principal{AccountID: "u_admin"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data api.AdminListFormsResult `json:"data"`
		Meta *transport.Meta          `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if env.Data.Total != 2 || env.Data.Page != 1 || env.Data.PageSize != 1 || len(env.Data.Items) != 1 {
		t.Fatalf("unexpected data payload: %+v", env.Data)
	}
	if env.Data.Items[0].NodeID != "n2" {
		t.Fatalf("expected n2 (newest matching in sp1), got %s", env.Data.Items[0].NodeID)
	}
	if env.Meta == nil || env.Meta.Page == nil || !env.Meta.Page.HasMore || env.Meta.Page.Total != 2 {
		t.Fatalf("expected meta.page with total=2 and hasMore=true, got %+v", env.Meta)
	}

	// Page 2 should have hasMore=false and return n1.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/forms?spaceId=sp1&q=nps&status=collecting&accessScope=public_anonymous&page=2&pageSize=1", nil)
	h.adminListForms(rec2, req2, access.Principal{AccountID: "u_admin"})
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on page 2, got %d", rec2.Code)
	}
	var env2 struct {
		Data api.AdminListFormsResult `json:"data"`
		Meta *transport.Meta          `json:"meta"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &env2); err != nil {
		t.Fatalf("decode page 2 response: %v", err)
	}
	if len(env2.Data.Items) != 1 || env2.Data.Items[0].NodeID != "n1" {
		t.Fatalf("expected n1 on page 2, got %+v", env2.Data)
	}
	if env2.Meta == nil || env2.Meta.Page == nil || env2.Meta.Page.HasMore {
		t.Fatalf("expected meta.page.hasMore=false on page 2, got %+v", env2.Meta)
	}
}

func TestPublicFormPasswordForwardingPreviewAttachmentAndRateLimit(t *testing.T) {
	ms := memstore.New("forms_http_pub")
	router := memstore.NewRouter(ms, nil)
	st := store.New(store.Deps{Handle: router.For(store.OwnerID)})
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	if _, err := st.SaveForm(ctx, "sp1", "n_pub", api.FormDefinition{
		Title: "Protected Form",
		Mode:  api.FormModeSurvey,
		Questions: []api.FormQuestion{
			{QuestionID: "q_txt", PageID: "page_1", Type: api.QShortText, Title: "Name", Required: true},
			{QuestionID: "q_att", PageID: "page_1", Type: api.QAttachment, Title: "File", Validation: api.QuestionValidation{AllowedMIMEs: []string{"text/plain"}, MaxFileBytes: 1024}},
		},
	}, admin, 1000); err != nil {
		t.Fatalf("SaveForm: %v", err)
	}

	status := "collecting"
	scope := "org_authenticated"
	pass := "s3cret!"
	viewOwn := true
	pol, err := st.UpdatePolicy(ctx, "sp1", "n_pub", api.UpdatePolicyInput{
		Status:                &status,
		AccessScope:           &scope,
		AccessPassword:        &pass,
		AllowSubmitterViewOwn: &viewOwn,
	}, admin, 1001)
	if err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}

	h := Handlers{
		Store:     st,
		PermCheck: testPermCheck{allowed: map[string]bool{"admin.spaces.override-acl": true}},
		Responder: testResponder{},
		limiter:   newSubmitRateLimiter(),
	}

	// 1. listMySubmissions without X-Form-Password -> 401; with X-Form-Password -> 200.
	recNoPass := httptest.NewRecorder()
	reqNoPass := httptest.NewRequest(http.MethodGet, "/api/v1/forms/public/"+pol.ShareToken+"/my-submissions", nil)
	reqNoPass.SetPathValue("shareToken", pol.ShareToken)
	h.listMySubmissions(recNoPass, reqNoPass, access.Principal{AccountID: "u_admin"})
	if recNoPass.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without X-Form-Password on my-submissions, got %d", recNoPass.Code)
	}

	recWithPass := httptest.NewRecorder()
	reqWithPass := httptest.NewRequest(http.MethodGet, "/api/v1/forms/public/"+pol.ShareToken+"/my-submissions", nil)
	reqWithPass.SetPathValue("shareToken", pol.ShareToken)
	reqWithPass.Header.Set("X-Form-Password", pass)
	h.listMySubmissions(recWithPass, reqWithPass, access.Principal{AccountID: "u_admin"})
	if recWithPass.Code != http.StatusOK {
		t.Fatalf("expected 200 with X-Form-Password on my-submissions, got %d: %s", recWithPass.Code, recWithPass.Body.String())
	}

	// 2. issueUploadGrant without X-Form-Password -> 401; with X-Form-Password -> 200 + multipart attachment upload -> 201.
	recGrantFail := httptest.NewRecorder()
	reqGrantFail := httptest.NewRequest(http.MethodPost, "/api/v1/forms/public/"+pol.ShareToken+"/upload-grant", strings.NewReader(`{"questionId":"q_att"}`))
	reqGrantFail.SetPathValue("shareToken", pol.ShareToken)
	pAdmin := access.Principal{AccountID: "u_admin"}
	h.issueUploadGrant(recGrantFail, reqGrantFail, &pAdmin)
	if recGrantFail.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without X-Form-Password on upload-grant, got %d", recGrantFail.Code)
	}

	recGrantOK := httptest.NewRecorder()
	reqGrantOK := httptest.NewRequest(http.MethodPost, "/api/v1/forms/public/"+pol.ShareToken+"/upload-grant", strings.NewReader(`{"questionId":"q_att"}`))
	reqGrantOK.SetPathValue("shareToken", pol.ShareToken)
	reqGrantOK.Header.Set("X-Form-Password", pass)
	h.issueUploadGrant(recGrantOK, reqGrantOK, &pAdmin)
	if recGrantOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with X-Form-Password on upload-grant, got %d: %s", recGrantOK.Code, recGrantOK.Body.String())
	}
	var grantEnv struct {
		Data api.GuestUploadGrant `json:"data"`
	}
	if err := json.Unmarshal(recGrantOK.Body.Bytes(), &grantEnv); err != nil || grantEnv.Data.Token == "" {
		t.Fatalf("decode grant: %v, body=%s", err, recGrantOK.Body.String())
	}

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("grantToken", grantEnv.Data.Token)
	part, err := mw.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write([]byte("sample content"))
	_ = mw.Close()

	recUp := httptest.NewRecorder()
	reqUp := httptest.NewRequest(http.MethodPost, "/api/v1/forms/public/"+pol.ShareToken+"/attachments", &mpBuf)
	reqUp.SetPathValue("shareToken", pol.ShareToken)
	reqUp.Header.Set("Content-Type", mw.FormDataContentType())
	h.uploadAttachment(recUp, reqUp, nil)
	if recUp.Code != http.StatusCreated {
		t.Fatalf("expected 201 on multipart attachment upload, got %d: %s", recUp.Code, recUp.Body.String())
	}

	// 3. Preview query param ?preview=1 bypasses password for authorized editor.
	recPrev := httptest.NewRecorder()
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/v1/forms/public/"+pol.ShareToken+"?preview=1", nil)
	reqPrev.SetPathValue("shareToken", pol.ShareToken)
	h.getPublicForm(recPrev, reqPrev, &pAdmin)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("expected 200 on ?preview=1 for authorized editor, got %d: %s", recPrev.Code, recPrev.Body.String())
	}
	var prevEnv struct {
		Data api.PublicFormView `json:"data"`
	}
	if err := json.Unmarshal(recPrev.Body.Bytes(), &prevEnv); err != nil || !prevEnv.Data.IsPreview {
		t.Fatalf("expected isPreview=true, got %+v, err=%v", prevEnv.Data, err)
	}

	// 4. Rate limiter triggers 429 forms.rate_limited after 30 submissions/min from same IP.
	for i := 0; i < 30; i++ {
		recSub := httptest.NewRecorder()
		reqSub := httptest.NewRequest(http.MethodPost, "/api/v1/forms/public/"+pol.ShareToken, strings.NewReader(`{"password":"`+pass+`","answers":{"q_txt":"ok"}}`))
		reqSub.SetPathValue("shareToken", pol.ShareToken)
		reqSub.RemoteAddr = "203.0.113.10:12345"
		h.submitPublicForm(recSub, reqSub, &pAdmin)
		if recSub.Code != http.StatusCreated {
			t.Fatalf("expected 201 on submit #%d, got %d: %s", i+1, recSub.Code, recSub.Body.String())
		}
	}
	recLimited := httptest.NewRecorder()
	reqLimited := httptest.NewRequest(http.MethodPost, "/api/v1/forms/public/"+pol.ShareToken, strings.NewReader(`{"password":"`+pass+`","answers":{"q_txt":"ok"}}`))
	reqLimited.SetPathValue("shareToken", pol.ShareToken)
	reqLimited.RemoteAddr = "203.0.113.10:12345"
	h.submitPublicForm(recLimited, reqLimited, &pAdmin)
	if recLimited.Code != http.StatusTooManyRequests || !strings.Contains(recLimited.Body.String(), "forms.rate_limited") {
		t.Fatalf("expected 429 forms.rate_limited on 31st submit, got %d: %s", recLimited.Code, recLimited.Body.String())
	}
}

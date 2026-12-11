package acceptance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

type acceptanceSite struct {
	ds     *memds.Store
	router *memds.Router
	server *httptest.Server
}

type muxRoutes struct {
	mux *http.ServeMux
}

func (m muxRoutes) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type jsonResponder struct{}

func (jsonResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (jsonResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (jsonResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (jsonResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (jsonResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type sessionGuardStub struct {
	resolve func(context.Context, string) (access.Principal, bool, error)
}

func (g sessionGuardStub) fromReq(r *http.Request) (*access.Principal, bool) {
	c, err := r.Cookie("kanri_session")
	if err != nil || c.Value == "" {
		return nil, false
	}
	p, ok, err := g.resolve(r.Context(), c.Value)
	if err != nil || !ok {
		return nil, false
	}
	return &p, true
}
func (g sessionGuardStub) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := g.fromReq(r)
		next(w, r, p)
	}
}
func (g sessionGuardStub) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := g.fromReq(r)
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *p)
	}
}
func (g sessionGuardStub) RequirePermission(_ string, _ func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }
}

type cookiePolicyStub struct{}

func (cookiePolicyStub) SetSessionForRequest(w http.ResponseWriter, _ *http.Request, rawToken string, _ time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: rawToken, Path: "/"})
}
func (cookiePolicyStub) ClearSessionForRequest(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: "", MaxAge: -1, Path: "/"})
}

type memInvitations struct{ ds datastore.Store }

func (p memInvitations) Available(ctx context.Context, code string) (bool, error) {
	var row map[string]any
	return p.ds.Collection("user-invitation-codes").FindOne(ctx,
		datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil), datastore.Eq("disabled", false)),
		&row,
	)
}
func (p memInvitations) Claim(ctx context.Context, code string, uid int64, uuid string, now int64) (bool, error) {
	matched, err := p.ds.Collection("user-invitation-codes").UpdateOne(ctx,
		datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil)),
		datastore.NewUpdate().Set("assignee", uid).Set("assigneeUUID", uuid).Set("usedDateTime", now),
	)
	return err == nil && matched == 1, err
}

type memProfiles struct{ ds datastore.Store }

func (memProfiles) NormalizeUsername(s string) string { return strings.TrimSpace(s) }
func (p memProfiles) Seed(ctx context.Context, uuid string, uid int64, name string, _ *string, _ int64) error {
	if err := p.ds.Collection("user-infos").Insert(ctx, map[string]any{"UUID": uuid, "uid": uid, "username": name, "usernameLowerCase": strings.ToLower(name)}); err != nil {
		return err
	}
	return p.ds.Collection("user-settings").Insert(ctx, map[string]any{"UUID": uuid, "uid": uid})
}

type proofRejected struct{}

func (proofRejected) Error() string          { return "proof invalid" }
func (proofRejected) BusinessRejected() bool { return true }

type memProofs struct{ ds datastore.Store }

func (p memProofs) VerifyEmail(ctx context.Context, emailLower, code, purpose string) error {
	matched, err := p.ds.Collection("general-email-verification-codes").UpdateOne(ctx,
		datastore.And(datastore.Eq("emailLowerCase", emailLower), datastore.Eq("exclusive", purpose), datastore.Eq("verificationCode", code), datastore.Eq("used", false)),
		datastore.NewUpdate().Set("used", true),
	)
	if err != nil {
		return err
	}
	if matched != 1 {
		return proofRejected{}
	}
	return nil
}
func (p memProofs) VerifyAccount(ctx context.Context, uuid, _, code, purpose string) error {
	matched, err := p.ds.Collection("general-2fa-email-verification-codes").UpdateOne(ctx,
		datastore.And(datastore.Eq("uuid", uuid), datastore.Eq("exclusive", purpose), datastore.Eq("verificationCode", code), datastore.Eq("used", false)),
		datastore.NewUpdate().Set("used", true),
	)
	if err != nil {
		return err
	}
	if matched != 1 {
		return proofRejected{}
	}
	return nil
}
func (memProofs) VerifyLoginTOTP(context.Context, string, string, string) error { return nil }

type cfgMap map[string]string

func (m cfgMap) Lookup(k string) (string, bool) { v, ok := m[k]; return v, ok }

func startAcceptanceSite(t *testing.T, ds *memds.Store, env map[string]string) (*acceptanceSite, func()) {
	t.Helper()
	ctx := context.Background()
	if ds == nil {
		ds = memds.NewStore("acceptance")
	}
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	router := memds.NewRouter(ds)
	storeOut, err := accounts.BindStore(accounts.StoreInputs{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	var pw *accounts.Passwords
	if len(env) > 0 {
		pwCfg, err := accounts.LoadPasswords(ctx, cfgMap(env))
		if err != nil {
			t.Fatal(err)
		}
		pw, err = accounts.BindPasswords(accounts.PasswordInputs{Settings: pwCfg})
		if err != nil {
			t.Fatal(err)
		}
	}
	proofs := memProofs{ds: ds}
	regOut, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials: storeOut.Credentials,
		Router:      router,
		Proofs:      proofs,
		Invitations: memInvitations{ds: ds},
		Profiles:    memProfiles{ds: ds},
		Passwords:   pw,
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := regOut.Registration
	mux := http.NewServeMux()
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:       muxRoutes{mux: mux},
		Registration: reg,
		Credentials:  storeOut.Credentials,
		Proofs:       proofs,
		Guard:        sessionGuardStub{resolve: storeOut.Credentials.ResolveSessionDirect},
		Cookies:      cookiePolicyStub{},
		Responder:    jsonResponder{},
		Passwords:    pw,
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	site := &acceptanceSite{ds: ds, router: router, server: srv}
	return site, srv.Close
}

func TestAccountHTTPFlow(t *testing.T) {
	ctx := context.Background()
	site, stop := startAcceptanceSite(t, nil, map[string]string{
		"ACCOUNTS_PASSWORD_MEMORY_KIB": "1024",
		"ACCOUNTS_PASSWORD_TIME":       "1",
		"ACCOUNTS_PASSWORD_THREADS":    "1",
	})
	defer stop()

	send := func(method, path, body, cookie string) (int, map[string]any, []*http.Cookie) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, site.server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		res, err := site.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var parsed map[string]any
		_ = json.NewDecoder(res.Body).Decode(&parsed)
		return res.StatusCode, parsed, res.Cookies()
	}

	proof := func(coll string, filter datastore.Filter, selector map[string]any, purpose, code string) {
		t.Helper()
		row := map[string]any{
			"exclusive":               purpose,
			"verificationCode":        code,
			"verificationCreatedDate": time.Now().UnixMilli(),
			"used":                    false,
			"totalVerifierTimesToday": 0,
			"totalCreateTimesToday":   1,
		}
		for k, v := range selector {
			row[k] = v
		}
		if address, ok := selector["emailLowerCase"]; ok {
			row["email"] = address
		}
		if _, err := site.ds.Collection(coll).Replace(ctx, filter, row, datastore.WithUpsert(true)); err != nil {
			t.Fatal(err)
		}
	}

	const invite = "INV1-A001-B002"
	const email = "Member@example.test"
	const general = "general-email-verification-codes"
	const bound = "general-2fa-email-verification-codes"
	if err := site.ds.Collection("user-invitation-codes").Insert(ctx, map[string]any{"invitationCode": invite, "creatorUid": int64(0), "disabled": false}); err != nil {
		t.Fatal(err)
	}
	proof(general, datastore.Eq("emailLowerCase", strings.ToLower(email)), map[string]any{"emailLowerCase": strings.ToLower(email)}, "registration", "123456")

	req := `{"email":"` + email + `","username":"member","verificationCode":"123456","password":"first-password","passwordHint":"hint","invitationCode":"` + invite + `"}`
	status, reply, sets := send("POST", "/api/v1/auth/register", req, "")
	if status != 201 || len(sets) != 1 || sets[0].Name != "kanri_session" {
		t.Fatalf("registration status=%d cookies=%d body=%v", status, len(sets), reply)
	}
	data := reply["data"].(map[string]any)
	accountID := data["accountId"].(string)
	sessionCookie := sets[0].Name + "=" + sets[0].Value
	for _, name := range []string{"user-auths", "user-settings", "user-infos"} {
		if n, err := site.ds.Collection(name).Count(ctx, datastore.And(datastore.Eq("UUID", accountID), datastore.Eq("uid", int64(1)))); err != nil || n != 1 {
			t.Fatalf("missing %s: n=%d err=%v", name, n, err)
		}
	}

	status, reply, _ = send("GET", "/api/v1/accounts/availability?email=MEMBER%40example.test", "", "")
	if status != 200 || reply["data"].(map[string]any)["available"] != false {
		t.Fatalf("availability mismatch: status=%d body=%v", status, reply)
	}
	status, reply, _ = send("GET", "/api/v1/auth/session", "", sessionCookie)
	if status != 200 || reply["data"].(map[string]any)["authenticated"] != true {
		t.Fatalf("session status failed: %d %v", status, reply)
	}
	status, _, sets = send("POST", "/api/v1/auth/login", `{"email":"`+email+`","password":"wrong"}`, "")
	if status != 401 || len(sets) != 0 {
		t.Fatalf("wrong password status=%d cookies=%d", status, len(sets))
	}

	var account struct {
		Password string `json:"passwordHashHash"`
	}
	found, err := site.ds.Collection(store.ColUserAuths).FindOne(ctx, datastore.Eq("UUID", accountID), &account)
	if err != nil || !found {
		t.Fatalf("account lookup: found=%v err=%v", found, err)
	}
	if !strings.HasPrefix(account.Password, "$argon2id$v=19$") {
		t.Fatalf("expected Argon2id hash, got %s", account.Password)
	}
	pw, _ := credentials.NewPasswords(credentials.PasswordSettings{}, nil)
	if err := pw.Compare(ctx, account.Password, "first-password"); err != nil {
		t.Fatalf("stored Argon2id hash did not verify: %v", err)
	}

	proof(bound, datastore.Eq("uuid", accountID), map[string]any{"uuid": accountID}, "update-email", "111111")
	proof(general, datastore.Eq("emailLowerCase", "new@example.test"), map[string]any{"emailLowerCase": "new@example.test"}, "update-email", "222222")
	status, _, _ = send("PATCH", "/api/v1/me/email", `{"oldEmail":"Member@example.test","newEmail":"new@example.test","password":"first-password","oldVerificationCode":"111111","newVerificationCode":"222222"}`, sessionCookie)
	if status != 200 {
		t.Fatalf("email change failed: %d", status)
	}
	proof(bound, datastore.Eq("uuid", accountID), map[string]any{"uuid": accountID}, "update-password", "333333")
	status, _, _ = send("PATCH", "/api/v1/me/password", `{"oldPassword":"first-password","newPassword":"next-password","verificationCode":"333333"}`, sessionCookie)
	if status != 200 {
		t.Fatalf("password change failed: %d", status)
	}
	proof(general, datastore.Eq("emailLowerCase", "new@example.test"), map[string]any{"emailLowerCase": "new@example.test"}, "forgot-password", "444444")
	status, _, _ = send("POST", "/api/v1/auth/password-reset", `{"email":"new@example.test","newPassword":"last-password","verificationCode":"444444"}`, "")
	if status != 200 {
		t.Fatalf("password reset failed: %d", status)
	}
	status, reply, _ = send("GET", "/api/v1/auth/session", "", sessionCookie)
	if status != 200 || reply["data"].(map[string]any)["authenticated"] != false {
		t.Fatalf("password reset did not revoke existing session: %v", reply)
	}
}

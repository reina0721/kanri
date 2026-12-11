package registration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

type httpTestRoutes map[string]http.Handler

func (r httpTestRoutes) AddRoute(rt transport.Route) error {
	r[rt.Method+" "+rt.Path] = rt.Handle
	return nil
}

type httpTestResponder struct{}

func (httpTestResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (httpTestResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (httpTestResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (httpTestResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (httpTestResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type httpTestGuard struct{}

func (httpTestGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, nil) }
}
func (httpTestGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }
}
func (httpTestGuard) RequirePermission(_ string, _ func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }
}

type httpTestCookies struct{}

func (httpTestCookies) SetSessionForRequest(w http.ResponseWriter, _ *http.Request, rawToken string, _ time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: rawToken, Path: "/"})
}
func (httpTestCookies) ClearSessionForRequest(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "kanri_session", Value: "", MaxAge: -1, Path: "/"})
}

type datastoreEmailProofs struct {
	ds datastore.Store
}

type rejectedProof struct{}

func (rejectedProof) Error() string          { return "proof rejected" }
func (rejectedProof) BusinessRejected() bool { return true }

func (p datastoreEmailProofs) VerifyEmail(ctx context.Context, emailLower, code, purpose string) error {
	matched, err := p.ds.Collection("general-email-verification-codes").UpdateOne(ctx,
		datastore.And(
			datastore.Eq("emailLowerCase", emailLower),
			datastore.Eq("exclusive", purpose),
			datastore.Eq("verificationCode", code),
			datastore.Eq("used", false),
		),
		datastore.NewUpdate().Set("used", true),
	)
	if err != nil {
		return err
	}
	if matched != 1 {
		return rejectedProof{}
	}
	return nil
}
func (p datastoreEmailProofs) VerifyAccount(context.Context, string, string, string, string) error {
	return nil
}
func (p datastoreEmailProofs) VerifyLoginTOTP(context.Context, string, string, string) error {
	return nil
}

type staticConfigMap map[string]string

func (m staticConfigMap) Lookup(k string) (string, bool) { v, ok := m[k]; return v, ok }

func TestFullSiteRegistrationRollsBackProfileAndSettingsConflicts(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("shared")
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatal(err)
	}
	preparePartnerSchemas(t, ds)
	router := memds.NewRouter(ds)

	storeOut, err := accounts.BindStore(accounts.StoreInputs{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	pwCfg, err := accounts.LoadPasswords(ctx, staticConfigMap{
		"ACCOUNTS_PASSWORD_MEMORY_KIB": "1024",
		"ACCOUNTS_PASSWORD_TIME":       "1",
		"ACCOUNTS_PASSWORD_THREADS":    "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	pw, err := accounts.BindPasswords(accounts.PasswordInputs{Settings: pwCfg})
	if err != nil {
		t.Fatal(err)
	}
	proofs := datastoreEmailProofs{ds: ds}
	regOut, err := accounts.BindRegistrationSources(accounts.RegistrationInputs{
		Credentials: storeOut.Credentials,
		Router:      router,
		Proofs:      proofs,
		Invitations: datastoreClaims{ds: ds},
		Profiles:    datastoreProfiles{ds: ds},
		Passwords:   pw,
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := regOut.Registration
	routes := httpTestRoutes{}
	if err := accounts.BindHTTPSources(accounts.HTTPInputs{
		Routes:       routes,
		Registration: reg,
		Credentials:  storeOut.Credentials,
		Proofs:       proofs,
		Guard:        httpTestGuard{},
		Cookies:      httpTestCookies{},
		Responder:    httpTestResponder{},
		Passwords:    pw,
	}); err != nil {
		t.Fatal(err)
	}

	const invite = "KIRA-C001-D002"
	insert := func(name string, row map[string]any) {
		t.Helper()
		if err := ds.Collection(name).Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	for i, key := range []string{"profile", "settings", "membera", "memberb"} {
		email := key + "@example.test"
		insert("general-email-verification-codes", map[string]any{
			"email":                   email,
			"emailLowerCase":          email,
			"exclusive":               "registration",
			"used":                    false,
			"verificationCode":        "123456",
			"verificationCreatedDate": time.Now().Add(-time.Minute).UnixMilli() + int64(i)*1000,
		})
	}
	insert("user-invitation-codes", map[string]any{"invitationCode": invite, "disabled": false})
	insert("user-infos", map[string]any{"username": "taken", "uid": int64(100), "UUID": "prior"})

	call := func(key, name string) (bool, string, error) {
		input, err := json.Marshal(map[string]string{
			"email":            key + "@example.test",
			"username":         name,
			"password":         "fixture-password",
			"invitationCode":   invite,
			"verificationCode": "123456",
		})
		if err != nil {
			return false, "", err
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(string(input)))
		rec := httptest.NewRecorder()
		routes["POST /api/v1/auth/register"].ServeHTTP(rec, req)
		if rec.Code == http.StatusCreated {
			return true, "", nil
		}
		var reply struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		err = json.Unmarshal(rec.Body.Bytes(), &reply)
		return false, reply.Error.Code, err
	}
	count := func(name string, filter datastore.Filter, want int64) {
		t.Helper()
		n, err := ds.Collection(name).Count(ctx, filter)
		if err != nil || n != want {
			t.Fatalf("%s count=%d, want %d; %v", name, n, want, err)
		}
	}
	for _, entry := range []struct{ key, name string }{{"profile", "taken"}, {"settings", "new-profile"}} {
		if entry.key == "settings" {
			insert("user-settings", map[string]any{"uid": int64(1), "UUID": "reserved-settings"})
		}
		ok, code, err := call(entry.key, entry.name)
		if err != nil || ok || code != "accounts.service_unavailable" {
			t.Fatalf("unexpected %s conflict: %t, %s, %v", entry.key, ok, code, err)
		}
		count("user-auths", datastore.All(), 0)
		count("sequence-values", datastore.Eq("_id", "user"), 0)
		count("user-invitation-codes", datastore.And(datastore.Eq("invitationCode", invite), datastore.Eq("assignee", nil)), 1)
		count("user-infos", datastore.Eq("username", "taken"), 1)
		if entry.key == "settings" {
			count("user-infos", datastore.Eq("username", entry.name), 0)
			count("user-settings", datastore.And(datastore.Eq("uid", int64(1)), datastore.Eq("UUID", "reserved-settings")), 1)
		} else {
			count("user-settings", datastore.All(), 0)
		}
		count("general-email-verification-codes", datastore.And(datastore.Eq("emailLowerCase", entry.key+"@example.test"), datastore.Eq("used", true)), 1)
	}
	insert("sequence-values", map[string]any{"_id": "user", "sequenceValue": int64(100)})
	var wg sync.WaitGroup
	wins := make(chan bool, 2)
	for _, key := range []string{"membera", "memberb"} {
		wg.Go(func() {
			ok, code, err := call(key, key)
			if err != nil || (!ok && code != "accounts.invitation_unavailable") {
				t.Errorf("unexpected contender result: %t %s %v", ok, code, err)
			}
			wins <- ok
		})
	}
	wg.Wait()
	close(wins)
	success := 0
	for win := range wins {
		if win {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("one invitation registered %d accounts", success)
	}
	for _, name := range []string{"user-auths", "user-infos", "user-settings"} {
		count(name, datastore.Eq("uid", int64(101)), 1)
	}
	count("user-invitation-codes", datastore.And(datastore.Eq("invitationCode", invite), datastore.Eq("assignee", int64(101))), 1)
	count("sequence-values", datastore.And(datastore.Eq("_id", "user"), datastore.Eq("sequenceValue", int64(101))), 1)
}

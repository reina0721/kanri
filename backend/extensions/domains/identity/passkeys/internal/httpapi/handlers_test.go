package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
)

type memPasskeyStore struct {
	creds      map[string]api.Credential
	challenges map[string]api.Challenge
}

func newMemPasskeyStore() *memPasskeyStore {
	return &memPasskeyStore{creds: map[string]api.Credential{}, challenges: map[string]api.Challenge{}}
}

func (m *memPasskeyStore) SaveCredential(_ context.Context, c api.Credential) error {
	m.creds[c.CredentialID] = c
	return nil
}
func (m *memPasskeyStore) GetCredential(_ context.Context, id string) (api.Credential, error) {
	c, ok := m.creds[id]
	if !ok {
		return api.Credential{}, api.ErrNotFound
	}
	return c, nil
}
func (m *memPasskeyStore) ListCredentialsByAccount(_ context.Context, accountID string) ([]api.Credential, error) {
	var out []api.Credential
	for _, c := range m.creds {
		if c.AccountID == accountID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *memPasskeyStore) UpdateCredentialUsage(_ context.Context, id string, sc uint32, ts int64) error {
	if c, ok := m.creds[id]; ok {
		c.SignCount = sc
		c.LastUsedAt = &ts
		m.creds[id] = c
	}
	return nil
}
func (m *memPasskeyStore) DeleteCredential(_ context.Context, accountID, id string) error {
	c, ok := m.creds[id]
	if !ok || c.AccountID != accountID {
		return api.ErrNotFound
	}
	delete(m.creds, id)
	return nil
}
func (m *memPasskeyStore) SaveChallenge(_ context.Context, ch api.Challenge) error {
	m.challenges[ch.ChallengeID] = ch
	return nil
}
func (m *memPasskeyStore) ConsumeChallenge(_ context.Context, id string, now int64) (api.Challenge, error) {
	ch, ok := m.challenges[id]
	if !ok {
		return api.Challenge{}, api.ErrChallengeInvalid
	}
	delete(m.challenges, id)
	if ch.ExpiresAt <= now {
		return api.Challenge{}, api.ErrChallengeInvalid
	}
	return ch, nil
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message}})
}
func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type fakeCfg struct{ values map[string]any }

func (f fakeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	b, err := json.Marshal(f.values)
	return b, 1, true, err
}

var _ runtimecfg.Reader = fakeCfg{}

func TestPasskeysBeginRegistrationAndDisabledNegativeControl(t *testing.T) {
	ms := newMemPasskeyStore()
	hDisabled := Handlers{Store: ms, Responder: fakeResponder{}, RuntimeCfg: fakeCfg{values: map[string]any{"enabled": false}}}

	// Negative control: disabled feature returns 403
	recDis := httptest.NewRecorder()
	reqDis := httptest.NewRequest(http.MethodPost, "/api/v1/me/passkeys/register/begin", nil)
	hDisabled.registerBegin(recDis, reqDis, access.Principal{AccountID: "u1"})
	if recDis.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when passkeys disabled, got %d", recDis.Code)
	}

	// Enabled registration begin returns challengeId and WebAuthn creation options
	h := Handlers{Store: ms, Responder: fakeResponder{}, RuntimeCfg: fakeCfg{values: map[string]any{"enabled": true, "rpDisplayName": "Kanri", "rpId": "localhost", "rpOrigins": "http://localhost:5173"}}}
	recOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/me/passkeys/register/begin", nil)
	reqOK.Header.Set("Origin", "http://localhost:5173")
	h.registerBegin(recOK, reqOK, access.Principal{AccountID: "u1"})
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var resp struct {
		Data struct {
			ChallengeID string `json:"challengeId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recOK.Body.Bytes(), &resp)
	if resp.Data.ChallengeID == "" {
		t.Fatalf("expected non-empty challengeId")
	}

	// Negative control: wrong user cannot consume u1's challenge
	recCross := httptest.NewRecorder()
	reqCross := httptest.NewRequest(http.MethodPost, "/api/v1/me/passkeys/register/finish",
		strings.NewReader(`{"challengeId":"`+resp.Data.ChallengeID+`","name":"Key","credential":{}}`))
	h.registerFinish(recCross, reqCross, access.Principal{AccountID: "attacker"})
	if recCross.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when different account attempts to finish challenge, got %d", recCross.Code)
	}

	// Challenge was consumed once -> replay MUST fail
	if _, err := ms.ConsumeChallenge(context.Background(), resp.Data.ChallengeID, time.Now().UnixMilli()); err == nil {
		t.Fatalf("expected consumed challenge to reject replay")
	}
}

func TestPasskeysDiscoverableLoginBeginAndStepUpNoCreds(t *testing.T) {
	ms := newMemPasskeyStore()
	h := Handlers{Store: ms, Responder: fakeResponder{}, RuntimeCfg: fakeCfg{values: map[string]any{"enabled": true, "allowStepUp": true, "rpId": "localhost", "rpOrigins": "http://localhost:5173"}}}

	recLogin := httptest.NewRecorder()
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkey/login/begin", strings.NewReader(`{}`))
	h.loginBegin(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 for discoverable login begin, got %d: %s", recLogin.Code, recLogin.Body.String())
	}

	// Step-up begin with no enrolled passkeys returns 404
	recStep := httptest.NewRecorder()
	reqStep := httptest.NewRequest(http.MethodPost, "/api/v1/security/step-up/passkey/begin", nil)
	h.stepUpBegin(recStep, reqStep, access.Principal{AccountID: "u-no-keys"})
	if recStep.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for step-up with no passkeys, got %d", recStep.Code)
	}
}

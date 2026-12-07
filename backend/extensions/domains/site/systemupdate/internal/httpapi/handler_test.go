package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/control"
)

type memStore struct {
	cfg    control.SourceRecord
	hasCfg bool
	ops    []control.OperationRecord
}

func (m *memStore) LoadConfig(context.Context) (control.SourceRecord, bool, error) {
	return m.cfg, m.hasCfg, nil
}
func (m *memStore) SaveConfig(_ context.Context, rec control.SourceRecord) error {
	m.cfg = rec
	m.hasCfg = true
	return nil
}
func (m *memStore) AdvanceSequenceWatermark(_ context.Context, seq uint64) error {
	if seq > m.cfg.LastSequence {
		m.cfg.LastSequence = seq
	}
	return nil
}
func (m *memStore) CreateOperation(_ context.Context, op control.OperationRecord) error {
	m.ops = append([]control.OperationRecord{op}, m.ops...)
	return nil
}
func (m *memStore) ReconcilePendingOperations(_ context.Context, active, rolledBackFrom, reason string, ts time.Time) error {
	for i := range m.ops {
		if m.ops[i].Status != "switching" {
			continue
		}
		if rolledBackFrom != "" && m.ops[i].TargetVersion == rolledBackFrom {
			m.ops[i].Status = "rolled_back"
			m.ops[i].FailureReason = reason
			m.ops[i].CompletedAt = &ts
		} else if active != "" && m.ops[i].TargetVersion == active {
			m.ops[i].Status = "succeeded"
			m.ops[i].CompletedAt = &ts
		}
	}
	return nil
}
func (m *memStore) ListOperations(_ context.Context, page, pageSize int) ([]control.OperationRecord, int64, error) {
	total := int64(len(m.ops))
	start := (page - 1) * pageSize
	if start >= len(m.ops) {
		return []control.OperationRecord{}, total, nil
	}
	end := start + pageSize
	if end > len(m.ops) {
		end = len(m.ops)
	}
	return m.ops[start:end], total, nil
}

type fakeFeed struct {
	defaultURL string
	keyIDs     []string
	channel    release.VerifiedChannel
	manifest   release.VerifiedManifest
	bundle     []byte
	err        error
	lastEp     release.Endpoint
}

func (f *fakeFeed) TrustedKeyIDs() []string { return f.keyIDs }
func (f *fakeFeed) DefaultBaseURL() string  { return f.defaultURL }
func (f *fakeFeed) FetchChannel(_ context.Context, ep release.Endpoint) (release.VerifiedChannel, error) {
	f.lastEp = ep
	if f.err != nil {
		return release.VerifiedChannel{}, f.err
	}
	return f.channel, nil
}
func (f *fakeFeed) FetchManifest(_ context.Context, ep release.Endpoint, _ string, _ release.TargetRef, _ string, _ release.TargetPlatform) (release.VerifiedManifest, error) {
	f.lastEp = ep
	if f.err != nil {
		return release.VerifiedManifest{}, f.err
	}
	return f.manifest, nil
}
func (f *fakeFeed) DownloadBundle(_ context.Context, _ release.Endpoint, _ string, _ release.ArchiveSpec, dst io.Writer) error {
	if f.err != nil {
		return f.err
	}
	_, err := dst.Write(f.bundle)
	return err
}

type fakeHost struct {
	status  release.HostStatus
	cached  map[string]release.ReleaseManifest
	intents []release.SwitchIntent
}

func (h *fakeHost) Status(context.Context) (release.HostStatus, error) {
	return h.status, nil
}
func (h *fakeHost) HasCachedRelease(_ context.Context, version string) (release.ReleaseManifest, bool, error) {
	m, ok := h.cached[version]
	return m, ok, nil
}
func (h *fakeHost) StageBundle(_ context.Context, commit release.StageCommit, stream func(dst io.Writer) error) error {
	var discard bytes.Buffer
	if err := stream(&discard); err != nil {
		return err
	}
	if h.cached == nil {
		h.cached = map[string]release.ReleaseManifest{}
	}
	h.cached[commit.Manifest.Version] = commit.Manifest
	h.status.CachedVersions = append(h.status.CachedVersions, commit.Manifest.Version)
	return nil
}
func (h *fakeHost) RequestSwitch(_ context.Context, intent release.SwitchIntent) error {
	if h.status.Mode != release.ModeManaged {
		return release.NewError(release.ErrHostNotManaged, "not managed")
	}
	h.intents = append(h.intents, intent)
	return nil
}

type fakeAudit struct{ events []audit.Event }

func (a *fakeAudit) Record(_ context.Context, e audit.Event) error {
	a.events = append(a.events, e)
	return nil
}

type routeMap map[string]transport.Route

func (m routeMap) AddRoute(rt transport.Route) error {
	m[rt.ID] = rt
	return nil
}

type testGuard struct {
	principal access.Principal
}

func (g testGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g testGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}
func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message, Params: spec.Params},
	})
}
func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func TestSystemUpdateAdminLifecycleSourceIsolationAndSchemaRollbackGuard(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	tg := runtime.GOOS + "-" + runtime.GOARCH
	hash := strings.Repeat("b", 64)

	feed := &fakeFeed{
		keyIDs: []string{"0123456789abcdef"},
		bundle: []byte("bundle"),
		channel: release.VerifiedChannel{
			ChannelURL:   "https://mirror.example.org/kanri/channels/stable.json",
			MatchedKeyID: "0123456789abcdef",
			Index: release.ChannelIndex{
				SchemaVersion: 1,
				Product:       "kanri",
				Channel:       "stable",
				Sequence:      12,
				GeneratedAt:   now,
				ExpiresAt:     now.Add(24 * time.Hour),
				LatestVersion: "1.4.0",
				Releases: []release.ChannelRelease{
					{
						Version:            "1.4.0",
						PublishedAt:        now,
						MinRollbackVersion: "1.3.0",
						Notes:              map[string]string{"zh-Hans": "全新架构升级", "en": "Major upgrade"},
						Targets:            map[string]release.TargetRef{tg: {ManifestPath: "../releases/v1.4.0/release-" + tg + ".json", SHA256: hash, Bytes: 128}},
					},
					{
						Version:     "1.2.0",
						PublishedAt: now.Add(-48 * time.Hour),
						Targets:     map[string]release.TargetRef{tg: {ManifestPath: "../releases/v1.2.0/release-" + tg + ".json", SHA256: hash, Bytes: 128}},
					},
				},
			},
		},
		manifest: release.VerifiedManifest{
			ManifestURL: "https://mirror.example.org/kanri/releases/v1.4.0/release-" + tg + ".json",
			Manifest: release.ReleaseManifest{
				Format:             1,
				Product:            "kanri",
				Version:            "1.4.0",
				Channel:            "stable",
				MinRollbackVersion: "1.3.0",
				Target:             release.TargetPlatform{OS: runtime.GOOS, Arch: runtime.GOARCH},
				Archive:            release.ArchiveSpec{Path: "bundle.tar.gz", Format: "tar.gz", SHA256: hash, Bytes: 6},
				Binaries:           []release.BinarySpec{{Command: "server", Profile: "serverfull", File: "kanri", SHA256: hash, Bytes: 6}},
			},
		},
	}

	host := &fakeHost{
		status: release.HostStatus{
			Mode:              release.ModeManaged,
			ActiveVersion:     "1.3.0",
			ActiveMinRollback: "1.3.0",
			Phase:             release.PhaseIdle,
			CachedVersions:    []string{"1.3.0", "1.2.0"},
		},
		cached: map[string]release.ReleaseManifest{
			"1.2.0": {Version: "1.2.0"},
		},
	}
	store := &memStore{}
	aud := &fakeAudit{}
	svc := &control.Service{
		Store:  store,
		Feed:   feed,
		Host:   host,
		Audit:  aud,
		Random: rand.Reader,
	}

	routes := routeMap{}
	guard := testGuard{principal: access.Principal{AccountID: "0194f000-0000-7000-8000-000000000099", UID: 1, AuthMethod: access.AuthBearer}}
	if err := Register(routes, svc, guard, testResponder{}); err != nil {
		t.Fatal(err)
	}

	// 1. Configure custom source with private bearer token; verify response never echoes raw token.
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/admin/system-update/source", strings.NewReader(
		`{"mode":"custom","customFeedUrl":"https://mirror.example.org/kanri","channel":"stable","authMode":"bearer","bearerToken":"top-secret-token"}`,
	))
	putW := httptest.NewRecorder()
	routes["PUT /api/v1/admin/system-update/source"].Handle.ServeHTTP(putW, putReq)
	if putW.Code != http.StatusOK || strings.Contains(putW.Body.String(), "top-secret-token") || !strings.Contains(putW.Body.String(), `"hasCredentials":true`) {
		t.Fatalf("PUT /source failed or leaked token: code=%d body=%s", putW.Code, putW.Body.String())
	}

	// 2. Changing customFeedUrl to a DIFFERENT origin with authMode=bearer without supplying a new token MUST be rejected (prevents cross-origin credential reuse).
	hijackReq := httptest.NewRequest(http.MethodPut, "/api/v1/admin/system-update/source", strings.NewReader(
		`{"mode":"custom","customFeedUrl":"https://other-mirror.example.net/kanri","channel":"stable","authMode":"bearer","bearerToken":""}`,
	))
	hijackW := httptest.NewRecorder()
	routes["PUT /api/v1/admin/system-update/source"].Handle.ServeHTTP(hijackW, hijackReq)
	if hijackW.Code != http.StatusUnprocessableEntity || !strings.Contains(hijackW.Body.String(), `"systemupdate.invalid_source"`) {
		t.Fatalf("expected cross-origin token reuse rejection, got %d %s", hijackW.Code, hijackW.Body.String())
	}

	// 3. Verify source dry-run succeeds.
	verReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/system-update/source/verify", strings.NewReader(
		`{"mode":"custom","customFeedUrl":"https://mirror.example.org/kanri","channel":"stable","authMode":"bearer","bearerToken":""}`,
	))
	verW := httptest.NewRecorder()
	routes["POST /api/v1/admin/system-update/source/verify"].Handle.ServeHTTP(verW, verReq)
	if verW.Code != http.StatusOK || !strings.Contains(verW.Body.String(), `"targetPresent":true`) {
		t.Fatalf("POST /source/verify: code=%d body=%s", verW.Code, verW.Body.String())
	}

	// 4. Check updates negotiates zh-Hans release notes and flags 1.2.0 as rollback_blocked_by_schema.
	chkReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/system-update/check", nil)
	chkReq = chkReq.WithContext(transport.WithAcceptedLocales(chkReq.Context(), []string{"zh-Hans"}))
	chkW := httptest.NewRecorder()
	routes["POST /api/v1/admin/system-update/check"].Handle.ServeHTTP(chkW, chkReq)
	if chkW.Code != http.StatusOK || !strings.Contains(chkW.Body.String(), "全新架构升级") || !strings.Contains(chkW.Body.String(), `"rollback_blocked_by_schema"`) {
		t.Fatalf("POST /check: code=%d body=%s", chkW.Code, chkW.Body.String())
	}

	// 5. Attempting rollback to 1.2.0 below ActiveMinRollback (1.3.0) returns 409 systemupdate.rollback_blocked_by_schema.
	rbBlockedReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/system-update/apply", strings.NewReader(`{"action":"rollback","version":"1.2.0"}`))
	rbBlockedReq = rbBlockedReq.WithContext(transport.WithAcceptedLocales(rbBlockedReq.Context(), []string{"zh-Hans"}))
	rbBlockedW := httptest.NewRecorder()
	routes["POST /api/v1/admin/system-update/apply"].Handle.ServeHTTP(rbBlockedW, rbBlockedReq)
	if rbBlockedW.Code != http.StatusConflict || !strings.Contains(rbBlockedW.Body.String(), `"systemupdate.rollback_blocked_by_schema"`) || !strings.Contains(rbBlockedW.Body.String(), "1.3.0") {
		t.Fatalf("expected rollback schema guard 409, got %d %s", rbBlockedW.Code, rbBlockedW.Body.String())
	}

	// 6. Stage & Apply upgrade to 1.4.0 succeeds with 201 Created and records switch intent + operation ledger + audit.
	applyReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/system-update/apply", strings.NewReader(`{"action":"upgrade","version":"1.4.0"}`))
	applyW := httptest.NewRecorder()
	routes["POST /api/v1/admin/system-update/apply"].Handle.ServeHTTP(applyW, applyReq)
	if applyW.Code != http.StatusCreated || len(host.intents) != 1 || host.intents[0].TargetVersion != "1.4.0" {
		t.Fatalf("POST /apply upgrade failed: code=%d body=%s intents=%+v", applyW.Code, applyW.Body.String(), host.intents)
	}

	// 7. Simulate host supervisor reporting automatic rollback from 1.4.0 -> GET /operations reconciles status to rolled_back!
	ts := now.Add(20 * time.Second)
	host.status.Phase = release.PhaseRolledBack
	host.status.LastRolledBackFrom = "1.4.0"
	host.status.LastFailureReason = "readiness_probe_timeout"
	host.status.LastTransitionAt = &ts

	opsReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system-update/operations?page=1&pageSize=10", nil)
	opsW := httptest.NewRecorder()
	routes["GET /api/v1/admin/system-update/operations"].Handle.ServeHTTP(opsW, opsReq)
	if opsW.Code != http.StatusOK || !strings.Contains(opsW.Body.String(), `"status":"rolled_back"`) || !strings.Contains(opsW.Body.String(), `"readiness_probe_timeout"`) {
		t.Fatalf("GET /operations reconciliation failed: code=%d body=%s", opsW.Code, opsW.Body.String())
	}
}

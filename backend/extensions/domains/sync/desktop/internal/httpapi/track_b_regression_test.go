package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
)

type offlineTestResponder struct{}

func (offlineTestResponder) OK(w http.ResponseWriter, _ *http.Request, body any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body) // Test response helper.
}
func (offlineTestResponder) Created(w http.ResponseWriter, _ *http.Request, body any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(body) // Test response helper.
}
func (offlineTestResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (offlineTestResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}
func (offlineTestResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": spec.Code}) // Test response helper.
}

type offlineStubSpaceLookup struct {
	details map[string]offlineNodeDetail
	labels  map[string][]string
}

func (s offlineStubSpaceLookup) LookupSpace(_ context.Context, _ string) (bool, error) {
	return true, nil
}

func (s offlineStubSpaceLookup) GetNodeDetail(_ context.Context, spaceID, nodeID string) (offlineNodeDetail, error) {
	d, ok := s.details[spaceID+"/"+nodeID]
	if !ok {
		return offlineNodeDetail{Exists: false}, nil
	}
	return d, nil
}

func (s offlineStubSpaceLookup) GetNodeSensitivityLabelIDs(_ context.Context, spaceID, nodeID string) ([]string, error) {
	return s.labels[spaceID+"/"+nodeID], nil
}

type offlineStubACL struct {
	nodeCaps map[string][]string
}

func (a offlineStubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if caps, ok := a.nodeCaps[in.NodeID]; ok {
		return ACLDecision{Capabilities: caps}, nil
	}
	return ACLDecision{Capabilities: []string{"browse", "preview", "download"}}, nil
}

func (a offlineStubACL) EvaluateBatch(_ context.Context, _, _ string, _ bool, targets []offlineACLNodeTarget) (map[string]ACLDecision, error) {
	out := make(map[string]ACLDecision, len(targets))
	for _, t := range targets {
		if caps, ok := a.nodeCaps[t.NodeID]; ok {
			out[t.NodeID] = ACLDecision{Capabilities: caps}
		} else {
			out[t.NodeID] = ACLDecision{Capabilities: []string{"browse", "preview", "download"}}
		}
	}
	return out, nil
}

func (a offlineStubACL) SpaceACLEpoch(_ context.Context, _ string) (int64, error) { return 7, nil }

type offlineStubDLP struct {
	disableLabels map[string]bool
}

func (d offlineStubDLP) CheckSyncIP(_ context.Context, _ string) DLPCheckIPResult {
	return DLPCheckIPResult{Allowed: true}
}

func (d offlineStubDLP) ResolveEffectivePolicy(_ context.Context, labelIDs []string) (offlineSensitivityPolicy, error) {
	for _, id := range labelIDs {
		if d.disableLabels[id] {
			return offlineSensitivityPolicy{DisableDownload: true}, nil
		}
	}
	return offlineSensitivityPolicy{}, nil
}

func TestCreateOfflineSessionPerNodeACLAndDLP(t *testing.T) {
	ds := memstore.New("sync")
	router := memstore.NewRouter(ds, nil)
	st := store.New(router.For(store.OwnerID))

	lookup := offlineStubSpaceLookup{
		details: map[string]offlineNodeDetail{
			"sp1/ok-node":  {Exists: true, SpaceID: "sp1", NodeID: "ok-node", AncestorIDs: []string{"root"}},
			"sp1/no-dl":    {Exists: true, SpaceID: "sp1", NodeID: "no-dl", AncestorIDs: []string{"root"}},
			"sp1/dlp-deny": {Exists: true, SpaceID: "sp1", NodeID: "dlp-deny", AncestorIDs: []string{"root"}},
		},
		labels: map[string][]string{
			"sp1/dlp-deny": {"lbl-secret"},
		},
	}
	acl := offlineStubACL{
		nodeCaps: map[string][]string{
			"":             {"browse", "preview", "download"}, // space root allows download
			"ok-node":      {"browse", "preview", "download"},
			"no-dl":        {"browse", "preview"}, // node denies download!
			"dlp-deny":     {"browse", "preview", "download"},
		},
	}
	dlp := offlineStubDLP{disableLabels: map[string]bool{"lbl-secret": true}}

	h := Handlers{
		Store:       st,
		SpaceLookup: lookup,
		ACL:         acl,
		DLP:         dlp,
		Responder:   offlineTestResponder{},
	}
	p := access.Principal{AccountID: "alice", AuthMethod: access.AuthCookie}

	doReq := func(nodeIDs []string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"spaceId": "sp1", "nodeIds": nodeIDs})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/offline-sessions", bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		h.createOfflineSession(rec, req, p)
		return rec
	}

	// 1. Denied when target node lacks download ACL (even though space root allows download).
	if rec := doReq([]string{"ok-node", "no-dl"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for node lacking download ACL, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Denied when target node has DLP sensitivity DisableDownload=true.
	if rec := doReq([]string{"ok-node", "dlp-deny"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for node blocked by DLP sensitivity DisableDownload, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Allowed when all target nodes permit download and pass DLP.
	if rec := doReq([]string{"ok-node"}); rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for allowed node, got %d body=%s", rec.Code, rec.Body.String())
	}
}

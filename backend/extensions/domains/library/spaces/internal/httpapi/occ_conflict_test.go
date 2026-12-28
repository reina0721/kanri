package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type captureErrorResponder struct {
	stubResponder
	lastSpec transport.ErrorSpec
}

func (c *captureErrorResponder) Error(w http.ResponseWriter, r *http.Request, spec transport.ErrorSpec) {
	c.lastSpec = spec
	c.stubResponder.Error(w, r, spec)
}

func TestMapErrConflictSplitAndIdempotencyMismatch(t *testing.T) {
	updatedAt := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	t.Run("version_mismatch maps to spaces.version_conflict with enriched params", func(t *testing.T) {
		resp := &captureErrorResponder{}
		h := Handlers{Responder: resp}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPut, "/api/v1/spaces/sp-1/nodes/nd-1/content", nil)

		h.mapErr(w, r, api.ConflictError{
			Reason:            "version_mismatch",
			ExpectedVersionNo: 2,
			CurrentVersionNo:  4,
			CurrentBlobHash:   "abc123",
			CurrentPath:       "/docs/readme.md",
			CurrentUpdatedBy:  "acc_1",
			CurrentUpdatedAt:  updatedAt,
			CurrentSource:     api.SourceWebEdit,
			SameActor:         true,
			CurrentContent:    "# Latest server text",
		})
		if w.Code != http.StatusConflict {
			t.Fatalf("status=%d want 409", w.Code)
		}
		if resp.lastSpec.Code != "spaces.version_conflict" {
			t.Fatalf("code=%q want spaces.version_conflict", resp.lastSpec.Code)
		}
		if resp.lastSpec.Params["expectedVersionNo"] != int64(2) {
			t.Fatalf("expectedVersionNo=%v want 2", resp.lastSpec.Params["expectedVersionNo"])
		}
		if resp.lastSpec.Params["currentVersionNo"] != int64(4) {
			t.Fatalf("currentVersionNo=%v want 4", resp.lastSpec.Params["currentVersionNo"])
		}
		if resp.lastSpec.Params["sameActor"] != true {
			t.Fatalf("sameActor=%v want true", resp.lastSpec.Params["sameActor"])
		}
		if resp.lastSpec.Params["currentContent"] != "# Latest server text" {
			t.Fatalf("currentContent=%v want latest text", resp.lastSpec.Params["currentContent"])
		}
		if resp.lastSpec.Params["currentSource"] != api.SourceWebEdit {
			t.Fatalf("currentSource=%v want web_edit", resp.lastSpec.Params["currentSource"])
		}
		if resp.lastSpec.Params["currentUpdatedAt"] != updatedAt.Format(time.RFC3339) {
			t.Fatalf("currentUpdatedAt=%v want %s", resp.lastSpec.Params["currentUpdatedAt"], updatedAt.Format(time.RFC3339))
		}
	})

	t.Run("name_exists maps to spaces.name_conflict", func(t *testing.T) {
		resp := &captureErrorResponder{}
		h := Handlers{Responder: resp}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/files", nil)

		h.mapErr(w, r, api.ConflictError{Reason: "name_exists", CurrentPath: "/docs/a.md"})
		if w.Code != http.StatusConflict {
			t.Fatalf("status=%d want 409", w.Code)
		}
		if resp.lastSpec.Code != "spaces.name_conflict" {
			t.Fatalf("code=%q want spaces.name_conflict", resp.lastSpec.Code)
		}
		if _, hasSameActor := resp.lastSpec.Params["sameActor"]; hasSameActor {
			t.Fatalf("did not expect sameActor on name_conflict")
		}
	})

	t.Run("sync_conflicts_detected maps to spaces.sync_conflict", func(t *testing.T) {
		resp := &captureErrorResponder{}
		h := Handlers{Responder: resp}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/sync/push", nil)

		h.mapErr(w, r, api.ConflictError{Reason: "sync_conflicts_detected"})
		if w.Code != http.StatusConflict || resp.lastSpec.Code != "spaces.sync_conflict" {
			t.Fatalf("got status=%d code=%q want 409 spaces.sync_conflict", w.Code, resp.lastSpec.Code)
		}
	})

	t.Run("idempotency mismatch maps to 422 spaces.idempotency_mismatch", func(t *testing.T) {
		resp := &captureErrorResponder{}
		h := Handlers{Responder: resp}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPut, "/api/v1/spaces/sp-1/nodes/nd-1/content", nil)

		h.mapErr(w, r, api.ErrIdempotencyMismatch)
		if w.Code != http.StatusUnprocessableEntity || resp.lastSpec.Code != "spaces.idempotency_mismatch" {
			t.Fatalf("got status=%d code=%q want 422 spaces.idempotency_mismatch", w.Code, resp.lastSpec.Code)
		}
		var env map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("invalid json response: %v", err)
		}
	})
}

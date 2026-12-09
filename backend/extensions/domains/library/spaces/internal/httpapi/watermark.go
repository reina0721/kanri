package httpapi

import (
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"net/http"
)

func (h Handlers) previewWatermark(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "private, no-store")
	var req struct {
		Template  *string `json:"template"`
		SpaceName string  `json:"spaceName"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	template := spaces.DefaultWatermarkTemplate
	if req.Template != nil {
		template = *req.Template
	}
	spaceName := req.SpaceName
	if spaceName == "" {
		spaceName = "Engineering"
	}
	sample := spaces.WatermarkVars{UserName: "Alice", UID: 10002, Email: "alice@example.com", SpaceName: spaceName, FileName: "example.pdf", ClientIP: "192.0.2.1", Now: clock.Now(h.Clock)}
	h.Responder.OK(w, r, map[string]any{
		"defaultTemplate": spaces.DefaultWatermarkTemplate, "variables": spaces.WatermarkPlaceholders(), "text": spaces.RenderWatermarkTemplate(template, sample),
	})
}

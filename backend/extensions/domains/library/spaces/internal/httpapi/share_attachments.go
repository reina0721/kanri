package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

const visitorCookie = "kanri_share_visitor"
const viewCookie = "kanri_share_view"

var auditShareAttachments = audit.Define("spaces.share.attachments")

func (h Handlers) visitorToken(w http.ResponseWriter, r *http.Request) (string, error) {
	cookie := transport.VisitorCookie(h.CookieTransport, r, visitorCookie)
	if c, err := r.Cookie(cookie.Name); err == nil {
		if raw, e := base64.RawURLEncoding.DecodeString(c.Value); e == nil && len(raw) == 32 {
			return c.Value, nil
		}
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	cookie.Value = token
	http.SetCookie(w, &cookie)
	return token, nil
}

func (h Handlers) setShareViewCookie(w http.ResponseWriter, r *http.Request, token string, deadline int64) {
	cookie := transport.VisitorCookie(h.CookieTransport, r, viewCookie)
	cookie.Value = token
	cookie.Path = strings.TrimSuffix(r.URL.EscapedPath(), "/access")
	cookie.Expires = time.UnixMilli(deadline)
	http.SetCookie(w, &cookie)
}

func (h Handlers) viewer(w http.ResponseWriter, r *http.Request, p *access.Principal, token, opening string, resume, hydrateWatermark bool) (api.Actor, error) {
	actor := h.shareActorFor(r.Context(), r, p, hydrateWatermark)
	visitor, err := h.visitorToken(w, r)
	if err != nil {
		return actor, err
	}
	if token == "" && resume {
		cookie := transport.VisitorCookie(h.CookieTransport, r, viewCookie)
		if c, err := r.Cookie(cookie.Name); err == nil {
			token = c.Value
		}
	}
	actor.ShareAdmission = api.ShareAdmission{VisitorToken: visitor, ViewToken: token, OpeningID: opening}
	return actor, nil
}

func (h Handlers) attachmentCandidates(w http.ResponseWriter, r *http.Request, p access.Principal) {
	version, items, err := h.Store.ShareAttachmentCandidates(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorForReq(hotcache.WithFreshReads(r.Context()), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]map[string]any, 0, len(items))
	for _, i := range items {
		dtos = append(dtos, map[string]any{"nodeId": i.NodeID, "name": i.Name, "mimeType": i.MIMEType, "canDownload": i.CanDownload})
	}
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.OK(w, r, map[string]any{"versionNo": version, "items": dtos})
}

func (h Handlers) setAttachments(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req struct {
		IDs      *[]string `json:"attachmentNodeIds"`
		Version  int64     `json:"documentVersionNo"`
		Revision *int64    `json:"expectedRevision"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if req.IDs == nil || req.Revision == nil {
		h.mapErr(w, r, api.ErrInvalidInput)
		return
	}
	link, err := h.Store.SetShareAttachments(r.Context(), r.PathValue("spaceId"), r.PathValue("shareId"), *req.IDs, req.Version, *req.Revision, h.actorForReq(hotcache.WithFreshReads(r.Context()), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditShareAttachments, Actor: audit.UUID(p.AccountID), Object: audit.Ref("share", link.ShareID), Outcome: audit.Succeeded})
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.OK(w, r, map[string]any{"revision": link.Revision, "attachmentNodeIds": link.AttachmentNodeIDs})
}

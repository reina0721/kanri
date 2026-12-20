package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
)

func normalizeCollabOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if trimmed == "*" {
		return "*", true
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

func (h Handlers) validateCollabOrigin(r *http.Request) bool {
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	normOrigin, ok := normalizeCollabOrigin(rawOrigin)
	if !ok || normOrigin == "*" {
		return false
	}
	if h.Store != nil {
		if allowed := h.Store.AllowedOrigins(r.Context()); len(allowed) > 0 {
			for _, a := range allowed {
				if a == "*" || a == normOrigin {
					return true
				}
			}
			return false
		}
	}
	if originURL, err := url.Parse(normOrigin); err == nil && strings.EqualFold(originURL.Host, r.Host) {
		return true
	}
	if h.Admission != nil {
		return admission.AllowOrigin(r.Context(), h.Admission, admission.Interaction)
	}
	return false
}

func (h Handlers) serveCollabWS(w http.ResponseWriter, r *http.Request) {
	if !h.validateCollabOrigin(r) {
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusForbidden, "locks.origin_denied")
		} else {
			http.Error(w, "origin not allowed", http.StatusForbidden)
		}
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	peer, joinErr := h.Store.JoinCollabRoom(r.Context(), spaceID, nodeID, ticket)
	switch {
	case errors.Is(joinErr, api.ErrInvalidTicket):
		http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
		return
	case errors.Is(joinErr, api.ErrDisabled):
		http.Error(w, "collaboration disabled", http.StatusForbidden)
		return
	case joinErr != nil && !errors.Is(joinErr, api.ErrRoomFull):
		http.Error(w, "collaboration unavailable", http.StatusServiceUnavailable)
		return
	}
	// Explicit CSWSH Origin validation already succeeded above; allow verified origins here.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		if peer != nil {
			peer.Leave()
		}
		return
	}
	if joinErr != nil {
		// A failed close handshake cannot retain a room slot: admission already failed.
		_ = conn.Close(websocket.StatusTryAgainLater, "room full")
		return
	}
	// Room cleanup runs independently of the remote peer acknowledging closure.
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "session closed") }()
	defer peer.Leave()
	conn.SetReadLimit(4 << 20)

	history, err := peer.History(r.Context())
	if err != nil {
		// Close handshake error cannot preserve the session after initial history loading failed.
		_ = conn.Close(websocket.StatusInternalError, "history unavailable")
		return
	}
	for _, frame := range history {
		if err := writeFrame(r.Context(), conn, frame); err != nil {
			return
		}
	}
	if err := writeTextFrame(r.Context(), conn, `{"type":"synced"}`); err != nil {
		return
	}
	heartbeat := 25 * time.Second
	if prov, ok := h.Store.(interface{ CollabHeartbeatSeconds(context.Context) int }); ok {
		if sec := prov.CollabHeartbeatSeconds(r.Context()); sec > 0 {
			heartbeat = time.Duration(sec) * time.Second
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		pingTicker := time.NewTicker(heartbeat)
		defer pingTicker.Stop()
		updates := peer.Updates()
		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-updates:
				if !ok || writeFrame(ctx, conn, frame) != nil {
					return
				}
			case <-pingTicker.C:
				pingCtx, cancelPing := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(pingCtx)
				cancelPing()
				if err != nil {
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-writerDone
	}()

	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		switch msgType {
		case websocket.MessageBinary:
			peer.ApplyFrame(ctx, data)
		case websocket.MessageText:
			var snapshot struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if json.Unmarshal(data, &snapshot) == nil && snapshot.Type == "snapshot" {
				peer.SaveSnapshot(ctx, snapshot.Text)
			}
		}
	}
}

func writeFrame(ctx context.Context, conn *websocket.Conn, frame []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageBinary, frame)
}

func writeTextFrame(ctx context.Context, conn *websocket.Conn, payload string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, []byte(payload))
}

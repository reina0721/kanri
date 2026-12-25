package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/hub"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/locales"
)

const (
	DrainHookID      = "realtime-gateway"
	DefaultHeartbeat = 25 * time.Second
	maxWSReadBytes   = 16 * 1024
	wsWriteTimeout   = 10 * time.Second
)

// StreamHandlers binds WebSocket, SSE, and graceful drain hooks for domains.gateway.
type StreamHandlers struct {
	Engine            api.Engine
	Responder         transport.Responder
	Admission         admission.Policy
	HeartbeatInterval time.Duration
}

type clientControlFrame struct {
	Type    string `json:"type"`
	Channel string `json:"channel,omitempty"`
}

type wireFrameDTO struct {
	Channel   string          `json:"channel"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp int64           `json:"timestamp"`
}

type connectedPayload struct {
	SessionID     string   `json:"sessionId"`
	Authenticated bool     `json:"authenticated"`
	Channels      []string `json:"channels"`
}

type reconnectPayload struct {
	Reason       string `json:"reason"`
	RetryAfterMs int    `json:"retryAfterMs"`
}

// Register contributes GET /api/v1/realtime/ws and GET /api/v1/realtime/sse to transport.stream.routes@1.
func (h StreamHandlers) Register(routes transport.StreamRoutes) error {
	defs := []transport.StreamRoute{
		{
			ID:             "GET /api/v1/realtime/ws",
			Method:         http.MethodGet,
			Path:           "/api/v1/realtime/ws",
			OperationOwner: "gateway",
			OperationName:  "GET /api/v1/realtime/ws",
			Handle:         http.HandlerFunc(h.handleWS),
		},
		{
			ID:             "GET /api/v1/realtime/sse",
			Method:         http.MethodGet,
			Path:           "/api/v1/realtime/sse",
			OperationOwner: "gateway",
			OperationName:  "GET /api/v1/realtime/sse",
			Handle:         http.HandlerFunc(h.handleSSE),
		},
	}
	for _, rt := range defs {
		if err := routes.AddStreamRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

// RegisterHTTP mounts GET /api/v1/realtime/ws and GET /api/v1/realtime/sse as Streaming routes
// on the main HTTP listener ("transport.http.routes@1") so single-port deployments support realtime push.
func (h StreamHandlers) RegisterHTTP(routes transport.Routes) error {
	defs := []transport.Route{
		{
			ID:             "GET /api/v1/realtime/ws",
			Method:         http.MethodGet,
			Path:           "/api/v1/realtime/ws",
			Streaming:      true,
			OperationOwner: "gateway",
			OperationName:  "GET /api/v1/realtime/ws",
			Handle:         http.HandlerFunc(h.handleWS),
		},
		{
			ID:             "GET /api/v1/realtime/sse",
			Method:         http.MethodGet,
			Path:           "/api/v1/realtime/sse",
			Streaming:      true,
			OperationOwner: "gateway",
			OperationName:  "GET /api/v1/realtime/sse",
			Handle:         http.HandlerFunc(h.handleSSE),
		},
	}
	for _, rt := range defs {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

// DrainHook returns the graceful shutdown hook contributed to realtime.drain@1.
func (h StreamHandlers) DrainHook() realtime.DrainHook {
	return realtime.DrainHook{
		ID:    DrainHookID,
		Drain: h.Engine.Drain,
	}
}

func (h StreamHandlers) heartbeat(ctx context.Context) time.Duration {
	if h.HeartbeatInterval > 0 {
		return h.HeartbeatInterval
	}
	if d := h.Engine.HeartbeatInterval(ctx); d > 0 {
		return d
	}
	return DefaultHeartbeat
}

func (h StreamHandlers) writeErr(w http.ResponseWriter, r *http.Request, status int, retryAfter int, code string) {
	if h.Responder != nil {
		if retryAfter > 0 {
			transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), status, retryAfter, code, nil)
			return
		}
		transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
		return
	}
	locale, msg := locales.Catalog().Render(transport.AcceptedLocales(r.Context()), code, nil)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", locale)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	w.WriteHeader(status)
	// Response writer failure on error envelope cannot be recovered once status is written.
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: code, Message: msg},
	})
}

func (h StreamHandlers) validateOrigin(r *http.Request) bool {
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	normOrigin, ok := hub.NormalizeOrigin(rawOrigin)
	if !ok || normOrigin == "*" {
		return false
	}
	allowed := h.Engine.AllowedOrigins(r.Context())
	if len(allowed) > 0 {
		for _, a := range allowed {
			if a == "*" || a == normOrigin {
				return true
			}
		}
		return false
	}
	if originURL, err := url.Parse(normOrigin); err == nil && strings.EqualFold(originURL.Host, r.Host) {
		return true
	}
	if h.Admission != nil {
		return admission.AllowOrigin(r.Context(), h.Admission, admission.Interaction)
	}
	return false
}

func (h StreamHandlers) authenticateAndCollectChannels(w http.ResponseWriter, r *http.Request) (accountID string, uid int64, superAdmin bool, channels []string, ok bool) {
	if h.Engine.IsDraining() {
		h.writeErr(w, r, http.StatusServiceUnavailable, 5, "gateway.draining")
		return "", 0, false, nil, false
	}
	if !h.validateOrigin(r) {
		h.writeErr(w, r, http.StatusForbidden, 0, "gateway.origin_denied")
		return "", 0, false, nil, false
	}

	ticketToken := strings.TrimSpace(r.URL.Query().Get("ticket"))
	var ticketChannels []string
	if ticketToken != "" {
		id, valid := h.Engine.RedeemTicket(r.Context(), ticketToken)
		if !valid {
			h.writeErr(w, r, http.StatusUnauthorized, 0, "gateway.invalid_ticket")
			return "", 0, false, nil, false
		}
		accountID = id.AccountID
		uid = id.UID
		superAdmin = id.SuperAdmin
		ticketChannels = id.Channels
	}

	var subj admission.Subject
	if accountID != "" {
		subj = admission.VerifiedUUID(accountID)
	}
	release, allowed, retryAfter := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, subj)
	if !allowed {
		h.writeErr(w, r, http.StatusTooManyRequests, retryAfter, "gateway.rate_limited")
		return "", 0, false, nil, false
	}
	release()

	requested := parseQueryChannels(r)
	merged := make([]string, 0, len(ticketChannels)+len(requested))
	for _, ch := range append(ticketChannels, requested...) {
		ch = strings.TrimSpace(ch)
		if ch == "" || slices.Contains(merged, ch) {
			continue
		}
		if err := h.Engine.AuthorizeChannel(r.Context(), ch, accountID, superAdmin); err != nil {
			if errors.Is(err, hub.ErrChannelForbidden) {
				h.writeErr(w, r, http.StatusForbidden, 0, "gateway.channel_forbidden")
			} else {
				h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.invalid_channel")
			}
			return "", 0, false, nil, false
		}
		merged = append(merged, ch)
		if len(merged) > hub.MaxChannelsPerSession {
			h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.too_many_channels")
			return "", 0, false, nil, false
		}
	}
	return accountID, uid, superAdmin, merged, true
}

func parseQueryChannels(r *http.Request) []string {
	q := r.URL.Query()
	var out []string
	for _, key := range []string{"channel", "channels", "room"} {
		for _, val := range q[key] {
			for _, part := range strings.Split(val, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
	}
	return out
}

func requestSurface(r *http.Request) string {
	if s := strings.TrimSpace(r.URL.Query().Get("surface")); s != "" {
		return s
	}
	if s := strings.TrimSpace(r.Header.Get("X-Kanri-Surface")); s != "" {
		return s
	}
	return "web"
}

func (h StreamHandlers) openSession(ctx context.Context, accountID string, uid int64, superAdmin bool, channels []string, surface string) (api.Session, error) {
	if opt, ok := h.Engine.(interface {
		OpenSessionWithOptions(context.Context, string, int64, bool, []string, string) (api.Session, error)
	}); ok {
		return opt.OpenSessionWithOptions(ctx, accountID, uid, superAdmin, channels, surface)
	}
	return h.Engine.OpenSessionWithRole(ctx, accountID, uid, superAdmin, channels)
}

func (h StreamHandlers) handleWS(w http.ResponseWriter, r *http.Request) {
	accountID, uid, superAdmin, channels, ok := h.authenticateAndCollectChannels(w, r)
	if !ok {
		return
	}

	sess, err := h.openSession(r.Context(), accountID, uid, superAdmin, channels, requestSurface(r))
	if err != nil {
		switch {
		case errors.Is(err, hub.ErrDraining):
			h.writeErr(w, r, http.StatusServiceUnavailable, 5, "gateway.draining")
		case errors.Is(err, hub.ErrTooManyConnections):
			h.writeErr(w, r, http.StatusTooManyRequests, 5, "gateway.too_many_connections")
		case errors.Is(err, hub.ErrTooManyChannels):
			h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.too_many_channels")
		case errors.Is(err, hub.ErrChannelForbidden):
			h.writeErr(w, r, http.StatusForbidden, 0, "gateway.channel_forbidden")
		case errors.Is(err, hub.ErrInvalidChannel):
			h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.invalid_channel")
		default:
			h.writeErr(w, r, http.StatusServiceUnavailable, 0, "gateway.service_unavailable")
		}
		return
	}
	defer sess.Close()

	// Strict CSWSH Origin verification already succeeded above; allow configured cross-origin hosts here.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		h.writeErr(w, r, http.StatusBadRequest, 0, "gateway.upgrade_failed")
		return
	}
	conn.SetReadLimit(maxWSReadBytes)

	connCtx, cancelConn := context.WithCancel(r.Context())
	defer cancelConn()

	if err := writeWSFrame(connCtx, conn, makeConnectedFrame(sess)); err != nil {
		// Closing upgraded socket after failed initial write prevents leaking descriptors.
		_ = conn.CloseNow()
		return
	}

	readErrCh := make(chan error, 1)
	ctrlOutCh := make(chan wireFrameDTO, 4)
	go func() {
		readErrCh <- h.readWSLoop(connCtx, conn, sess, ctrlOutCh)
	}()

	pingTicker := time.NewTicker(h.heartbeat(connCtx))
	defer pingTicker.Stop()

	for {
		select {
		case <-sess.DrainSignal():
			// Notify WebSocket peer with RFC 6455 Going Away (1001) so clients reconnect with jitter.
			_ = conn.Close(websocket.StatusGoingAway, "server_draining")
			cancelConn()
			<-readErrCh
			return
		case err := <-readErrCh:
			cancelConn()
			if err != nil && websocket.CloseStatus(err) == -1 {
				// Peer disconnected abruptly without a close frame; release underlying socket.
				_ = conn.CloseNow()
			}
			return
		case frame := <-ctrlOutCh:
			if err := writeWSFrame(connCtx, conn, frame); err != nil {
				cancelConn()
				// Write failure tears down the connection; reader exits on canceled context.
				_ = conn.CloseNow()
				<-readErrCh
				return
			}
		case frame := <-sess.Send():
			if err := writeWSFrame(connCtx, conn, projectFrame(frame)); err != nil {
				cancelConn()
				// Write failure tears down the connection; reader exits on canceled context.
				_ = conn.CloseNow()
				<-readErrCh
				return
			}
		case <-pingTicker.C:
			pingCtx, cancelPing := context.WithTimeout(connCtx, wsWriteTimeout)
			err := conn.Ping(pingCtx)
			cancelPing()
			if err != nil {
				cancelConn()
				// Ping timeout indicates dead peer; close underlying socket immediately.
				_ = conn.CloseNow()
				<-readErrCh
				return
			}
		case <-connCtx.Done():
			// Request context canceled; close socket and await reader goroutine exit.
			_ = conn.Close(websocket.StatusNormalClosure, "client_closed")
			<-readErrCh
			return
		}
	}
}

func (h StreamHandlers) readWSLoop(ctx context.Context, conn *websocket.Conn, sess api.Session, ctrlOut chan<- wireFrameDTO) error {
	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if msgType != websocket.MessageText {
			continue
		}
		var ctrl clientControlFrame
		if err := json.Unmarshal(data, &ctrl); err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(ctrl.Type)) {
		case "subscribe":
			if ctrl.Channel != "" {
				// Rejected subscriptions are ignored without crashing healthy active channels.
				_ = sess.Subscribe(ctx, ctrl.Channel)
			}
		case "unsubscribe":
			if ctrl.Channel != "" {
				sess.Unsubscribe(ctrl.Channel)
			}
		case "ping":
			pong := wireFrameDTO{
				Channel:   "system",
				Event:     "pong",
				Payload:   json.RawMessage(`{}`),
				Timestamp: time.Now().UTC().UnixMilli(),
			}
			select {
			case ctrlOut <- pong:
			default:
			}
		}
	}
}

func writeWSFrame(ctx context.Context, conn *websocket.Conn, frame wireFrameDTO) error {
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	wCtx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageText, raw)
}

func (h StreamHandlers) handleSSE(w http.ResponseWriter, r *http.Request) {
	accountID, uid, superAdmin, channels, ok := h.authenticateAndCollectChannels(w, r)
	if !ok {
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		h.writeErr(w, r, http.StatusServiceUnavailable, 0, "gateway.upgrade_failed")
		return
	}

	sess, err := h.openSession(r.Context(), accountID, uid, superAdmin, channels, requestSurface(r))
	if err != nil {
		switch {
		case errors.Is(err, hub.ErrDraining):
			h.writeErr(w, r, http.StatusServiceUnavailable, 5, "gateway.draining")
		case errors.Is(err, hub.ErrTooManyConnections):
			h.writeErr(w, r, http.StatusTooManyRequests, 5, "gateway.too_many_connections")
		case errors.Is(err, hub.ErrTooManyChannels):
			h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.too_many_channels")
		case errors.Is(err, hub.ErrChannelForbidden):
			h.writeErr(w, r, http.StatusForbidden, 0, "gateway.channel_forbidden")
		case errors.Is(err, hub.ErrInvalidChannel):
			h.writeErr(w, r, http.StatusUnprocessableEntity, 0, "gateway.invalid_channel")
		default:
			h.writeErr(w, r, http.StatusServiceUnavailable, 0, "gateway.service_unavailable")
		}
		return
	}
	defer sess.Close()

	// Clear per-request deadlines on main HTTP listeners so long-lived SSE streams survive WriteTimeout.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	_ = rc.SetReadDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	defaultEnvelope := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("envelope")), "message")
	writeFrame := func(event string, payload any) error {
		if defaultEnvelope {
			return writeSSEDefaultMessage(w, flusher, payload)
		}
		return writeSSEEvent(w, flusher, event, payload)
	}

	if err := writeFrame("connected", makeConnectedFrame(sess)); err != nil {
		return
	}

	hbTicker := time.NewTicker(h.heartbeat(r.Context()))
	defer hbTicker.Stop()

	for {
		select {
		case <-sess.DrainSignal():
			retryMs := 2000
			if eng, ok := h.Engine.(*hub.Engine); ok {
				retryMs = eng.JitterRetryMillis()
			}
			// Emit reconnect advisory before closing SSE response stream cleanly.
			if defaultEnvelope {
				raw, _ := json.Marshal(reconnectPayload{Reason: "server_draining", RetryAfterMs: retryMs})
				_ = writeSSEDefaultMessage(w, flusher, wireFrameDTO{
					Channel:   "system",
					Event:     "reconnect",
					Payload:   raw,
					Timestamp: time.Now().UTC().UnixMilli(),
				})
			} else {
				_ = writeSSEEvent(w, flusher, "reconnect", reconnectPayload{
					Reason:       "server_draining",
					RetryAfterMs: retryMs,
				})
			}
			return
		case frame := <-sess.Send():
			eventName := sanitizeSSEEvent(frame.Event)
			if err := writeFrame(eventName, projectFrame(frame)); err != nil {
				return
			}
		case <-hbTicker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func projectFrame(frame api.Frame) wireFrameDTO {
	payload := json.RawMessage("{}")
	if len(frame.Payload) > 0 && json.Valid(frame.Payload) {
		payload = json.RawMessage(frame.Payload)
	}
	return wireFrameDTO{
		Channel:   frame.Channel,
		Event:     frame.Event,
		Payload:   payload,
		Timestamp: frame.Timestamp,
	}
}

func makeConnectedFrame(sess api.Session) wireFrameDTO {
	raw, _ := json.Marshal(connectedPayload{
		SessionID:     sess.ID(),
		Authenticated: sess.AccountID() != "",
		Channels:      sess.Channels(),
	})
	return wireFrameDTO{
		Channel:   "system",
		Event:     "connected",
		Payload:   raw,
		Timestamp: time.Now().UTC().UnixMilli(),
	}
}

func writeSSEDefaultMessage(w http.ResponseWriter, flusher http.Flusher, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", sanitizeSSEEvent(event), raw); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func sanitizeSSEEvent(name string) string {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" || strings.ContainsAny(cleaned, "\r\n") {
		return "message"
	}
	return cleaned
}

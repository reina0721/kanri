package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
)

func (h Handlers) serveCollabWS(w http.ResponseWriter, r *http.Request) {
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

	if history, err := peer.History(r.Context()); err == nil {
		for _, frame := range history {
			if err := writeFrame(r.Context(), conn, frame); err != nil {
				return
			}
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		updates := peer.Updates()
		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-updates:
				if !ok || writeFrame(ctx, conn, frame) != nil {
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

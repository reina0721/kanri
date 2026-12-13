package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/engine"
)

// Server exposes Engine control and fast-path Explorer shell-action dispatch over a local
// Windows Named Pipe (using Microsoft/go-winio with per-user SDDL ACL) or Unix socket on non-Windows.
type Server struct {
	eng      *engine.Engine
	pipePath string
	httpSrv  *http.Server
	ln       net.Listener
}

func NewServer(eng *engine.Engine, pipePath string) *Server {
	if strings.TrimSpace(pipePath) == "" {
		pipePath = DefaultPipePath()
	}
	return &Server{
		eng:      eng,
		pipePath: pipePath,
	}
}

func (s *Server) PipePath() string { return s.pipePath }

func (s *Server) Start() error {
	ln, err := listenPipe(s.pipePath)
	if err != nil {
		return err
	}
	s.ln = ln

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": engine.AppVersion})
	})
	mux.HandleFunc("/v1/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.eng.Snapshot(r.Context()))
	})
	mux.HandleFunc("/v1/shell-action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Action string `json:"action"`
			Path   string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "message": err.Error()})
			return
		}
		res, err := s.eng.HandleShellAction(r.Context(), req.Action, req.Path)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, res)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("/v1/pull", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		res, err := s.eng.PullSpace(r.Context(), req.SpaceID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return nil
}

func (s *Server) Close() error {
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(ctx)
	}
	if s.ln != nil {
		return s.ln.Close()
	}
	return nil
}

// Client talks to a running kanri-desktop or kanri-syncd instance over Named Pipe.
type Client struct {
	pipePath string
	http     *http.Client
}

func NewClient(pipePath string) *Client {
	if strings.TrimSpace(pipePath) == "" {
		pipePath = DefaultPipePath()
	}
	return &Client{
		pipePath: pipePath,
		http: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return dialPipe(ctx, pipePath)
				},
			},
		},
	}
}

func (c *Client) Ping(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://kanri-ipc/v1/health", nil)
	if err != nil {
		return false
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (c *Client) SendShellAction(ctx context.Context, action, localPath string) (engine.ShellActionResult, error) {
	body, _ := json.Marshal(map[string]string{"action": action, "path": localPath})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://kanri-ipc/v1/shell-action", bytes.NewReader(body))
	if err != nil {
		return engine.ShellActionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return engine.ShellActionResult{}, err
	}
	defer resp.Body.Close()
	var res engine.ShellActionResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		return engine.ShellActionResult{}, err
	}
	if resp.StatusCode >= 400 || !res.OK {
		if res.Message != "" {
			return res, errors.New(res.Message)
		}
		return res, fmt.Errorf("ipc shell action HTTP %d", resp.StatusCode)
	}
	return res, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/api"
)

// PendingBrowserFlow tracks an active RFC 8252 loopback PKCE login flow.
type PendingBrowserFlow struct {
	SessionID    string `json:"sessionId"`
	AuthorizeURL string `json:"authorizeUrl"`
	RedirectURI  string `json:"redirectUri"`
	State        string `json:"-"`
	CodeVerifier string `json:"-"`
	ExpiresAt    int64  `json:"expiresAt"`

	server   *http.Server
	resultCh chan callbackResult
	closeMu  sync.Once
}

type callbackResult struct {
	code string
	err  error
}

type DeviceMeta struct {
	DeviceName       string
	OSVersion        string
	Arch             string
	AppVersion       string
	AuthorizeBaseURL string
}

func generateRandomToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ComputeS256Challenge derives the RFC 7636 S256 challenge for a code verifier.
func ComputeS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// StartBrowserFlow binds a local ephemeral loopback HTTP server on 127.0.0.1:0,
// creates a PKCE auth session on the Kanri backend, and returns the authorize URL to launch in the browser.
func StartBrowserFlow(ctx context.Context, client *api.Client, dev DeviceMeta, scopes []string) (*PendingBrowserFlow, error) {
	verifier, err := generateRandomToken(48)
	if err != nil {
		return nil, err
	}
	stateTok, err := generateRandomToken(24)
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("auth: listen loopback callback: %w", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)

	if strings.TrimSpace(dev.Arch) == "" {
		dev.Arch = runtime.GOARCH
	}
	created, err := client.CreateAuthSession(ctx, api.CreateAuthSessionRequest{
		DeviceName:          dev.DeviceName,
		Platform:            runtime.GOOS,
		OSVersion:           dev.OSVersion,
		Arch:                dev.Arch,
		AppVersion:          dev.AppVersion,
		RedirectURI:         redirectURI,
		State:               stateTok,
		CodeChallenge:       ComputeS256Challenge(verifier),
		CodeChallengeMethod: "S256",
		Scopes:              scopes,
	})
	if err != nil {
		_ = ln.Close()
		return nil, err
	}

	authorizeURL := client.ResolveURL(created.AuthorizePath)
	if base := api.NormalizeServerURL(dev.AuthorizeBaseURL); base != "" && strings.HasPrefix(created.AuthorizePath, "/") {
		authorizeURL = base + created.AuthorizePath
	}

	flow := &PendingBrowserFlow{
		SessionID:    created.SessionID,
		AuthorizeURL: authorizeURL,
		RedirectURI:  redirectURI,
		State:        stateTok,
		CodeVerifier: verifier,
		ExpiresAt:    created.ExpiresAt,
		resultCh:     make(chan callbackResult, 1),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotState := q.Get("state")
		gotCode := strings.TrimSpace(q.Get("code"))
		if subtle.ConstantTimeCompare([]byte(gotState), []byte(stateTok)) != 1 || gotCode == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(renderCallbackHTML(false, "Invalid authorization state or missing code.")))
			return
		}
		select {
		case flow.resultCh <- callbackResult{code: gotCode}:
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(renderCallbackHTML(true, "Kanri Desktop has received your authorization. You can safely close this tab.")))
	})

	flow.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = flow.server.Serve(ln)
	}()

	return flow, nil
}

// WaitAndExchange blocks until the browser loopback callback arrives (or ctx expires)
// and exchanges the one-time authorization code + PKCE verifier for a scoped Kanri PAT.
func (f *PendingBrowserFlow) WaitAndExchange(ctx context.Context, client *api.Client) (api.AuthExchanged, error) {
	defer f.Close()
	select {
	case <-ctx.Done():
		return api.AuthExchanged{}, ctx.Err()
	case res := <-f.resultCh:
		if res.err != nil {
			return api.AuthExchanged{}, res.err
		}
		return f.ExchangeCode(ctx, client, res.code)
	}
}

// SubmitCallback delivers an authorization code received via kanri://auth/callback deep link.
func (f *PendingBrowserFlow) SubmitCallback(code, state string) error {
	if subtle.ConstantTimeCompare([]byte(state), []byte(f.State)) != 1 {
		return errors.New("auth: invalid callback state")
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return errors.New("auth: missing authorization code")
	}
	select {
	case f.resultCh <- callbackResult{code: trimmed}:
	default:
	}
	return nil
}

// ExchangeCode completes the flow with a manually copied one-time authorization code.
func (f *PendingBrowserFlow) ExchangeCode(ctx context.Context, client *api.Client, manualCode string) (api.AuthExchanged, error) {
	defer f.Close()
	code := strings.TrimSpace(manualCode)
	if code == "" {
		return api.AuthExchanged{}, errors.New("auth: authorization code is required")
	}
	return client.ExchangeAuthSession(ctx, api.ExchangeAuthRequest{
		SessionID:    f.SessionID,
		Code:         code,
		CodeVerifier: f.CodeVerifier,
	})
}

func (f *PendingBrowserFlow) Close() {
	f.closeMu.Do(func() {
		if f.server != nil {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = f.server.Shutdown(shutCtx)
		}
	})
}

func renderCallbackHTML(ok bool, message string) string {
	title := "Kanri Desktop"
	accent := "#16a34a"
	heading := "Connected"
	if !ok {
		accent = "#dc2626"
		heading = "Authorization Error"
	}
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>%s</title><style>body{font-family:system-ui,-apple-system,Segoe UI,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#0f172a;color:#e2e8f0}.card{max-width:420px;padding:28px 32px;border-radius:14px;background:#1e293b;border:1px solid #334155;text-align:center}h1{margin:0 0 10px;font-size:20px;color:%s}p{margin:0;font-size:14px;line-height:1.6;color:#cbd5e1}</style></head><body><div class="card"><h1>%s</h1><p>%s</p></div></body></html>`,
		title, accent, heading, html.EscapeString(message))
}

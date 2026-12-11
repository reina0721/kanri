package driver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

type stubSafeHTTP struct {
	client *http.Client
}

func (s stubSafeHTTP) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return s.client.Do(req)
}

func TestRouterProbeMeilisearchEmptyIndexIsHealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "available"})
		case "/version":
			if r.Header.Get("Authorization") != "Bearer secret-key" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"pkgVersion": "1.12.0"})
		default:
			http.Error(w, `{"code":"index_not_found"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	router := NewRouter(searchindex.RuntimeSettings{Driver: "embedded"}, stubSafeHTTP{client: srv.Client()}, nil)
	res, err := router.Probe(context.Background(), searchindex.RuntimeSettings{
		Driver:    "meilisearch",
		Endpoint:  srv.URL,
		APIKey:    "secret-key",
		IndexName: "kanri_nodes",
	})
	if err != nil {
		t.Fatalf("expected healthy probe on empty meilisearch index, got err: %v", err)
	}
	if !res.Healthy || res.IndexExists || res.ServerVersion != "1.12.0" {
		t.Fatalf("unexpected probe result: %+v", res)
	}

	// Negative control: wrong API key must fail probe.
	badRes, badErr := router.Probe(context.Background(), searchindex.RuntimeSettings{
		Driver:   "meilisearch",
		Endpoint: srv.URL,
		APIKey:   "wrong-key",
	})
	if badErr == nil || badRes.Healthy {
		t.Fatalf("expected auth failure on wrong apiKey, got res=%+v err=%v", badRes, badErr)
	}
}

func TestRouterProbeOpenSearchEmptyIndexIsHealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			u, p, ok := r.BasicAuth()
			if !ok || u != "admin" || p != "pass" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": map[string]string{"distribution": "opensearch", "number": "2.18.0"},
			})
		default:
			http.Error(w, `{"error":"index_not_found_exception"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	router := NewRouter(searchindex.RuntimeSettings{Driver: "embedded"}, stubSafeHTTP{client: srv.Client()}, nil)
	res, err := router.Probe(context.Background(), searchindex.RuntimeSettings{
		Driver:    "opensearch",
		Endpoint:  srv.URL,
		Username:  "admin",
		Password:  "pass",
		IndexName: "kanri_nodes",
	})
	if err != nil {
		t.Fatalf("expected healthy opensearch probe, got err: %v", err)
	}
	if !res.Healthy || res.IndexExists || res.ServerVersion != "opensearch 2.18.0" {
		t.Fatalf("unexpected probe result: %+v", res)
	}
}

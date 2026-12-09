package transport_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestRequestBudgetLeavesTimeToReportExhaustedCleanup(t *testing.T) {
	const grace = 2 * time.Second
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, cancel, err := transport.WithRequestBudget(w, r, 30*time.Millisecond, grace)
		if err != nil {
			t.Errorf("request budget: %v", err)
			return
		}
		defer cancel()
		ctx := setup.WithCleanupBudget(req.Context(), grace)
		<-ctx.Done()
		cleanup, finish := setup.CleanupContext(ctx, grace)
		defer finish()
		<-cleanup.Done()
		http.Error(w, "rollback incomplete", http.StatusInternalServerError)
	}))
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 10 * time.Second
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusInternalServerError || string(body) != "rollback incomplete\n" {
		t.Fatalf("response %d %q, error %v", response.StatusCode, body, err)
	}
}

func TestRequestBudgetRespectsParent(t *testing.T) {
	parent, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	r := httptest.NewRequestWithContext(parent, http.MethodPost, "/", nil)
	req, cancel, err := transport.WithRequestBudget(httptest.NewRecorder(), r, time.Hour, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	parentEnd, _ := parent.Deadline()
	end, _ := req.Context().Deadline()
	stop()
	if !end.Equal(parentEnd) || req.Context().Err() != context.Canceled {
		t.Fatal("lost parent deadline or cancellation")
	}
}

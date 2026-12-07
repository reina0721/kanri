package testsupport

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCallJSONPassesDeleteBodyAndCookiesToRouter(t *testing.T) {
	const body = `{"videoId":42}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body || r.Method != "DELETE" || r.URL.Path != "/video/delete" || r.Header.Get("Cookie") != "uid=9" {
			t.Fatalf("request %s %s %q, %v", r.Method, r.URL.Path, got, err)
		}
		fmt.Fprint(w, `{"success":false,"message":"fixture"}`)
	})
	if out := CallJSON(t, h, "DELETE", "/video/delete", body, "uid=9", false); out["message"] != "fixture" {
		t.Fatal(out)
	}
}

func TestRequestAndCallSiteJSONUseActualTransportAndPreserveBodyHeaders(t *testing.T) {
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("Cookie") != "uid=9" {
			t.Error("request", err, r.Header.Get("Cookie"))
		}
		if r.Method == "DELETE" {
			if string(data) != "{}" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("request body/headers", string(data), r.Header)
			}
			fmt.Fprint(w, `{"success":false}`)
			return
		}
		if r.Header.Get("Content-Type") != "" || len(data) != 0 {
			t.Error("bodyless request", r.Header, string(data))
		}
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "denied")
	}))
	defer site.Close()
	CallSiteJSON(t, site.Client(), site.URL, "DELETE", "/video/delete", "{}", "uid=9", false)
	status, raw, err := Request(t.Context(), site.Client(), site.URL, "GET", "/video", "", "uid=9")
	if err != nil || status != http.StatusForbidden || string(raw) != "denied" {
		t.Fatal(status, string(raw), err)
	}
}

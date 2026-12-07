package recover

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanicOmitsPrivateQueryAndCause(t *testing.T) {
	var b bytes.Buffer
	h := Recover(slog.New(slog.NewJSONHandler(&b, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private panic") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/private-path?token=private-token", nil))
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"http.internal_error"`) || strings.Contains(w.Body.String(), "private") || strings.Contains(b.String(), "private") || !strings.Contains(b.String(), "request panicked") {
		t.Fatal(w.Code, w.Body.String(), b.String())
	}
}

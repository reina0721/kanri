package transport_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

type jsonCodec struct{}

func (jsonCodec) MediaType() string { return "application/json" }
func (jsonCodec) Decode(ctx context.Context, r io.Reader) (string, error) {
	var s string
	if err := ctx.Err(); err != nil {
		return "", err
	}
	err := json.NewDecoder(r).Decode(&s)
	return s, err
}
func (jsonCodec) Encode(ctx context.Context, w io.Writer, s string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(s)
}
func TestCodecAndHandlerKeepDeclaredMediaAndOperation(t *testing.T) {
	var codec transport.Codec[string] = jsonCodec{}
	route := transport.Route{ID: "echo", Method: "POST", Path: "/echo", OperationOwner: "echo", OperationName: "POST /echo", Handle: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := codec.Decode(r.Context(), r.Body)
		if err != nil {
			http.Error(w, "invalid", 400)
			return
		}
		w.Header().Set("Content-Type", codec.MediaType())
		if err = codec.Encode(r.Context(), w, v); err != nil {
			t.Error(err)
		}
	})}
	mux := http.NewServeMux()
	mux.Handle(route.Method+" "+route.Path, route.Handle)
	for _, tc := range []struct {
		body string
		code int
		want string
	}{{`"ok"`, 200, "\"ok\"\n"}, {`{`, 400, "invalid\n"}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(route.Method, route.Path, strings.NewReader(tc.body)))
		if w.Code != tc.code || w.Body.String() != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
		if tc.code == 200 && w.Header().Get("Content-Type") != codec.MediaType() {
			t.Fatal(w.Header())
		}
	}
}

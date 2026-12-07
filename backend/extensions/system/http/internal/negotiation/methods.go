package negotiation

import (
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

func Install(r chi.Router, routes []transport.Route, fallback func(http.ResponseWriter, *http.Request, int, []string)) {
	methods := []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodPut, http.MethodPatch}
	var extra []string
	for _, route := range routes {
		method := strings.ToUpper(route.Method)
		if !slices.Contains(methods, method) && !slices.Contains(extra, method) {
			extra = append(extra, method)
		}
	}
	slices.Sort(extra)
	methods = append(methods, extra...)
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		var allowed []string
		for _, method := range methods {
			if r.Match(chi.NewRouteContext(), method, req.URL.Path) {
				if !slices.Contains(allowed, method) {
					allowed = append(allowed, method)
				}
				if method == http.MethodGet {
					allowed = append(allowed, http.MethodHead)
				}
			}
		}
		if len(allowed) == 0 {
			if fallback != nil {
				fallback(w, req, http.StatusNotFound, nil)
				return
			}
			http.NotFound(w, req)
			return
		}
		// A resolved path with an unsupported method terminates here, outside any route handler.
		transport.Dispatch(req.Context(), "system.http.accept", "method negotiation")
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		switch req.Method {
		case http.MethodOptions:
			w.WriteHeader(http.StatusOK)
		case "HEAD", "GET", "PUT", "PATCH", "POST", "DELETE":
			if fallback != nil {
				fallback(w, req, http.StatusMethodNotAllowed, allowed)
				return
			}
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		default:
			if fallback != nil {
				fallback(w, req, http.StatusNotImplemented, allowed)
				return
			}
			http.Error(w, "Not Implemented", http.StatusNotImplemented)
		}
	})
}

package router

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Chi may map differently spelled parameters to the same endpoint. Inspect its
// published method/pattern pairs so validation follows the router's own grammar.
func checkMountedRoutes(r *chi.Mux, owners map[string]string) error {
	mounted := mountedKeys(r)
	if len(mounted) == len(owners) {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(owners)) {
		if mounted[key] {
			continue
		}
		// The router will be discarded. Restore the missing declaration to find
		// precisely which remaining endpoint replaced it, even for regexp routes.
		method, path, _ := strings.Cut(key, " ")
		r.Method(method, path, http.NotFoundHandler())
		restored := mountedKeys(r)
		for other := range mounted {
			if !restored[other] {
				return fmt.Errorf("route %s owned by %q conflicts with %s owned by %q", key, owners[key], other, owners[other])
			}
		}
		return fmt.Errorf("route %s owned by %q is missing after registration", key, owners[key])
	}
	return nil
}

func mountedKeys(r *chi.Mux) map[string]bool {
	keys := make(map[string]bool)
	for _, route := range r.Routes() {
		for method := range route.Handlers {
			keys[method+" "+route.Pattern] = true
		}
	}
	return keys
}

// chi reports an invalid method or route pattern by panicking during registration.
func mountRoute(r chi.Router, method, path string, h http.Handler) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("invalid route declaration: %v", cause)
		}
	}()
	r.Method(method, path, h)
	return nil
}

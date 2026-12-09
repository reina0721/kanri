// Package transport declares the optional HTTP contribution protocol.
package transport

import (
	"context"
	"net/http"
)

type Route struct {
	ID, Method, Path              string
	OperationOwner, OperationName string
	Permission                    string
	Streaming                     bool
	TimeoutMode                   TimeoutMode
	Handle                        http.Handler
}

type Routes interface{ AddRoute(Route) error }

// FallbackErrorHandler handles router-level 404/405/501 responses when an
// HTTP policy provider (such as platform/webpolicy) is selected in the profile.
type FallbackErrorHandler struct {
	ID     string
	Handle func(w http.ResponseWriter, r *http.Request, status int, allowed []string)
}

type FallbackErrorHandlers interface {
	AddErrorHandler(FallbackErrorHandler) error
}

type cookieMutationKey struct{}

// CookieMutation declares an operation whose guarded action changes state.
// Owners attach it to actual mutations, including legacy methods, at registration.
func CookieMutation(next http.Handler) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), cookieMutationKey{}, true)))
	})
}

func IsCookieMutation(ctx context.Context) bool {
	v, _ := ctx.Value(cookieMutationKey{}).(bool)
	return v
}

package cors

import (
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
	"github.com/rs/cors"
)

func CORS(cfg Settings) func(http.Handler) http.Handler {
	methods := []string{"GET", "HEAD", "POST", "DELETE", "OPTIONS", "PATCH", "PUT", "CONNECT", "TRACE"}
	policy := cors.New(cors.Options{
		AllowedMethods: methods, AllowedHeaders: []string{"*"},
		ExposedHeaders: []string{"ETag", "Location", "Content-Range", "Accept-Ranges", "X-Robots-Tag"},
		AllowCredentials: true, OptionsPassthrough: true,
		AllowOriginRequestFunc: func(r *http.Request, origin string) bool {
			u, ok := HTTPOrigin(origin)
			if !ok {
				return false
			}
			if len(cfg.AllowedOrigins) != 0 {
				return slices.Contains(cfg.AllowedOrigins, strings.ToLower(origin))
			}
			host := strings.ToLower(u.Hostname())
			reqHost := strings.ToLower(r.Host)
			if reqHostname, _, splitErr := net.SplitHostPort(reqHost); splitErr == nil {
				reqHost = reqHostname
			}
			if u.Scheme == "https" && (strings.EqualFold(u.Host, r.Host) || cfg.RootDomain != "" && (host == cfg.RootDomain || strings.HasSuffix(host, "."+cfg.RootDomain))) {
				return true
			}
			if cfg.AllowPlainHTTPSameHost && u.Scheme == "http" && host != "" && (strings.EqualFold(u.Host, r.Host) || host == reqHost) {
				return true
			}
			return cfg.Environment == "dev" && (host == "localhost" || net.ParseIP(host).IsLoopback())
		},
	})
	return func(next http.Handler) http.Handler {
		return policy.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			origin, method := r.Header.Get("Origin"), r.Method
			preflight := method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
			if preflight {
				method = r.Header.Get("Access-Control-Request-Method")
				// rs/cors appends a combined Vary even when the origin is absent or denied.
				vary := h.Values("Vary")
				h["Vary"] = append(vary[:len(vary)-1:len(vary)-1], "Origin")
			}
			// Method negotiation belongs to the router, including extension methods.
			if origin != "" && !slices.Contains(methods, method) && policy.OriginAllowed(r) {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
			}
			if len(h.Values("Access-Control-Allow-Origin")) > 1 {
				h.Set("Access-Control-Allow-Origin", origin)
			}
			if preflight && origin != "" {
				if h.Get("Access-Control-Allow-Origin") == "" {
					transport.WriteError(responder.New(), w, r, locales.Catalog(), http.StatusForbidden, "http.forbidden", nil)
					return
				}
				h.Add("Vary", "Access-Control-Request-Method")
				h.Add("Vary", "Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
				if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
					h.Set("Access-Control-Allow-Headers", requested)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}

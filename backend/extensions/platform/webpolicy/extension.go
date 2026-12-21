package webpolicy

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/api"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/access"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/cors"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/locale"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/recover"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/security"
)

type Settings = cors.Settings
type SecurityHeaderValues = security.HeaderValues
type SecurityHeaderProvider = security.Provider

type SecurityHeaderProviders struct {
	provider SecurityHeaderProvider
}

func NewSecurityHeaderProviders() *SecurityHeaderProviders { return &SecurityHeaderProviders{} }
func (*SecurityHeaderProviders) Identity(SecurityHeaderProvider) string {
	return "security-headers"
}
func (s *SecurityHeaderProviders) AddSecurityHeaderProvider(p SecurityHeaderProvider) error {
	if p == nil || s.provider != nil {
		return errors.New("missing or duplicate security header provider")
	}
	s.provider = p
	return nil
}

func Load(ctx context.Context, s config.Section) (Settings, error) { return cors.Load(ctx, s) }
func Register(cfg Settings, out transport.Layers, log *slog.Logger) error {
	return BindAdmission(LayerInputs{Settings: cfg, Layers: out, Logger: log})
}

type LayerInputs struct {
	Settings        Settings
	Layers          transport.Layers
	ErrorHandlers   transport.FallbackErrorHandlers
	SecurityHeaders *SecurityHeaderProviders
	Logger          *slog.Logger
	Observer        telemetry.Observer
	RequestSource   api.RequestSource
}

func BindAdmission(in LayerInputs) error {
	localeWrap := locale.Middleware()
	if in.RequestSource != nil {
		baseLocale := localeWrap
		localeWrap = func(next http.Handler) http.Handler {
			return baseLocale(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(in.RequestSource.Context(r)))
			}))
		}
	}
	var headerProvider SecurityHeaderProvider
	if in.SecurityHeaders != nil {
		headerProvider = in.SecurityHeaders.provider
	}
	var isTrustedProxy func(*http.Request) bool
	if checker, ok := in.RequestSource.(interface{ IsTrustedProxyRequest(*http.Request) bool }); ok {
		isTrustedProxy = checker.IsTrustedProxyRequest
	}
	secCfg := security.Config{
		HSTSHeader:        in.Settings.SecurityHSTSHeader,
		FrameOptions:      in.Settings.SecurityFrameOptions,
		ReferrerPolicy:    in.Settings.SecurityReferrerPolicy,
		PermissionsPolicy: in.Settings.SecurityPermissions,
		IsTrustedProxy:    isTrustedProxy,
	}
	for _, l := range []transport.Layer{
		{ID: "access-log", Order: 10, Wrap: access.Observe(in.Logger, in.Observer)},
		{ID: "recovery", Order: 20, Wrap: recover.Recover(in.Logger)},
		{ID: "security-headers", Order: 25, Wrap: security.Middleware(secCfg, headerProvider)},
		{ID: "cors", Order: 30, Wrap: cors.CORS(in.Settings)},
		{ID: "locale", Order: 35, Wrap: localeWrap},
		{ID: "head", Order: 40, Wrap: middleware.GetHead},
		{ID: "request-timeout", Order: 50, SkipStreaming: true, Wrap: defaultRequestTimeout},
	} {
		if err := in.Layers.AddLayer(l); err != nil {
			return err
		}
	}
	if in.ErrorHandlers != nil {
		if err := in.ErrorHandlers.AddErrorHandler(transport.FallbackErrorHandler{
			ID:     "webpolicy-json-errors",
			Handle: responder.FallbackError,
		}); err != nil {
			return err
		}
	}
	return nil
}

func defaultRequestTimeout(next http.Handler) http.Handler {
	ordinary := middleware.Timeout(20 * time.Second)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if transport.UsesRequestBudget(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		ordinary.ServeHTTP(w, r)
	})
}

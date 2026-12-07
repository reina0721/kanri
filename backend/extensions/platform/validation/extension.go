package validation

import (
	"context"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/validation/internal/binding"
	"github.com/reina0721/kanri/backend/extensions/platform/validation/internal/locales"
)

type Validator interface {
	ValidDTO(any, ...string) bool
	ValidHexColor(string) bool
}

// Localizer returns validation's leaf-owned i18n catalog for validation.* codes.
func Localizer() transport.Localizer { return locales.Catalog() }

// LocalizeFieldErrors translates field validation errors into the request's negotiated locale.
func LocalizeFieldErrors(r *http.Request, errs []transport.FieldError) []transport.FieldError {
	if len(errs) == 0 {
		return nil
	}
	accepted := transport.AcceptedLocales(r.Context())
	cat := locales.Catalog()
	out := make([]transport.FieldError, len(errs))
	for i, fe := range errs {
		params := map[string]any{"field": fe.Field}
		for k, v := range fe.Params {
			params[k] = v
		}
		_, msg := cat.Render(accepted, fe.Code, params)
		fe.Message = msg
		out[i] = fe
	}
	return out
}
type Rules = binding.Rules
type Settings struct{ ObserveBudget time.Duration }

func Load(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	const key = "VALIDATION_DTO_OBSERVE_BUDGET"
	raw, _ := section.Lookup(key)
	if raw == "" {
		return Settings{}, nil
	}
	budget, err := time.ParseDuration(raw)
	if err != nil || budget <= 0 {
		return Settings{}, &config.FieldError{Field: key}
	}
	return Settings{ObserveBudget: budget}, nil
}

type ValidationInputs struct {
	Settings Settings
	Rules    *Rules
	Observer telemetry.Observer
}

func Bind(in ValidationInputs) (result Validator, err error) {
	v, err := binding.Bind(in.Rules)
	if err != nil {
		return nil, err
	}
	if in.Observer == nil {
		return v, nil
	}
	return observed{Validator: v, observer: in.Observer, budget: in.Settings.ObserveBudget}, nil
}

type observed struct {
	Validator
	observer telemetry.Observer
	budget   time.Duration
}

func (v observed) ValidDTO(dto any, fields ...string) bool {
	start := time.Now()
	valid := v.Validator.ValidDTO(dto, fields...)
	elapsed := time.Since(start)
	outcome := "unknown"
	if v.budget > 0 {
		outcome = "within"
		if elapsed > v.budget {
			outcome = "over"
		}
	}
	telemetry.RecordWork(context.Background(), v.observer, "dto", outcome, elapsed)
	return valid
}

func NewRules() *Rules                     { return &Rules{} }
func Register(r *Rules) (Validator, error) { return binding.Bind(r) }

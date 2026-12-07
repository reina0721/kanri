package transport

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Envelope is the uniform modern success response wrapper (Decision D5).
// By default successful responses return only {"data": ...}; meta is included
// only for pagination or genuine dynamic notices.
type Envelope[T any] struct {
	Data T     `json:"data"`
	Meta *Meta `json:"meta,omitempty"`
}

// Meta holds optional response metadata such as pagination or a localized notice.
type Meta struct {
	Page   *PageMeta `json:"page,omitempty"`
	Notice *Notice   `json:"notice,omitempty"`
}

// Notice carries a structured, localized dynamic hint on a successful response.
type Notice struct {
	Code    string         `json:"code"`
	Params  map[string]any `json:"params,omitempty"`
	Message string         `json:"message"`
}

// PageMeta describes either offset-based or cursor-based pagination state.
type PageMeta struct {
	Page       int    `json:"page,omitempty"`
	PageSize   int    `json:"pageSize,omitempty"`
	Total      int64  `json:"total,omitempty"`
	HasMore    bool   `json:"hasMore"`
	NextCursor string `json:"nextCursor,omitempty"`
}

// ErrorEnvelope is the uniform dual-track error wrapper across all endpoints.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody pairs a stable machine code + typed params with a localized message.
type ErrorBody struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Params    map[string]any `json:"params,omitempty"`
	Details   []FieldError   `json:"details,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

// FieldError describes one structured field-level validation failure.
type FieldError struct {
	Field   string         `json:"field"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
}

// ErrorSpec specifies a modern HTTP error response to emit through Responder.
type ErrorSpec struct {
	Status     int
	Code       string
	Message    string
	Locale     string
	Params     map[string]any
	Details    []FieldError
	RetryAfter int
}

// Localizer renders a leaf-owned semantic key into a localized UTF-8 message.
// Implemented by *contracts/expression.Catalog.
type Localizer interface {
	Render(accepted []string, code string, params map[string]any) (locale string, message string)
}

// Responder writes uniform modern HTTP envelopes and strictly decodes JSON bodies.
type Responder interface {
	OK(w http.ResponseWriter, r *http.Request, data any, meta ...*Meta)
	Created(w http.ResponseWriter, r *http.Request, data any, meta ...*Meta)
	NoContent(w http.ResponseWriter, r *http.Request)
	Error(w http.ResponseWriter, r *http.Request, spec ErrorSpec)
	Decode(w http.ResponseWriter, r *http.Request, dst any) bool
}

// WriteError renders code against the owning leaf's Localizer using the request's
// negotiated locales and emits a dual-track modern error envelope.
func WriteError(resp Responder, w http.ResponseWriter, r *http.Request, loc Localizer, status int, code string, params map[string]any, details ...FieldError) {
	locale, msg := DefaultLocale, code
	if loc != nil {
		locale, msg = loc.Render(AcceptedLocales(r.Context()), code, params)
	}
	resp.Error(w, r, ErrorSpec{
		Status:  status,
		Code:    code,
		Message: msg,
		Locale:  locale,
		Params:  params,
		Details: details,
	})
}

// WriteRetryAfterError emits an error envelope (e.g. 429) with a Retry-After header in seconds.
func WriteRetryAfterError(resp Responder, w http.ResponseWriter, r *http.Request, loc Localizer, status int, retryAfterSeconds int, code string, params map[string]any) {
	locale, msg := DefaultLocale, code
	if loc != nil {
		locale, msg = loc.Render(AcceptedLocales(r.Context()), code, params)
	}
	resp.Error(w, r, ErrorSpec{
		Status:     status,
		Code:       code,
		Message:    msg,
		Locale:     locale,
		Params:     params,
		RetryAfter: retryAfterSeconds,
	})
}

// MakeNotice constructs a localized Notice for Meta.Notice on a success response.
func MakeNotice(r *http.Request, loc Localizer, code string, params map[string]any) (*Notice, string) {
	locale, msg := DefaultLocale, code
	if loc != nil {
		locale, msg = loc.Render(AcceptedLocales(r.Context()), code, params)
	}
	return &Notice{Code: code, Params: params, Message: msg}, locale
}

// Optional represents a tri-state JSON field for PATCH semantics:
// absent (Set=false), explicit null (Set=true, Null=true), or value (Set=true, Null=false).
type Optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		o.Null = true
		var zero T
		o.Value = zero
		return nil
	}
	o.Null = false
	return json.Unmarshal(trimmed, &o.Value)
}

// OffsetPage holds validated offset pagination & sort parameters.
type OffsetPage struct {
	Page      int
	PageSize  int
	SortBy    string
	SortOrder string // "asc" or "desc"
}

// Skip returns the zero-based offset for database queries.
func (p OffsetPage) Skip() int64 {
	return int64(p.Page-1) * int64(p.PageSize)
}

// SortDirection returns 1 for asc and -1 for desc.
func (p OffsetPage) SortDirection() int {
	if p.SortOrder == "asc" {
		return 1
	}
	return -1
}

// DefaultMaxOffsetWindow bounds page * pageSize to prevent unbounded deep-skip scans.
const DefaultMaxOffsetWindow = 10000

// ParseOffsetPage strictly validates page, pageSize, sortBy, and sortOrder query parameters.
// Validation issues are returned as structured FieldErrors (using validation.* codes).
func ParseOffsetPage(q url.Values, defaultSize, maxSize int, allowedSort []string, defaultSort, defaultOrder string) (OffsetPage, []FieldError) {
	if defaultSize <= 0 {
		defaultSize = 20
	}
	if maxSize <= 0 {
		maxSize = 100
	}
	if defaultOrder != "asc" && defaultOrder != "desc" {
		defaultOrder = "desc"
	}
	p := OffsetPage{
		Page:      1,
		PageSize:  defaultSize,
		SortBy:    defaultSort,
		SortOrder: defaultOrder,
	}
	var errs []FieldError
	pageInvalid := false
	sizeInvalid := false
	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			pageInvalid = true
			errs = append(errs, FieldError{Field: "page", Code: "validation.invalid_integer", Message: "page must be an integer"})
		} else if n < 1 {
			pageInvalid = true
			errs = append(errs, FieldError{Field: "page", Code: "validation.out_of_range", Params: map[string]any{"min": 1}, Message: "page must be at least 1"})
		} else {
			p.Page = n
		}
	}
	if raw := strings.TrimSpace(q.Get("pageSize")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			sizeInvalid = true
			errs = append(errs, FieldError{Field: "pageSize", Code: "validation.invalid_integer", Message: "pageSize must be an integer"})
		} else if n < 1 || n > maxSize {
			sizeInvalid = true
			errs = append(errs, FieldError{Field: "pageSize", Code: "validation.out_of_range", Params: map[string]any{"min": 1, "max": maxSize}, Message: "pageSize is out of range"})
		} else {
			p.PageSize = n
		}
	}
	if !pageInvalid && !sizeInvalid && p.PageSize > 0 {
		maxPage := DefaultMaxOffsetWindow / p.PageSize
		if maxPage < 1 {
			maxPage = 1
		}
		if p.Page > maxPage {
			errs = append(errs, FieldError{
				Field:   "page",
				Code:    "validation.out_of_range",
				Params:  map[string]any{"min": 1, "max": maxPage},
				Message: "page exceeds maximum offset window",
			})
		}
	}
	if raw := strings.TrimSpace(q.Get("sortBy")); raw != "" {
		if len(allowedSort) == 0 || !slices.Contains(allowedSort, raw) {
			errs = append(errs, FieldError{Field: "sortBy", Code: "validation.invalid_enum", Params: map[string]any{"allowed": allowedSort}, Message: "unsupported sortBy value"})
		} else {
			p.SortBy = raw
		}
	}
	if raw := strings.TrimSpace(q.Get("sortOrder")); raw != "" {
		lower := strings.ToLower(raw)
		if lower != "asc" && lower != "desc" {
			errs = append(errs, FieldError{Field: "sortOrder", Code: "validation.invalid_enum", Params: map[string]any{"allowed": []string{"asc", "desc"}}, Message: "sortOrder must be asc or desc"})
		} else {
			p.SortOrder = lower
		}
	}
	return p, errs
}

// ErrInvalidCursor indicates a malformed opaque cursor token.
var ErrInvalidCursor = errors.New("transport: invalid cursor")

// EncodeCursor serializes a compact pagination cursor as unpadded base64url JSON.
func EncodeCursor(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// DecodeCursor decodes an opaque base64url JSON cursor strictly into dst.
func DecodeCursor(token string, dst any) error {
	if token == "" || len(token) > 512 {
		return ErrInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) == 0 {
		return ErrInvalidCursor
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return ErrInvalidCursor
	}
	if dec.More() {
		return ErrInvalidCursor
	}
	return nil
}

// CursorPage holds validated cursor pagination parameters.
type CursorPage struct {
	Cursor string
	Limit  int
}

// ParseCursorPage strictly validates cursor and limit query parameters.
func ParseCursorPage(q url.Values, defaultLimit, maxLimit int) (CursorPage, []FieldError) {
	if defaultLimit <= 0 {
		defaultLimit = 20
	}
	if maxLimit <= 0 {
		maxLimit = 100
	}
	p := CursorPage{
		Cursor: strings.TrimSpace(q.Get("cursor")),
		Limit:  defaultLimit,
	}
	var errs []FieldError
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			errs = append(errs, FieldError{Field: "limit", Code: "validation.invalid_integer", Message: "limit must be an integer"})
		} else if n < 1 || n > maxLimit {
			errs = append(errs, FieldError{Field: "limit", Code: "validation.out_of_range", Params: map[string]any{"min": 1, "max": maxLimit}, Message: "limit is out of range"})
		} else {
			p.Limit = n
		}
	}
	return p, errs
}

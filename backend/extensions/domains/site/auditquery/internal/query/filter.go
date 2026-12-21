// Package query implements vendor-neutral audit log filter normalization,
// time-window validation, paginated compliance export collection, RFC 4180 CSV
// encoding with spreadsheet formula neutralization, and SHA-256 digest calculation.
package query

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
)

const (
	FormatNDJSON = "ndjson"
	FormatJSON   = "json"
	FormatCSV    = "csv"

	maxFilterLength = 160
	maxReasonRunes  = 500
	defaultPageSize = 50
)

var (
	ErrStoreUnavailable  = errors.New("auditquery: audit reader unavailable")
	ErrInvalidFilter     = errors.New("auditquery: invalid filter")
	ErrInvalidActor      = errors.New("auditquery: invalid actor filter")
	ErrInvalidOutcome    = errors.New("auditquery: invalid outcome filter")
	ErrInvalidTimeRange  = errors.New("auditquery: invalid time range")
	ErrWindowTooLarge    = errors.New("auditquery: requested time window exceeds maximum")
	ErrInvalidPagination = errors.New("auditquery: invalid pagination")
	ErrUnsupportedFormat = errors.New("auditquery: unsupported export format")
)

// FilterInput carries raw filter values before validation and normalization.
type FilterInput struct {
	Action        string
	ActionPrefix  string
	Category      string
	Actor         string
	Object        string
	Outcome       string
	ClientIP      string
	CorrelationID string
	SessionID     string
	FromRaw       string
	ToRaw         string
}

// ExportInput specifies parameters for a compliance export job.
type ExportInput struct {
	Filter     FilterInput
	Format     string
	MaxRecords int
	Reason     string
}

// ExportOutput holds the formatted compliance export payload and integrity metadata.
type ExportOutput struct {
	Format      string
	ContentType string
	Extension   string
	Payload     []byte
	Count       int
	SHA256Hex   string
}

// NormalizeFilter validates and translates raw filter parameters into a typed audit.QueryFilter.
func NormalizeFilter(in FilterInput, cfg policy.Config, now time.Time) (audit.QueryFilter, error) {
	action := strings.TrimSpace(in.Action)
	if len(action) > maxFilterLength {
		return audit.QueryFilter{}, ErrInvalidFilter
	}
	actionPrefix := strings.TrimSpace(in.ActionPrefix)
	if len(actionPrefix) > maxFilterLength {
		return audit.QueryFilter{}, ErrInvalidFilter
	}
	category := strings.ToLower(strings.TrimSpace(in.Category))
	if len(category) > 32 {
		return audit.QueryFilter{}, ErrInvalidFilter
	}
	clientIP := strings.TrimSpace(in.ClientIP)
	if len(clientIP) > 64 {
		return audit.QueryFilter{}, ErrInvalidFilter
	}
	corrID := strings.TrimSpace(in.CorrelationID)
	if len(corrID) > 64 {
		return audit.QueryFilter{}, ErrInvalidFilter
	}
	sessionID := strings.TrimSpace(in.SessionID)
	if len(sessionID) > 64 {
		return audit.QueryFilter{}, ErrInvalidFilter
	}

	actor, err := ResolveReference(in.Actor)
	if err != nil {
		return audit.QueryFilter{}, ErrInvalidActor
	}

	object, err := ResolveReference(in.Object)
	if err != nil {
		return audit.QueryFilter{}, ErrInvalidFilter
	}

	outcome, err := NormalizeOutcome(in.Outcome)
	if err != nil {
		return audit.QueryFilter{}, err
	}

	from, to, err := ResolveTimeWindow(in.FromRaw, in.ToRaw, cfg, now)
	if err != nil {
		return audit.QueryFilter{}, err
	}

	return audit.QueryFilter{
		Action:        action,
		ActionPrefix:  actionPrefix,
		Category:      category,
		Actor:         actor,
		Object:        object,
		Outcome:       outcome,
		ClientIP:      clientIP,
		CorrelationID: corrID,
		SessionID:     sessionID,
		From:          &from,
		To:            &to,
	}, nil
}

// ResolveReference normalizes an actor or object reference filter.
//
// Supported forms:
//   - Empty string -> "" (no filter)
//   - Already-hashed stored reference (<kind>:<64 lowercase hex>) -> returned verbatim
//   - Raw "uid:<non-negative int64>" helper -> hashed via audit.UID(n)
//   - Raw "uuid:<id>" helper -> hashed via audit.UUID(id)
//   - Any other exact stored reference value (up to 160 chars) -> returned verbatim
func ResolveReference(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > maxFilterLength {
		return "", ErrInvalidActor
	}
	if IsHashedReference(trimmed) {
		return trimmed, nil
	}
	if suffix, ok := strings.CutPrefix(trimmed, "uid:"); ok {
		suffix = strings.TrimSpace(suffix)
		if suffix == "" {
			return "", ErrInvalidActor
		}
		uid, err := strconv.ParseInt(suffix, 10, 64)
		if err != nil || uid < 0 {
			return "", ErrInvalidActor
		}
		return audit.UID(uid).String(), nil
	}
	if suffix, ok := strings.CutPrefix(trimmed, "uuid:"); ok {
		suffix = strings.TrimSpace(suffix)
		if suffix == "" {
			return "", ErrInvalidActor
		}
		return audit.UUID(suffix).String(), nil
	}
	if kind, suffix, ok := strings.Cut(trimmed, ":"); ok {
		suffix = strings.TrimSpace(suffix)
		if suffix != "" {
			if hashed, matched := hashNamedReference(kind, suffix); matched {
				return hashed, nil
			}
		}
	}
	return trimmed, nil
}

func hashNamedReference(kind, suffix string) (string, bool) {
	switch kind {
	case "space":
		return audit.Ref("space", suffix).String(), true
	case "team":
		return audit.Ref("team", suffix).String(), true
	case "node":
		return audit.Ref("node", suffix).String(), true
	case "sync_client":
		return audit.Ref("sync_client", suffix).String(), true
	case "account":
		return audit.Ref("account", suffix).String(), true
	case "pat":
		return audit.Ref("pat", suffix).String(), true
	case "preset":
		return audit.Ref("preset", suffix).String(), true
	case "role":
		return audit.Ref("role", suffix).String(), true
	case "permission":
		return audit.Ref("permission", suffix).String(), true
	case "webhook":
		return audit.Ref("webhook", suffix).String(), true
	case "invitation":
		return audit.Ref("invitation", suffix).String(), true
	case "approval":
		return audit.Ref("approval", suffix).String(), true
	case "lock":
		return audit.Ref("lock", suffix).String(), true
	case "session":
		return audit.Ref("session", suffix).String(), true
	case "user":
		return audit.Ref("user", suffix).String(), true
	case "export":
		return audit.Ref("export", suffix).String(), true
	case "secret":
		return audit.Ref("secret", suffix).String(), true
	case "storage":
		return audit.Ref("storage", suffix).String(), true
	case "runtimeconfig":
		return audit.Ref("runtimeconfig", suffix).String(), true
	case "featureflag":
		return audit.Ref("featureflag", suffix).String(), true
	case "systemupdate":
		return audit.Ref("systemupdate", suffix).String(), true
	case "maintenance":
		return audit.Ref("maintenance", suffix).String(), true
	case "job":
		return audit.Ref("job", suffix).String(), true
	case "legal_hold":
		return audit.Ref("legal_hold", suffix).String(), true
	case "worm":
		return audit.Ref("worm", suffix).String(), true
	case "siem_sink":
		return audit.Ref("siem_sink", suffix).String(), true
	case "audit_chain":
		return audit.Ref("audit_chain", suffix).String(), true
	default:
		return "", false
	}
}

// IsHashedReference reports whether value matches a stored audit.Ref format "<kind>:<64-lower-hex>".
func IsHashedReference(value string) bool {
	kind, digest, ok := strings.Cut(value, ":")
	if !ok || !validRefKind(kind) || len(digest) != 64 {
		return false
	}
	for i := range len(digest) {
		c := digest[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validRefKind(s string) bool {
	if len(s) == 0 || len(s) > 40 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// NormalizeOutcome validates an optional outcome string against contracts/infra/audit.Outcome values.
func NormalizeOutcome(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "", nil
	}
	switch audit.Outcome(v) {
	case audit.Allowed, audit.Succeeded, audit.Denied, audit.Failed, audit.Unchanged, audit.Unconfirmed:
		return v, nil
	default:
		return "", ErrInvalidOutcome
	}
}

// ParseTimestamp accepts RFC3339 (including fractional seconds) or positive Unix milliseconds.
func ParseTimestamp(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, ErrInvalidTimeRange
	}
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC(), nil
	}
	if millis, err := strconv.ParseInt(trimmed, 10, 64); err == nil && millis >= 0 {
		return time.UnixMilli(millis).UTC(), nil
	}
	return time.Time{}, ErrInvalidTimeRange
}

// ResolveTimeWindow parses optional from/to strings, applies defaultWindowDays when omitted,
// and verifies from <= to and window <= maxWindowDays.
func ResolveTimeWindow(fromRaw, toRaw string, cfg policy.Config, now time.Time) (time.Time, time.Time, error) {
	nowUTC := now.UTC()
	defaultDur := time.Duration(cfg.DefaultWindowDays) * 24 * time.Hour
	maxDur := time.Duration(cfg.MaxWindowDays) * 24 * time.Hour

	hasFrom := strings.TrimSpace(fromRaw) != ""
	hasTo := strings.TrimSpace(toRaw) != ""

	var (
		from time.Time
		to   time.Time
		err  error
	)
	if hasFrom {
		from, err = ParseTimestamp(fromRaw)
		if err != nil {
			return time.Time{}, time.Time{}, ErrInvalidTimeRange
		}
	}
	if hasTo {
		to, err = ParseTimestamp(toRaw)
		if err != nil {
			return time.Time{}, time.Time{}, ErrInvalidTimeRange
		}
	}

	switch {
	case !hasFrom && !hasTo:
		to = nowUTC
		from = to.Add(-defaultDur)
	case hasFrom && !hasTo:
		to = nowUTC
	case !hasFrom && hasTo:
		from = to.Add(-defaultDur)
	}

	if from.After(to) {
		return time.Time{}, time.Time{}, ErrInvalidTimeRange
	}
	if to.Sub(from) > maxDur {
		return time.Time{}, time.Time{}, ErrWindowTooLarge
	}
	return from, to, nil
}

// ParsePagination validates page and pageSize query strings, clamping pageSize <= cfg.MaxPageSize.
func ParsePagination(pageRaw, pageSizeRaw string, cfg policy.Config) (int, int, error) {
	page := 1
	if trimmed := strings.TrimSpace(pageRaw); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 {
			return 0, 0, ErrInvalidPagination
		}
		page = n
	}

	pageSize := min(defaultPageSize, cfg.MaxPageSize)
	if pageSize < 1 {
		pageSize = 1
	}
	if trimmed := strings.TrimSpace(pageSizeRaw); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 {
			return 0, 0, ErrInvalidPagination
		}
		if n > cfg.MaxPageSize {
			n = cfg.MaxPageSize
		}
		pageSize = n
	}
	return page, pageSize, nil
}

// NormalizeExportFormat validates and canonicalizes export format ("ndjson", "json", or "csv").
func NormalizeExportFormat(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return FormatNDJSON, nil
	}
	switch v {
	case FormatNDJSON, FormatJSON, FormatCSV:
		return v, nil
	default:
		return "", ErrUnsupportedFormat
	}
}

// ValidateReason bounds optional export reason text.
func ValidateReason(reason string) (string, error) {
	trimmed := strings.TrimSpace(reason)
	if len([]rune(trimmed)) > maxReasonRunes {
		return "", ErrInvalidFilter
	}
	return trimmed, nil
}

// NeutralizeCSVCell guards spreadsheet applications against CSV formula injection (DDE/macros)
// by prefixing a single quote when a cell starts with '=', '+', '-', '@', tab, or carriage return
// (including when preceded by leading ASCII whitespace).
func NeutralizeCSVCell(cell string) string {
	if cell == "" {
		return ""
	}
	if isFormulaTrigger(cell[0]) {
		return "'" + cell
	}
	trimmedLeft := strings.TrimLeftFunc(cell, unicode.IsSpace)
	if trimmedLeft != "" && isFormulaTrigger(trimmedLeft[0]) {
		return "'" + cell
	}
	return cell
}

func isFormulaTrigger(b byte) bool {
	switch b {
	case '=', '+', '-', '@', '\t', '\r':
		return true
	default:
		return false
	}
}

// EncodeCSV formats immutable audit facts as RFC 4180 CSV (CRLF endings) with formula neutralization.
func EncodeCSV(facts []audit.Fact) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write([]string{
		"id",
		"correlationId",
		"action",
		"actor",
		"object",
		"outcome",
		"occurredAt",
		"chainSeq",
		"prevHash",
		"entryHash",
		"category",
		"actorDisplay",
		"objectDisplay",
		"clientIp",
		"summary",
	}); err != nil {
		return nil, err
	}
	for _, f := range facts {
		occurred := ""
		if !f.OccurredAt.IsZero() {
			occurred = f.OccurredAt.UTC().Format(time.RFC3339Nano)
		}
		seqStr := ""
		if f.ChainSeq > 0 {
			seqStr = strconv.FormatInt(f.ChainSeq, 10)
		}
		row := []string{
			NeutralizeCSVCell(f.ID),
			NeutralizeCSVCell(f.CorrelationID),
			NeutralizeCSVCell(f.Action),
			NeutralizeCSVCell(f.Actor),
			NeutralizeCSVCell(f.Object),
			NeutralizeCSVCell(f.Outcome),
			NeutralizeCSVCell(occurred),
			seqStr,
			NeutralizeCSVCell(f.PrevHash),
			NeutralizeCSVCell(f.EntryHash),
			NeutralizeCSVCell(f.Category),
			NeutralizeCSVCell(f.ActorDisplay),
			NeutralizeCSVCell(f.ObjectDisplay),
			NeutralizeCSVCell(f.ClientIP),
			NeutralizeCSVCell(f.Summary),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CollectExport iterates paginated audit.Reader.Query calls up to maxRecords, encodes
// facts using the selected format (using encodeNDJSONLine for NDJSON), and computes
// the SHA-256 integrity digest of the exported byte stream.
func CollectExport(
	ctx context.Context,
	reader audit.Reader,
	in ExportInput,
	cfg policy.Config,
	now time.Time,
	encodeNDJSONLine func(audit.Fact) ([]byte, error),
) (ExportOutput, error) {
	if reader == nil {
		return ExportOutput{}, ErrStoreUnavailable
	}
	format, err := NormalizeExportFormat(in.Format)
	if err != nil {
		return ExportOutput{}, err
	}
	if in.MaxRecords < 0 {
		return ExportOutput{}, ErrInvalidFilter
	}
	if _, err := ValidateReason(in.Reason); err != nil {
		return ExportOutput{}, err
	}
	filter, err := NormalizeFilter(in.Filter, cfg, now)
	if err != nil {
		return ExportOutput{}, err
	}

	limit := cfg.MaxExportRecords
	if in.MaxRecords > 0 && in.MaxRecords < limit {
		limit = in.MaxRecords
	}

	batchSize := cfg.MaxPageSize
	if batchSize <= 0 {
		batchSize = defaultPageSize
	}

	collected := make([]audit.Fact, 0, min(limit, batchSize))
	page := 1
	for len(collected) < limit {
		if err := ctx.Err(); err != nil {
			return ExportOutput{}, err
		}
		reqSize := batchSize
		if remaining := limit - len(collected); remaining < reqSize {
			reqSize = remaining
		}
		pageFilter := filter
		pageFilter.Page = page
		pageFilter.PageSize = reqSize

		res, err := reader.Query(ctx, pageFilter)
		if err != nil {
			if errors.Is(err, audit.ErrDisabled) {
				return ExportOutput{}, ErrStoreUnavailable
			}
			return ExportOutput{}, err
		}
		if len(res.Items) == 0 {
			break
		}
		remaining := limit - len(collected)
		if len(res.Items) > remaining {
			collected = append(collected, res.Items[:remaining]...)
			break
		}
		collected = append(collected, res.Items...)
		if int64(page*reqSize) >= res.Total || len(res.Items) < reqSize {
			break
		}
		page++
	}

	var (
		payload     []byte
		contentType string
		ext         string
	)
	switch format {
	case FormatCSV:
		payload, err = EncodeCSV(collected)
		if err != nil {
			return ExportOutput{}, err
		}
		contentType = "text/csv; charset=utf-8"
		ext = "csv"
	case FormatJSON:
		if encodeNDJSONLine == nil {
			return ExportOutput{}, ErrUnsupportedFormat
		}
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, fact := range collected {
			if i > 0 {
				buf.WriteByte(',')
			}
			line, encErr := encodeNDJSONLine(fact)
			if encErr != nil {
				return ExportOutput{}, encErr
			}
			buf.Write(line)
		}
		buf.WriteByte(']')
		payload = buf.Bytes()
		contentType = "application/json; charset=utf-8"
		ext = "json"
	case FormatNDJSON:
		if encodeNDJSONLine == nil {
			return ExportOutput{}, ErrUnsupportedFormat
		}
		var buf bytes.Buffer
		for _, fact := range collected {
			line, encErr := encodeNDJSONLine(fact)
			if encErr != nil {
				return ExportOutput{}, encErr
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		payload = buf.Bytes()
		contentType = "application/x-ndjson; charset=utf-8"
		ext = "ndjson"
	}

	sum := sha256.Sum256(payload)
	return ExportOutput{
		Format:      format,
		ContentType: contentType,
		Extension:   ext,
		Payload:     payload,
		Count:       len(collected),
		SHA256Hex:   hex.EncodeToString(sum[:]),
	}, nil
}

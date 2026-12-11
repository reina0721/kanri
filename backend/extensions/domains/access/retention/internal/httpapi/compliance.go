package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
)

const exportDigestPrefixLen = 16

// flexibleTimestamp accepts RFC3339 strings, stringified Unix milliseconds, or JSON integer Unix milliseconds.
type flexibleTimestamp string

func (f *flexibleTimestamp) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexibleTimestamp(strings.TrimSpace(s))
		return nil
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return err
	}
	*f = flexibleTimestamp(strconv.FormatInt(n, 10))
	return nil
}

func parseFlexibleTimestamp(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 0 {
			return 0, api.ErrInvalidInput
		}
		return n, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().UnixMilli(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().UnixMilli(), nil
	}
	return 0, api.ErrInvalidInput
}

type complianceExportRequest struct {
	Format   string            `json:"format"`
	SpaceID  string            `json:"spaceId"`
	Sections []string          `json:"sections"`
	Since    flexibleTimestamp `json:"since"`
	Until    flexibleTimestamp `json:"until"`
}

type complianceExportDocument struct {
	GeneratedAt string                       `json:"generatedAt"`
	SpaceID     string                       `json:"spaceId,omitempty"`
	Since       string                       `json:"since,omitempty"`
	Until       string                       `json:"until,omitempty"`
	RowCount    int                          `json:"rowCount"`
	Summary     map[string]any               `json:"summary"`
	Sections    []compliance.SectionSnapshot `json:"sections"`
}

func (h Handlers) collectComplianceSections(
	ctx context.Context,
	filter compliance.Filter,
	wantedSections map[string]struct{},
) ([]compliance.SectionSnapshot, map[string]any, int, error) {
	want := func(section string) bool {
		if len(wantedSections) == 0 {
			return true
		}
		_, ok := wantedSections[strings.ToLower(strings.TrimSpace(section))]
		return ok
	}

	sections := make([]compliance.SectionSnapshot, 0, 4)
	if want("retention") {
		snap, err := h.Store.ComplianceSnapshot(ctx, filter)
		if err != nil {
			return nil, nil, 0, err
		}
		if snap.Section == "" {
			snap.Section = "retention"
		}
		if snap.Rows == nil {
			snap.Rows = []compliance.ReviewRow{}
		}
		if snap.Summary == nil {
			snap.Summary = map[string]any{}
		}
		sections = append(sections, snap)
	}

	if h.Contributors != nil {
		for _, contrib := range h.Contributors.List() {
			if !want(contrib.Section) {
				continue
			}
			snap, err := contrib.Collect(ctx, filter)
			if err != nil {
				return nil, nil, 0, err
			}
			if snap.Section == "" {
				snap.Section = contrib.Section
			}
			if snap.Rows == nil {
				snap.Rows = []compliance.ReviewRow{}
			}
			if snap.Summary == nil {
				snap.Summary = map[string]any{}
			}
			sections = append(sections, snap)
		}
	}

	slices.SortFunc(sections, func(a, b compliance.SectionSnapshot) int {
		return cmp.Compare(a.Section, b.Section)
	})

	summary := make(map[string]any)
	totalRows := 0
	for _, sec := range sections {
		totalRows += len(sec.Rows)
		for k, v := range sec.Summary {
			summary[k] = v
		}
	}
	summary["sectionCount"] = len(sections)
	summary["totalRows"] = totalRows
	return sections, summary, totalRows, nil
}

func (h Handlers) getCompliancePosture(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	filter := compliance.Filter{
		SpaceID: strings.TrimSpace(r.URL.Query().Get("spaceId")),
	}
	sections, summary, _, err := h.collectComplianceSections(r.Context(), filter, nil)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	now := clock.Now(h.Clock).UTC()
	h.Responder.OK(w, r, map[string]any{
		"generatedAt": now.Format(time.RFC3339),
		"sections":    sections,
		"summary":     summary,
	})
}

func (h Handlers) exportComplianceReport(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req complianceExportRequest
	if r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	sinceMs, err := parseFlexibleTimestamp(string(req.Since))
	if err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	untilMs, err := parseFlexibleTimestamp(string(req.Until))
	if err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	if sinceMs > 0 && untilMs > 0 && sinceMs > untilMs {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}

	var wanted map[string]struct{}
	if len(req.Sections) > 0 {
		wanted = make(map[string]struct{}, len(req.Sections))
		for _, s := range req.Sections {
			clean := strings.ToLower(strings.TrimSpace(s))
			if clean != "" {
				wanted[clean] = struct{}{}
			}
		}
	}

	filter := compliance.Filter{
		SpaceID:        strings.TrimSpace(req.SpaceID),
		SinceUnixMilli: sinceMs,
		UntilUnixMilli: untilMs,
	}
	sections, summary, rowCount, err := h.collectComplianceSections(r.Context(), filter, wanted)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}

	now := clock.Now(h.Clock).UTC()
	var (
		payload     []byte
		contentType string
		ext         string
	)
	switch format {
	case "json":
		doc := complianceExportDocument{
			GeneratedAt: now.Format(time.RFC3339),
			SpaceID:     filter.SpaceID,
			Since:       fmtTime(sinceMs),
			Until:       fmtTime(untilMs),
			RowCount:    rowCount,
			Summary:     summary,
			Sections:    sections,
		}
		payload, err = json.Marshal(doc)
		if err != nil {
			h.writeErr(w, r, err)
			return
		}
		contentType = "application/json; charset=utf-8"
		ext = "json"
	case "csv":
		payload, err = encodeComplianceCSV(sections)
		if err != nil {
			h.writeErr(w, r, err)
			return
		}
		contentType = "text/csv; charset=utf-8"
		ext = "csv"
	}

	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])
	digestPrefix := shaHex
	if len(digestPrefix) > exportDigestPrefixLen {
		digestPrefix = digestPrefix[:exportDigestPrefixLen]
	}

	// Self-audit emission is owned by the recorder; export payload is already assembled and hashed.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actComplianceExport,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("compliance_export", digestPrefix),
		Outcome: audit.Succeeded,
	})

	filename := fmt.Sprintf("kanri-compliance-review-%s.%s", now.Format("20060102T150405Z"), ext)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Export-SHA256", shaHex)
	w.Header().Set("X-Export-Count", strconv.Itoa(rowCount))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	transport.ReportResult(r.Context(), transport.Succeeded)
	w.WriteHeader(http.StatusOK)
	// Response status and compliance headers are committed; client disconnect write error cannot change status.
	_, _ = w.Write(payload)
}

func neutralizeCSVCell(cell string) string {
	trimmedLeft := strings.TrimLeftFunc(cell, unicode.IsSpace)
	if trimmedLeft != "" {
		switch trimmedLeft[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + cell
		}
	}
	return cell
}

func formatMetadataCell(meta map[string]string) string {
	if len(meta) == 0 {
		return ""
	}
	keys := slices.Sorted(maps.Keys(meta))
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+meta[k])
	}
	return strings.Join(parts, ";")
}

func encodeComplianceCSV(sections []compliance.SectionSnapshot) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write([]string{
		"section",
		"category",
		"resourceType",
		"resourceId",
		"resourceName",
		"spaceId",
		"spaceName",
		"subject",
		"status",
		"detail",
		"expiresAt",
		"updatedAt",
		"metadata",
	}); err != nil {
		return nil, err
	}
	for _, sec := range sections {
		for _, row := range sec.Rows {
			secName := row.Section
			if secName == "" {
				secName = sec.Section
			}
			record := []string{
				neutralizeCSVCell(secName),
				neutralizeCSVCell(row.Category),
				neutralizeCSVCell(row.ResourceType),
				neutralizeCSVCell(row.ResourceID),
				neutralizeCSVCell(row.ResourceName),
				neutralizeCSVCell(row.SpaceID),
				neutralizeCSVCell(row.SpaceName),
				neutralizeCSVCell(row.Subject),
				neutralizeCSVCell(row.Status),
				neutralizeCSVCell(row.Detail),
				neutralizeCSVCell(fmtTime(row.ExpiresAt)),
				neutralizeCSVCell(fmtTime(row.UpdatedAt)),
				neutralizeCSVCell(formatMetadataCell(row.Metadata)),
			}
			if err := w.Write(record); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

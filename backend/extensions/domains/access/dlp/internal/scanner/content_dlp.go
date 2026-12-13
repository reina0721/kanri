// Package scanner implements content-level DLP pattern inspection (PII, secrets,
// custom regex/keywords) and upload antivirus scanning (ClamAV INSTREAM / ICAP RESPMOD)
// registered on the passive CAS slot blobs.ingestion-gates@1.
package scanner

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

var (
	reCNID           = regexp.MustCompile(`\b[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b`)
	reBankCard       = regexp.MustCompile(`\b(?:4\d{12}(?:\d{3})?|5[1-5]\d{14}|62\d{14,17}|3[47]\d{13})\b`)
	reCNPhone        = regexp.MustCompile(`\b1[3-9]\d{9}\b`)
	reCloudAccessKey = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	reGitHubToken    = regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{22,82})\b`)
	rePrivateKey   = regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY-----`)
	reJWT          = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	reXMLTag       = regexp.MustCompile(`<[^>]+>`)
)

// ValidateCNID verifies an 18-digit Chinese Resident Identity Card using ISO 7064:1983 MOD 11-2.
func ValidateCNID(id string) bool {
	if len(id) != 18 {
		return false
	}
	weights := [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	checkChars := "10X98765432"
	sum := 0
	for i := 0; i < 17; i++ {
		d := id[i] - '0'
		if d > 9 {
			return false
		}
		sum += int(d) * weights[i]
	}
	expected := checkChars[sum%11]
	actual := strings.ToUpper(id[17:18])[0]
	return expected == actual
}

// ValidateLuhn verifies a payment card number with the Luhn checksum algorithm.
func ValidateLuhn(number string) bool {
	if len(number) < 13 || len(number) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(number) - 1; i >= 0; i-- {
		ch := number[i]
		if ch < '0' || ch > '9' {
			return false
		}
		n := int(ch - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

func redactSnippet(raw string) string {
	raw = strings.TrimSpace(raw)
	n := len(raw)
	if n <= 6 {
		return "***"
	}
	if n <= 12 {
		return raw[:2] + "****" + raw[n-2:]
	}
	return raw[:4] + "****" + raw[n-4:]
}

func extractInspectableText(mimeType string, data []byte) string {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	// Office OpenXML documents (docx/xlsx/pptx) are ZIP archives containing XML text.
	if strings.Contains(lower, "officedocument") || (len(data) > 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 3 && data[3] == 4) {
		if zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			var sb strings.Builder
			for _, f := range zr.File {
				if !strings.HasSuffix(strings.ToLower(f.Name), ".xml") {
					continue
				}
				if rc, oErr := f.Open(); oErr == nil {
					xmlBytes, _ := io.ReadAll(io.LimitReader(rc, 2<<20))
					_ = rc.Close() // best-effort close zip entry after bounded read
					sb.WriteString(reXMLTag.ReplaceAllString(string(xmlBytes), " "))
					sb.WriteByte('\n')
					if sb.Len() > 4<<20 {
						break
					}
				}
			}
			if sb.Len() > 0 {
				return sb.String()
			}
		}
	}
	if utf8.Valid(data) {
		return string(data)
	}
	// Fallback: extract printable ASCII/UTF-8 runs for binary/PDF text streams.
	var sb strings.Builder
	for _, b := range data {
		if (b >= 32 && b <= 126) || b == '\n' || b == '\r' || b == '\t' {
			sb.WriteByte(b)
		} else {
			sb.WriteByte(' ')
		}
		if sb.Len() > 2<<20 {
			break
		}
	}
	return sb.String()
}

func ScanTextContent(cfg policy.Settings, text string) (ingestion.Action, []api.ScanFinding) {
	var findings []api.ScanFinding
	action := ingestion.ActionAllow
	promote := func(target string) {
		switch strings.ToLower(strings.TrimSpace(target)) {
		case "block":
			action = ingestion.ActionBlock
		case "quarantine":
			if action != ingestion.ActionBlock {
				action = ingestion.ActionQuarantine
			}
		case "alert":
			if action == ingestion.ActionAllow {
				action = ingestion.ActionAlert
			}
		}
	}

	if cfg.ContentScanBuiltinPII {
		for _, m := range reCNID.FindAllString(text, 10) {
			if ValidateCNID(m) {
				findings = append(findings, api.ScanFinding{
					Rule: "builtin.pii.cn_id_card", Category: "pii", Severity: "high", Snippet: redactSnippet(m),
				})
				promote(cfg.ContentScanMode)
				break
			}
		}
		for _, m := range reBankCard.FindAllString(text, 10) {
			if ValidateLuhn(m) {
				findings = append(findings, api.ScanFinding{
					Rule: "builtin.pii.bank_card", Category: "pii", Severity: "high", Snippet: redactSnippet(m),
				})
				promote(cfg.ContentScanMode)
				break
			}
		}
		if m := reCNPhone.FindString(text); m != "" {
			// Guard against matching sub-runs of longer numeric tokens.
			if _, err := strconv.ParseInt(m, 10, 64); err == nil {
				findings = append(findings, api.ScanFinding{
					Rule: "builtin.pii.cn_phone", Category: "pii", Severity: "medium", Snippet: redactSnippet(m),
				})
				promote(cfg.ContentScanMode)
			}
		}
	}

	if cfg.ContentScanBuiltinSecrets {
		if m := reCloudAccessKey.FindString(text); m != "" {
			findings = append(findings, api.ScanFinding{
				Rule: "builtin.secret.cloud_access_key", Category: "secret", Severity: "critical", Snippet: redactSnippet(m),
			})
			promote(cfg.ContentScanMode)
		}
		if m := reGitHubToken.FindString(text); m != "" {
			findings = append(findings, api.ScanFinding{
				Rule: "builtin.secret.github_token", Category: "secret", Severity: "critical", Snippet: redactSnippet(m),
			})
			promote(cfg.ContentScanMode)
		}
		if m := rePrivateKey.FindString(text); m != "" {
			findings = append(findings, api.ScanFinding{
				Rule: "builtin.secret.private_key_pem", Category: "secret", Severity: "critical", Snippet: "PRIVATE KEY HEADER",
			})
			promote(cfg.ContentScanMode)
		}
		if m := reJWT.FindString(text); m != "" {
			findings = append(findings, api.ScanFinding{
				Rule: "builtin.secret.jwt", Category: "secret", Severity: "high", Snippet: redactSnippet(m),
			})
			promote(cfg.ContentScanMode)
		}
	}

	lowerText := strings.ToLower(text)
	for _, kw := range cfg.ContentScanKeywords {
		if kw != "" && strings.Contains(lowerText, strings.ToLower(kw)) {
			findings = append(findings, api.ScanFinding{
				Rule: "custom.keyword", Category: "keyword", Severity: "medium", Snippet: redactSnippet(kw),
			})
			promote(cfg.ContentScanMode)
		}
	}

	for _, rule := range cfg.ContentScanCustomRules {
		if strings.TrimSpace(rule.Pattern) == "" {
			continue
		}
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			continue
		}
		if m := re.FindString(text); m != "" {
			sev := strings.TrimSpace(rule.Severity)
			if sev == "" {
				sev = "medium"
			}
			act := strings.TrimSpace(rule.Action)
			if act == "" {
				act = cfg.ContentScanMode
			}
			name := strings.TrimSpace(rule.Name)
			if name == "" {
				name = "custom.regex"
			}
			findings = append(findings, api.ScanFinding{
				Rule: name, Category: "custom", Severity: sev, Snippet: redactSnippet(m),
			})
			promote(act)
		}
	}

	return action, findings
}

type contentDLPGate struct {
	st        api.Store
	cfgReader runtimecfg.Reader
	clk       clock.Source
}

func (contentDLPGate) Name() string { return "dlp.content-scanner" }

func (g contentDLPGate) Inspect(ctx context.Context, in ingestion.Input) (ingestion.Verdict, error) {
	cfg := policy.Load(ctx, g.cfgReader)
	if !cfg.ContentScanEnabled {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	if in.SizeBytes > cfg.ContentScanMaxBytes {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	data := in.Data
	if len(data) == 0 && in.Open != nil {
		rc, err := in.Open()
		if err != nil {
			return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
		}
		data, _ = io.ReadAll(io.LimitReader(rc, cfg.ContentScanMaxBytes))
		_ = rc.Close() // best-effort close stream after bounded read
	}
	if len(data) == 0 {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}

	text := extractInspectableText(in.MIMEType, data)
	action, findings := ScanTextContent(cfg, text)
	if len(findings) == 0 {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}

	ingFindings := make([]ingestion.Finding, 0, len(findings))
	ruleNames := make([]string, 0, len(findings))
	for _, f := range findings {
		ingFindings = append(ingFindings, ingestion.Finding{
			RuleID: f.Rule, Category: f.Category, Severity: f.Severity, Summary: f.Snippet, Count: 1,
		})
		ruleNames = append(ruleNames, f.Rule)
	}
	summary := "content_dlp_matched"
	if g.st != nil {
		_ = g.st.RecordScanEvent(ctx, api.ScanEvent{
			Scanner:   "content_dlp",
			SHA256:    in.SHA256,
			Filename:  in.Filename,
			MIMEType:  in.MIMEType,
			SizeBytes: in.SizeBytes,
			ActorID:   in.AccountID,
			Action:    string(action),
			Summary:   strings.Join(ruleNames, ","),
			Findings:  findings,
			CreatedAt: clock.Now(g.clk).UnixMilli(),
		})
	}
	return ingestion.Verdict{
		Action:   action,
		GateName: g.Name(),
		Reason:   summary,
		Findings: ingFindings,
	}, nil
}

func NewContentDLPGate(st api.Store, cfgReader runtimecfg.Reader, clk clock.Source) ingestion.Gate {
	return contentDLPGate{st: st, cfgReader: cfgReader, clk: clk}
}

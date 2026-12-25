// Package templates renders XSS-safe branded HTML and plain-text notification
// emails, digest summaries, deep links, and localized IM action copy across all 5 locales.
package templates

import (
	"bytes"
	htmltmpl "html/template"
	"net/url"
	"strings"
	"sync"
	texttmpl "text/template"
	"time"

	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/locales"
)

// NotificationData supplies fields for rendering a single notification email.
type NotificationData struct {
	Kind       string
	Title      string
	Body       string
	SpaceID    string
	NodeID     string
	ResourceID string
	CreatedAt  time.Time
}

// DigestItemData supplies one notification entry inside a digest summary email.
type DigestItemData struct {
	Kind       string
	Title      string
	Body       string
	SpaceID    string
	NodeID     string
	ResourceID string
	CreatedAt  time.Time
}

// RenderedEmail contains the localized subject, plain-text body, and HTML body.
type RenderedEmail struct {
	Locale  string
	Subject string
	Text    string
	HTML    string
}

type compiledTemplates struct {
	singleHTML *htmltmpl.Template
	singleText *texttmpl.Template
	digestHTML *htmltmpl.Template
	digestText *texttmpl.Template
}

var loadTemplates = sync.OnceValues(func() (*compiledTemplates, error) {
	sHTML, err := htmltmpl.New("single.html").Parse(singleEmailHTML)
	if err != nil {
		return nil, err
	}
	sText, err := texttmpl.New("single.txt").Parse(singleEmailText)
	if err != nil {
		return nil, err
	}
	dHTML, err := htmltmpl.New("digest.html").Parse(digestEmailHTML)
	if err != nil {
		return nil, err
	}
	dText, err := texttmpl.New("digest.txt").Parse(digestEmailText)
	if err != nil {
		return nil, err
	}
	return &compiledTemplates{
		singleHTML: sHTML,
		singleText: sText,
		digestHTML: dHTML,
		digestText: dText,
	}, nil
})

// BuildDeepLink constructs an absolute http(s) deep link to the relevant space/node/resource.
// Returns empty string if publicBaseURL is empty or uses a non-http(s) scheme.
func BuildDeepLink(publicBaseURL, spaceID, nodeID, kind, resourceID string) string {
	base := safeHTTPURL(strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"))
	if base == "" {
		return ""
	}
	rel := buildRelativePath(spaceID, nodeID, kind, resourceID)
	if rel == "" {
		return base
	}
	return base + rel
}

// BuildPushURL constructs a push notification target URL, falling back to a relative path
// when publicBaseURL is not configured.
func BuildPushURL(publicBaseURL, spaceID, nodeID, kind, resourceID string) string {
	if abs := BuildDeepLink(publicBaseURL, spaceID, nodeID, kind, resourceID); abs != "" {
		return abs
	}
	return buildRelativePath(spaceID, nodeID, kind, resourceID)
}

func buildRelativePath(spaceID, nodeID, kind, resourceID string) string {
	sp := strings.TrimSpace(spaceID)
	nd := strings.TrimSpace(nodeID)
	res := strings.TrimSpace(resourceID)
	k := strings.ToLower(strings.TrimSpace(kind))

	var pathPart string
	switch {
	case strings.HasPrefix(k, "access_request."):
		return "/inbox"
	case strings.HasPrefix(k, "task."):
		return "/tasks"
	case sp != "" && nd != "":
		pathPart = "/s/" + url.PathEscape(sp) + "/node/" + url.PathEscape(nd)
	case sp != "":
		pathPart = "/s/" + url.PathEscape(sp)
	default:
		return ""
	}
	if res == "" {
		return pathPart
	}
	switch {
	case strings.HasPrefix(k, "comment."):
		return pathPart + "?commentId=" + url.QueryEscape(res)
	case strings.HasPrefix(k, "approval."):
		return pathPart + "?approvalId=" + url.QueryEscape(res)
	default:
		return pathPart
	}
}

func safeHTTPURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return ""
	}
	return u.String()
}

func acceptedLocales(userLocale string, branding cfgpkg.BrandingSettings) []string {
	out := make([]string, 0, 3)
	if s := strings.TrimSpace(userLocale); s != "" {
		out = append(out, s)
	}
	if s := strings.TrimSpace(branding.DefaultLocale); s != "" {
		out = append(out, s)
	}
	out = append(out, "en")
	return out
}

func kindLabelKey(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "comment.mention":
		return "notifications.email_kind_comment_mention"
	case "comment.reply":
		return "notifications.email_kind_comment_reply"
	case "approval.submitted":
		return "notifications.email_kind_approval_submitted"
	case "approval.stage_advanced":
		return "notifications.email_kind_approval_stage_advanced"
	case "approval.approved":
		return "notifications.email_kind_approval_approved"
	case "approval.rejected":
		return "notifications.email_kind_approval_rejected"
	case "approval.expired":
		return "notifications.email_kind_approval_expired"
	case "approval.delegated":
		return "notifications.email_kind_approval_delegated"
	case "approval.escalated":
		return "notifications.email_kind_approval_escalated"
	case "approval.reminded":
		return "notifications.email_kind_approval_reminded"
	case "document.review_due":
		return "notifications.email_kind_review_due"
	case "lock.force_unlocked":
		return "notifications.email_kind_lock_force_unlocked"
	default:
		return "notifications.email_kind_general"
	}
}

func ctaLabelKey(kind string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch {
	case strings.HasPrefix(k, "comment."):
		return "notifications.email_cta_comment"
	case strings.HasPrefix(k, "approval."):
		return "notifications.email_cta_approval"
	default:
		return "notifications.email_cta_open"
	}
}

// IMAccentColor returns a semantic IM card accent color ("blue", "green", "orange", "red") for kind.
func IMAccentColor(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "approval.approved", "access_request.approved":
		return "green"
	case "approval.rejected", "approval.expired", "approval.escalated", "lock.force_unlocked", "access_request.rejected":
		return "red"
	case "document.review_due", "approval.reminded", "approval.delegated", "access_request.reminded":
		return "orange"
	default:
		return "blue"
	}
}

// IMActionLabel returns the localized action button label for an IM bot card.
func IMActionLabel(kind string, branding cfgpkg.BrandingSettings) string {
	siteName := branding.SiteName
	if siteName == "" {
		siteName = "Kanri"
	}
	accepted := acceptedLocales("", branding)
	key := ctaLabelKey(kind)
	_, label := locales.Catalog().Render(accepted, key, map[string]any{"siteName": siteName})
	return label
}

// TestPushCopy returns the localized default title and body for test push notifications.
func TestPushCopy(userLocale string, branding cfgpkg.BrandingSettings) (string, string) {
	siteName := branding.SiteName
	if siteName == "" {
		siteName = "Kanri"
	}
	accepted := acceptedLocales(userLocale, branding)
	_, title := locales.Catalog().Render(accepted, "notifications.test_push_title", nil)
	_, body := locales.Catalog().Render(accepted, "notifications.test_push_body", map[string]any{"siteName": siteName})
	return title, body
}

// TestIMCopy returns the localized default title and body for enterprise IM channel tests.
func TestIMCopy(branding cfgpkg.BrandingSettings) (string, string) {
	siteName := branding.SiteName
	if siteName == "" {
		siteName = "Kanri"
	}
	accepted := acceptedLocales("", branding)
	_, title := locales.Catalog().Render(accepted, "notifications.test_im_title", nil)
	_, body := locales.Catalog().Render(accepted, "notifications.test_im_body", map[string]any{"siteName": siteName})
	return title, body
}

func badgeAccentHex(kind string) htmltmpl.CSS {
	switch IMAccentColor(kind) {
	case "green":
		return "#15803d"
	case "red":
		return "#b91c1c"
	case "orange":
		return "#b45309"
	default:
		return "#1d4ed8"
	}
}

func formatTimestamp(t time.Time, timezone string) string {
	if t.IsZero() {
		return ""
	}
	loc := time.UTC
	if tz := strings.TrimSpace(timezone); tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			loc = loaded
		}
	}
	return t.In(loc).Format("2006-01-02 15:04 MST")
}

type singleTemplateView struct {
	Lang          string
	SiteName      string
	LogoURL       string
	KindLabel     string
	AccentColor   htmltmpl.CSS
	Title         string
	Body          string
	Timestamp     string
	ActionURL     string
	ActionLabel   string
	PlainLinkLine string
	FooterSentBy  string
	FooterSupport string
	FooterManage  string
}

// RenderNotification renders a localized, XSS-safe branded HTML and plain-text email
// for a single notification event.
func RenderNotification(userLocale, timezone string, branding cfgpkg.BrandingSettings, data NotificationData) (RenderedEmail, error) {
	tmpls, err := loadTemplates()
	if err != nil {
		return RenderedEmail{}, err
	}
	siteName := strings.TrimSpace(branding.SiteName)
	if siteName == "" {
		siteName = "Kanri"
	}
	cat := locales.Catalog()
	accepted := acceptedLocales(userLocale, branding)

	resolvedLocale, kindLabel := cat.Render(accepted, kindLabelKey(data.Kind), nil)
	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = kindLabel
	}
	_, subject := cat.Render(accepted, "notifications.email_subject", map[string]any{
		"siteName":  siteName,
		"kindLabel": kindLabel,
		"title":     title,
	})
	actionURL := BuildDeepLink(branding.PublicBaseURL, data.SpaceID, data.NodeID, data.Kind, data.ResourceID)
	_, actionLabel := cat.Render(accepted, ctaLabelKey(data.Kind), map[string]any{"siteName": siteName})
	plainLinkLine := ""
	if actionURL != "" {
		_, plainLinkLine = cat.Render(accepted, "notifications.email_plain_link", map[string]any{"url": actionURL})
	}
	_, footerSentBy := cat.Render(accepted, "notifications.email_footer_sent_by", map[string]any{"siteName": siteName})
	footerSupport := ""
	if support := strings.TrimSpace(branding.SupportEmail); support != "" {
		_, footerSupport = cat.Render(accepted, "notifications.email_footer_support", map[string]any{"supportEmail": support})
	}
	_, footerManage := cat.Render(accepted, "notifications.email_footer_manage", nil)

	view := singleTemplateView{
		Lang:          resolvedLocale,
		SiteName:      siteName,
		LogoURL:       safeHTTPURL(branding.LogoURL),
		KindLabel:     kindLabel,
		AccentColor:   badgeAccentHex(data.Kind),
		Title:         title,
		Body:          strings.TrimSpace(data.Body),
		Timestamp:     formatTimestamp(data.CreatedAt, timezone),
		ActionURL:     actionURL,
		ActionLabel:   actionLabel,
		PlainLinkLine: plainLinkLine,
		FooterSentBy:  footerSentBy,
		FooterSupport: footerSupport,
		FooterManage:  footerManage,
	}

	var htmlBuf bytes.Buffer
	if err := tmpls.singleHTML.Execute(&htmlBuf, view); err != nil {
		return RenderedEmail{}, err
	}
	var textBuf bytes.Buffer
	if err := tmpls.singleText.Execute(&textBuf, view); err != nil {
		return RenderedEmail{}, err
	}
	return RenderedEmail{
		Locale:  resolvedLocale,
		Subject: subject,
		Text:    strings.TrimSpace(textBuf.String()),
		HTML:    htmlBuf.String(),
	}, nil
}

type digestItemView struct {
	KindLabel   string
	AccentColor htmltmpl.CSS
	Title       string
	Body        string
	Timestamp   string
	ActionURL   string
	OpenLabel   string
}

type digestTemplateView struct {
	Lang          string
	SiteName      string
	LogoURL       string
	Heading       string
	Intro         string
	Items         []digestItemView
	ActionURL     string
	ActionLabel   string
	FooterSentBy  string
	FooterSupport string
	FooterManage  string
}

// RenderDigest renders a single localized, XSS-safe branded summary email for a batch of notifications.
func RenderDigest(userLocale, timezone string, branding cfgpkg.BrandingSettings, items []DigestItemData) (RenderedEmail, error) {
	tmpls, err := loadTemplates()
	if err != nil {
		return RenderedEmail{}, err
	}
	siteName := strings.TrimSpace(branding.SiteName)
	if siteName == "" {
		siteName = "Kanri"
	}
	cat := locales.Catalog()
	accepted := acceptedLocales(userLocale, branding)

	resolvedLocale, heading := cat.Render(accepted, "notifications.email_digest_heading", nil)
	_, subject := cat.Render(accepted, "notifications.email_digest_subject", map[string]any{
		"siteName": siteName,
		"count":    len(items),
	})
	_, intro := cat.Render(accepted, "notifications.email_digest_intro", map[string]any{
		"siteName": siteName,
		"count":    len(items),
	})
	_, openLabel := cat.Render(accepted, "notifications.email_digest_item_open", nil)
	_, actionLabel := cat.Render(accepted, "notifications.email_cta_open", map[string]any{"siteName": siteName})
	_, footerSentBy := cat.Render(accepted, "notifications.email_footer_sent_by", map[string]any{"siteName": siteName})
	footerSupport := ""
	if support := strings.TrimSpace(branding.SupportEmail); support != "" {
		_, footerSupport = cat.Render(accepted, "notifications.email_footer_support", map[string]any{"supportEmail": support})
	}
	_, footerManage := cat.Render(accepted, "notifications.email_footer_manage", nil)

	rows := make([]digestItemView, 0, len(items))
	for _, it := range items {
		_, kLabel := cat.Render(accepted, kindLabelKey(it.Kind), nil)
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = kLabel
		}
		rows = append(rows, digestItemView{
			KindLabel:   kLabel,
			AccentColor: badgeAccentHex(it.Kind),
			Title:       title,
			Body:        strings.TrimSpace(it.Body),
			Timestamp:   formatTimestamp(it.CreatedAt, timezone),
			ActionURL:   BuildDeepLink(branding.PublicBaseURL, it.SpaceID, it.NodeID, it.Kind, it.ResourceID),
			OpenLabel:   openLabel,
		})
	}

	view := digestTemplateView{
		Lang:          resolvedLocale,
		SiteName:      siteName,
		LogoURL:       safeHTTPURL(branding.LogoURL),
		Heading:       heading,
		Intro:         intro,
		Items:         rows,
		ActionURL:     safeHTTPURL(strings.TrimRight(strings.TrimSpace(branding.PublicBaseURL), "/")),
		ActionLabel:   actionLabel,
		FooterSentBy:  footerSentBy,
		FooterSupport: footerSupport,
		FooterManage:  footerManage,
	}

	var htmlBuf bytes.Buffer
	if err := tmpls.digestHTML.Execute(&htmlBuf, view); err != nil {
		return RenderedEmail{}, err
	}
	var textBuf bytes.Buffer
	if err := tmpls.digestText.Execute(&textBuf, view); err != nil {
		return RenderedEmail{}, err
	}
	return RenderedEmail{
		Locale:  resolvedLocale,
		Subject: subject,
		Text:    strings.TrimSpace(textBuf.String()),
		HTML:    htmlBuf.String(),
	}, nil
}

const singleEmailHTML = `<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Title}}</title>
</head>
<body style="margin:0;padding:24px;background-color:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#111827;">
  <table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="max-width:600px;margin:0 auto;background-color:#ffffff;border-radius:10px;border:1px solid #e5e7eb;overflow:hidden;">
    <tr>
      <td style="padding:20px 24px;border-bottom:1px solid #e5e7eb;background-color:#fafafa;">
        {{- if .LogoURL}}
        <img src="{{.LogoURL}}" alt="{{.SiteName}}" style="height:28px;vertical-align:middle;margin-right:10px;">
        {{- end}}
        <span style="font-size:16px;font-weight:700;color:#111827;vertical-align:middle;">{{.SiteName}}</span>
      </td>
    </tr>
    <tr>
      <td style="padding:24px;">
        <div style="margin-bottom:12px;">
          <span style="display:inline-block;padding:3px 10px;border-radius:999px;font-size:12px;font-weight:600;color:#ffffff;background-color:{{.AccentColor}};">{{.KindLabel}}</span>
          {{- if .Timestamp}}
          <span style="margin-left:8px;font-size:12px;color:#6b7280;">{{.Timestamp}}</span>
          {{- end}}
        </div>
        <h1 style="margin:0 0 12px 0;font-size:18px;line-height:1.4;color:#111827;">{{.Title}}</h1>
        {{- if .Body}}
        <p style="margin:0 0 20px 0;font-size:14px;line-height:1.6;color:#374151;white-space:pre-line;">{{.Body}}</p>
        {{- end}}
        {{- if .ActionURL}}
        <div style="margin-top:20px;">
          <a href="{{.ActionURL}}" style="display:inline-block;padding:10px 18px;border-radius:6px;background-color:#1d4ed8;color:#ffffff;text-decoration:none;font-size:14px;font-weight:600;">{{.ActionLabel}}</a>
        </div>
        {{- end}}
      </td>
    </tr>
    <tr>
      <td style="padding:16px 24px;border-top:1px solid #e5e7eb;background-color:#fafafa;font-size:12px;line-height:1.5;color:#6b7280;">
        <div>{{.FooterSentBy}}</div>
        <div>{{.FooterManage}}</div>
        {{- if .FooterSupport}}
        <div>{{.FooterSupport}}</div>
        {{- end}}
      </td>
    </tr>
  </table>
</body>
</html>`

const singleEmailText = `[{{.SiteName}}] {{.KindLabel}}
{{.Title}}
{{- if .Timestamp}}
{{.Timestamp}}
{{- end}}
{{- if .Body}}

{{.Body}}
{{- end}}
{{- if .PlainLinkLine}}

{{.PlainLinkLine}}
{{- end}}

--
{{.FooterSentBy}}
{{.FooterManage}}
{{- if .FooterSupport}}
{{.FooterSupport}}
{{- end}}`

const digestEmailHTML = `<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Heading}}</title>
</head>
<body style="margin:0;padding:24px;background-color:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#111827;">
  <table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="max-width:600px;margin:0 auto;background-color:#ffffff;border-radius:10px;border:1px solid #e5e7eb;overflow:hidden;">
    <tr>
      <td style="padding:20px 24px;border-bottom:1px solid #e5e7eb;background-color:#fafafa;">
        {{- if .LogoURL}}
        <img src="{{.LogoURL}}" alt="{{.SiteName}}" style="height:28px;vertical-align:middle;margin-right:10px;">
        {{- end}}
        <span style="font-size:16px;font-weight:700;color:#111827;vertical-align:middle;">{{.SiteName}}</span>
      </td>
    </tr>
    <tr>
      <td style="padding:24px;">
        <h1 style="margin:0 0 8px 0;font-size:18px;line-height:1.4;color:#111827;">{{.Heading}}</h1>
        <p style="margin:0 0 20px 0;font-size:14px;line-height:1.5;color:#4b5563;">{{.Intro}}</p>
        {{- range .Items}}
        <div style="padding:14px 16px;margin-bottom:12px;border:1px solid #e5e7eb;border-radius:8px;background-color:#f9fafb;">
          <div style="margin-bottom:6px;">
            <span style="display:inline-block;padding:2px 8px;border-radius:999px;font-size:11px;font-weight:600;color:#ffffff;background-color:{{.AccentColor}};">{{.KindLabel}}</span>
            {{- if .Timestamp}}
            <span style="margin-left:8px;font-size:11px;color:#6b7280;">{{.Timestamp}}</span>
            {{- end}}
          </div>
          <div style="font-size:14px;font-weight:600;color:#111827;margin-bottom:4px;">{{.Title}}</div>
          {{- if .Body}}
          <div style="font-size:13px;line-height:1.5;color:#374151;margin-bottom:8px;white-space:pre-line;">{{.Body}}</div>
          {{- end}}
          {{- if .ActionURL}}
          <div><a href="{{.ActionURL}}" style="font-size:13px;font-weight:600;color:#1d4ed8;text-decoration:none;">{{.OpenLabel}} &rarr;</a></div>
          {{- end}}
        </div>
        {{- end}}
        {{- if .ActionURL}}
        <div style="margin-top:20px;">
          <a href="{{.ActionURL}}" style="display:inline-block;padding:10px 18px;border-radius:6px;background-color:#1d4ed8;color:#ffffff;text-decoration:none;font-size:14px;font-weight:600;">{{.ActionLabel}}</a>
        </div>
        {{- end}}
      </td>
    </tr>
    <tr>
      <td style="padding:16px 24px;border-top:1px solid #e5e7eb;background-color:#fafafa;font-size:12px;line-height:1.5;color:#6b7280;">
        <div>{{.FooterSentBy}}</div>
        <div>{{.FooterManage}}</div>
        {{- if .FooterSupport}}
        <div>{{.FooterSupport}}</div>
        {{- end}}
      </td>
    </tr>
  </table>
</body>
</html>`

const digestEmailText = `[{{.SiteName}}] {{.Heading}}
{{.Intro}}
{{range .Items}}
- [{{.KindLabel}}] {{.Title}}{{if .Timestamp}} ({{.Timestamp}}){{end}}{{if .Body}}
  {{.Body}}{{end}}{{if .ActionURL}}
  {{.ActionURL}}{{end}}
{{end}}
--
{{.FooterSentBy}}
{{.FooterManage}}
{{- if .FooterSupport}}
{{.FooterSupport}}
{{- end}}`

package unfurl

import (
	"context"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	ErrInvalidURL = errors.New("invalid or unsupported url")
	ErrBlockedIP  = errors.New("url resolves to blocked private or local network")
)

type Preview struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	SiteName    string `json:"siteName,omitempty"`
	Favicon     string `json:"favicon,omitempty"`
	Image       string `json:"image,omitempty"`
}

var (
	reTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMeta  = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	reLink  = regexp.MustCompile(`(?is)<link\s+[^>]*>`)
	reAttr  = regexp.MustCompile(`(?i)([a-z0-9:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() || !addr.IsGlobalUnicast() {
		return true
	}
	// Block CGNAT 100.64.0.0/10 and cloud metadata 169.254.169.254 explicitly.
	if addr.Is4() {
		cgnat := netip.MustParsePrefix("100.64.0.0/10")
		if cgnat.Contains(addr) {
			return true
		}
	}
	return false
}

func safeControl(network, address string, c syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlockedIP
	}
	ip := net.ParseIP(host)
	if isBlockedIP(ip) {
		return ErrBlockedIP
	}
	return nil
}

// Fetch retrieves OpenGraph / HTML title metadata for a public HTTP(S) URL with strict SSRF protection.
func Fetch(ctx context.Context, rawURL string) (Preview, error) {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return Preview{}, ErrInvalidURL
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return Preview{}, ErrBlockedIP
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return Preview{}, ErrBlockedIP
	}

	dialer := &net.Dialer{
		Timeout:   4 * time.Second,
		KeepAlive: 0,
		Control:   safeControl,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 4 * time.Second,
		DisableKeepAlives:     true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return ErrInvalidURL
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Preview{}, ErrInvalidURL
	}
	req.Header.Set("User-Agent", "KanriLinkUnfurl/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return Preview{}, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return Preview{}, err
	}
	htmlStr := string(bodyBytes)

	out := Preview{
		URL:      resp.Request.URL.String(),
		Title:    resp.Request.URL.Hostname(),
		SiteName: resp.Request.URL.Hostname(),
	}
	if m := reTitle.FindStringSubmatch(htmlStr); len(m) > 1 {
		if t := cleanText(m[1]); t != "" {
			out.Title = t
		}
	}
	for _, tag := range reMeta.FindAllString(htmlStr, 80) {
		attrs := parseAttrs(tag)
		key := strings.ToLower(firstNonEmpty(attrs["property"], attrs["name"]))
		content := cleanText(attrs["content"])
		if content == "" {
			continue
		}
		switch key {
		case "og:title", "twitter:title":
			out.Title = content
		case "og:description", "description", "twitter:description":
			if out.Description == "" || key == "og:description" {
				out.Description = content
			}
		case "og:site_name":
			out.SiteName = content
		case "og:image", "twitter:image":
			if out.Image == "" || key == "og:image" {
				out.Image = resolveURL(resp.Request.URL, content)
			}
		}
	}
	for _, tag := range reLink.FindAllString(htmlStr, 40) {
		attrs := parseAttrs(tag)
		rel := strings.ToLower(attrs["rel"])
		if strings.Contains(rel, "icon") && attrs["href"] != "" {
			out.Favicon = resolveURL(resp.Request.URL, attrs["href"])
			break
		}
	}
	if out.Favicon == "" {
		out.Favicon = resolveURL(resp.Request.URL, "/favicon.ico")
	}
	return out, nil
}

func parseAttrs(tag string) map[string]string {
	out := make(map[string]string)
	for _, m := range reAttr.FindAllStringSubmatch(tag, 16) {
		k := strings.ToLower(m[1])
		v := firstNonEmpty(m[2], m[3], m[4])
		out[k] = v
	}
	return out
}

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300]
	}
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func resolveURL(base *url.URL, ref string) string {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(u)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

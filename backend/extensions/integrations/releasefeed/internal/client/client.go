package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

const (
	maxMetadataBytes = 2 << 20 // 2 MiB ceiling for JSON manifests and .sig files
	maxRedirects     = 5
)

type Client struct {
	settings Settings
	http     *http.Client
	clock    clock.Source
	gate     dependency.Gate
}

func New(s Settings, borrowed *http.Client, clk clock.Source, gate dependency.Gate) *Client {
	if s.MaxBundleBytes <= 0 {
		s.MaxBundleBytes = DefaultMaxBundleBytes
	}
	var guarded *http.Client
	if borrowed != nil {
		rt := wrapSSRFRoundTripper(borrowed.Transport, s.AllowedCIDRs, s.AllowInsecureHTTP)
		guarded = &http.Client{
			Transport: rt,
			Timeout:   borrowed.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return release.NewError(release.ErrUpstreamUnavailable, "too many redirects")
				}
				if req.URL.Scheme != "https" && !(s.AllowInsecureHTTP && req.URL.Scheme == "http") {
					return release.NewError(release.ErrInvalidEndpoint, "redirect downgraded scheme")
				}
				return nil
			},
		}
	}
	return &Client{
		settings: s,
		http:     guarded,
		clock:    clk,
		gate:     gate,
	}
}

func (c *Client) TrustedKeyIDs() []string {
	ids := make([]string, 0, len(c.settings.TrustedKeys))
	for _, k := range c.settings.TrustedKeys {
		ids = append(ids, k.ID)
	}
	return ids
}

func (c *Client) DefaultBaseURL() string {
	return c.settings.DefaultFeedURL
}

func (c *Client) now() time.Time {
	if c.clock != nil {
		return c.clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *Client) FetchChannel(ctx context.Context, ep release.Endpoint) (out release.VerifiedChannel, opErr error) {
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if !release.ValidChannelName(ep.Channel) {
		return out, release.NewError(release.ErrInvalidEndpoint, "invalid channel name")
	}
	root, httpClient, err := c.prepareEndpoint(ep)
	if err != nil {
		return out, err
	}
	chURL, err := resolveUnderRoot(root, root, "channels/"+ep.Channel+".json")
	if err != nil {
		return out, err
	}

	parent := ctx
	ctx, finish, err := dependency.Begin(ctx, c.gate)
	if err != nil {
		return out, classifyGateErr(err)
	}
	defer func() {
		finish(isUpstreamFailure(opErr, parent))
	}()

	rawJSON, err := c.fetchBoundedBytes(ctx, httpClient, ep, chURL.String(), maxMetadataBytes)
	if err != nil {
		return out, err
	}
	rawSig, err := c.fetchBoundedBytes(ctx, httpClient, ep, chURL.String()+".sig", maxMetadataBytes)
	if err != nil {
		if kind, _ := release.ClassifyError(err); kind == release.ErrArtifactNotFound {
			return out, release.NewError(release.ErrUntrustedSignature, "missing channel signature file")
		}
		return out, err
	}
	matchedID, err := release.VerifyPayload(c.settings.TrustedKeys, rawJSON, rawSig)
	if err != nil {
		return out, err
	}
	idx, err := release.ParseAndValidateChannelIndex(rawJSON, ep.Channel, c.now(), ep.MinSequence)
	if err != nil {
		return out, err
	}
	return release.VerifiedChannel{
		Index:        idx,
		ChannelURL:   chURL.String(),
		RawJSON:      rawJSON,
		RawSig:       rawSig,
		MatchedKeyID: matchedID,
	}, nil
}

func (c *Client) FetchManifest(ctx context.Context, ep release.Endpoint, channelURL string, ref release.TargetRef, expectedVersion string, target release.TargetPlatform) (out release.VerifiedManifest, opErr error) {
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if ref.Bytes <= 0 || ref.Bytes > maxMetadataBytes || !release.ValidSHA256Hex(ref.SHA256) {
		return out, release.NewError(release.ErrInvalidContract, "invalid manifest target reference")
	}
	root, httpClient, err := c.prepareEndpoint(ep)
	if err != nil {
		return out, err
	}
	base, err := url.Parse(channelURL)
	if err != nil {
		base = root
	}
	mURL, err := resolveUnderRoot(root, base, ref.ManifestPath)
	if err != nil {
		return out, err
	}

	parent := ctx
	ctx, finish, err := dependency.Begin(ctx, c.gate)
	if err != nil {
		return out, classifyGateErr(err)
	}
	defer func() {
		finish(isUpstreamFailure(opErr, parent))
	}()

	rawJSON, err := c.fetchBoundedBytes(ctx, httpClient, ep, mURL.String(), ref.Bytes)
	if err != nil {
		return out, err
	}
	if int64(len(rawJSON)) != ref.Bytes || sha256Hex(rawJSON) != ref.SHA256 {
		return out, release.NewError(release.ErrInvalidContract, "release manifest size or SHA-256 mismatch")
	}
	rawSig, err := c.fetchBoundedBytes(ctx, httpClient, ep, mURL.String()+".sig", maxMetadataBytes)
	if err != nil {
		if kind, _ := release.ClassifyError(err); kind == release.ErrArtifactNotFound {
			return out, release.NewError(release.ErrUntrustedSignature, "missing release manifest signature")
		}
		return out, err
	}
	matchedID, err := release.VerifyPayload(c.settings.TrustedKeys, rawJSON, rawSig)
	if err != nil {
		return out, err
	}
	m, err := release.ParseAndValidateReleaseManifest(rawJSON, expectedVersion, target)
	if err != nil {
		return out, err
	}
	return release.VerifiedManifest{
		Manifest:     m,
		ManifestURL:  mURL.String(),
		RawJSON:      rawJSON,
		RawSig:       rawSig,
		MatchedKeyID: matchedID,
	}, nil
}

func (c *Client) DownloadBundle(ctx context.Context, ep release.Endpoint, manifestURL string, archive release.ArchiveSpec, dst io.Writer) (opErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if archive.Bytes <= 0 || archive.Bytes > c.settings.MaxBundleBytes || !release.ValidSHA256Hex(archive.SHA256) || !release.SafeRelativeAssetName(archive.Path) {
		return release.NewError(release.ErrInvalidContract, "archive exceeds limit or fails contract validation")
	}
	root, httpClient, err := c.prepareEndpoint(ep)
	if err != nil {
		return err
	}
	base, err := url.Parse(manifestURL)
	if err != nil {
		return release.NewError(release.ErrInvalidEndpoint, "invalid manifest base URL")
	}
	bundleURL, err := resolveUnderRoot(root, base, archive.Path)
	if err != nil {
		return err
	}

	parent := ctx
	ctx, finish, err := dependency.Begin(ctx, c.gate)
	if err != nil {
		return classifyGateErr(err)
	}
	defer func() {
		finish(isUpstreamFailure(opErr, parent))
	}()

	req, err := newGETRequest(ctx, ep, bundleURL.String())
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return mapTransportError(err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp.StatusCode); err != nil {
		return err
	}

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, archive.Bytes+1)
	written, err := io.Copy(io.MultiWriter(dst, hasher), limited)
	if err != nil {
		return mapTransportError(err)
	}
	if written != archive.Bytes {
		return release.NewError(release.ErrInvalidContract, "downloaded bundle byte length mismatch")
	}
	if hex.EncodeToString(hasher.Sum(nil)) != archive.SHA256 {
		return release.NewError(release.ErrInvalidContract, "downloaded bundle SHA-256 mismatch")
	}
	return nil
}

func (c *Client) prepareEndpoint(ep release.Endpoint) (*url.URL, *http.Client, error) {
	if c.http == nil {
		return nil, nil, release.NewError(release.ErrUpstreamUnavailable, "outbound HTTP client not configured")
	}
	baseURL := strings.TrimSpace(ep.BaseURL)
	if baseURL == "" {
		baseURL = c.settings.DefaultFeedURL
	}
	root, err := normalizeFeedRoot(baseURL, ep.Channel, c.settings.AllowInsecureHTTP)
	if err != nil {
		return nil, nil, err
	}
	hc := c.http
	if ep.Auth == release.AuthBearer {
		if strings.TrimSpace(ep.BearerToken) == "" {
			return nil, nil, release.NewError(release.ErrInvalidEndpoint, "bearer auth selected without token")
		}
		// Pin credentialed mirror traffic strictly to the configured origin so redirects cannot leak tokens.
		pinned, err := transport.SameOriginClient(c.http, root.String())
		if err != nil {
			return nil, nil, release.NewError(release.ErrInvalidEndpoint, "invalid origin for bearer-authenticated feed")
		}
		hc = pinned
	}
	return root, hc, nil
}

func (c *Client) fetchBoundedBytes(ctx context.Context, hc *http.Client, ep release.Endpoint, targetURL string, maxBytes int64) ([]byte, error) {
	req, err := newGETRequest(ctx, ep, targetURL)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, mapTransportError(err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp.StatusCode); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, mapTransportError(err)
	}
	if int64(len(data)) > maxBytes {
		return nil, release.NewError(release.ErrInvalidContract, "upstream payload exceeded byte limit")
	}
	return data, nil
}

func newGETRequest(ctx context.Context, ep release.Endpoint, targetURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, release.NewError(release.ErrInvalidEndpoint, "invalid request URL")
	}
	req.Header.Set("Accept", "application/json, application/octet-stream")
	if ep.Auth == release.AuthBearer && ep.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+ep.BearerToken)
	}
	return req, nil
}

func resolveUnderRoot(root *url.URL, base *url.URL, refPath string) (*url.URL, error) {
	if strings.TrimSpace(refPath) == "" || strings.ContainsAny(refPath, " \\\r\n\t#?") {
		return nil, release.NewError(release.ErrInvalidContract, "invalid relative path in feed")
	}
	rel, err := url.Parse(refPath)
	if err != nil || rel.IsAbs() || rel.Host != "" || rel.Opaque != "" || rel.RawQuery != "" {
		return nil, release.NewError(release.ErrInvalidContract, "feed reference must be a relative path")
	}
	resolved := base.ResolveReference(rel)
	if resolved.Scheme != root.Scheme || resolved.Host != root.Host || !strings.HasPrefix(resolved.Path, root.Path) {
		return nil, release.NewError(release.ErrInvalidContract, "feed reference escaped configured root path")
	}
	return resolved, nil
}

func checkStatus(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusNotFound:
		return release.NewError(release.ErrArtifactNotFound, "feed artifact returned 404")
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return release.NewError(release.ErrInvalidEndpoint, "feed rejected authentication")
	default:
		return release.NewError(release.ErrUpstreamUnavailable, "feed returned unexpected HTTP status")
	}
}

func mapTransportError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if _, ok := release.ClassifyError(err); ok {
		return err
	}
	if errors.Is(err, transport.ErrHTTPCertificate) {
		return release.NewError(release.ErrInvalidEndpoint, "TLS certificate verification failed")
	}
	return release.NewError(release.ErrUpstreamUnavailable, "outbound feed request failed")
}

func classifyGateErr(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return release.NewError(release.ErrUpstreamUnavailable, "release feed circuit or concurrency gate rejected call")
}

func isUpstreamFailure(err error, parent context.Context) bool {
	if err == nil || parent.Err() != nil || errors.Is(err, context.Canceled) {
		return false
	}
	if kind, ok := release.ClassifyError(err); ok {
		return kind == release.ErrUpstreamUnavailable
	}
	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

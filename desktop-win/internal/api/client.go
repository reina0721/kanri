package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/config"
)

// APIError captures a structured Kanri API error response.
type APIError struct {
	Status  int            `json:"status"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("kanri api (%d %s): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("kanri api (%d %s)", e.Status, e.Code)
}

func (e *APIError) IsClientRevoked() (revoked bool, remoteWipe bool, wipePolicy string) {
	if e == nil {
		return false, false, ""
	}
	if e.Code != "desktop.client_revoked" {
		return false, false, ""
	}
	if v, ok := e.Params["remoteWipe"].(bool); ok {
		remoteWipe = v
	}
	if v, ok := e.Params["wipePolicy"].(string); ok {
		wipePolicy = v
	}
	return true, remoteWipe, wipePolicy
}

func (e *APIError) IsClientOutdated() (outdated bool, minVersion, downloadURL string) {
	if e == nil {
		return false, "", ""
	}
	if e.Status != http.StatusUpgradeRequired && e.Code != "desktop.client_outdated" {
		return false, "", ""
	}
	if v, ok := e.Params["minVersion"].(string); ok {
		minVersion = v
	}
	if v, ok := e.Params["downloadUrl"].(string); ok {
		downloadURL = v
	}
	return true, minVersion, downloadURL
}

func AsAPIError(err error) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}

type SiteConfig struct {
	SiteName      string               `json:"siteName"`
	LogoURL       string               `json:"logoUrl,omitempty"`
	DefaultLocale string               `json:"defaultLocale,omitempty"`
	PublicBaseURL string               `json:"publicBaseUrl,omitempty"`
	Sync          *config.ServerPolicy `json:"sync,omitempty"`
}

type MeResponse struct {
	Profile struct {
		AccountID string `json:"accountId"`
		UID       int64  `json:"uid"`
		Username  string `json:"username"`
		Nickname  string `json:"nickname"`
		Email     string `json:"email"`
		Avatar    string `json:"avatar,omitempty"`
	} `json:"profile"`
}

type Space struct {
	SpaceID     string `json:"spaceId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Slug        string `json:"slug,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// FlexTimestamp accepts either Unix epoch integers (seconds or milliseconds)
// or RFC3339 timestamps returned by tree endpoints.
type FlexTimestamp int64

func (ft *FlexTimestamp) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*ft = 0
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*ft = 0
			return nil
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			*ft = FlexTimestamp(t.UnixMilli())
			return nil
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			*ft = FlexTimestamp(t.UnixMilli())
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			*ft = FlexTimestamp(n)
			return nil
		}
		return fmt.Errorf("api: invalid timestamp %q", s)
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*ft = FlexTimestamp(n)
		return nil
	}
	var f float64
	if err := json.Unmarshal(data, &f); err != nil {
		return err
	}
	*ft = FlexTimestamp(int64(f))
	return nil
}

type TreeNode struct {
	NodeID    string        `json:"nodeId"`
	ParentID  string        `json:"parentId,omitempty"`
	Name      string        `json:"name"`
	Kind      string        `json:"kind"` // "folder" | "file"
	SizeBytes int64         `json:"sizeBytes,omitempty"`
	HasKids   bool          `json:"hasChildren,omitempty"`
	VersionNo int64         `json:"versionNo,omitempty"`
	UpdatedAt FlexTimestamp `json:"updatedAt,omitempty"`
}

type DownloadSession struct {
	DownloadURL string `json:"downloadUrl"`
	URL         string `json:"url"`
	ExpiresAt   any    `json:"expiresAt,omitempty"`
	Filename    string `json:"filename,omitempty"`
	SizeBytes   int64  `json:"sizeBytes,omitempty"`
}

func (d DownloadSession) EffectiveURL() string {
	if strings.TrimSpace(d.DownloadURL) != "" {
		return d.DownloadURL
	}
	return d.URL
}

type CreateShareRequest struct {
	NodeID      string `json:"nodeId"`
	Mode        string `json:"mode,omitempty"`
	AccessScope string `json:"accessScope,omitempty"`
}

type ShareLink struct {
	ShareID string `json:"shareId"`
	Token   string `json:"token"`
	URL     string `json:"url,omitempty"`
}

type UploadGrant struct {
	URL           string            `json:"url"`
	Method        string            `json:"method"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     any               `json:"expiresAt,omitempty"`
	FallbackGrant *UploadGrant      `json:"fallbackGrant,omitempty"`
}

type CompletedPart struct {
	PartNumber int    `json:"partNumber"`
	ETag       string `json:"etag"`
}

type BlobMeta struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
	MIMEType  string `json:"mimeType"`
}

type CreateUploadRequest struct {
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
	SizeBytes      int64  `json:"sizeBytes"`
	MIMEType       string `json:"mimeType,omitempty"`
	Multipart      bool   `json:"multipart,omitempty"`
}

type UploadSession struct {
	AlreadyExists bool         `json:"alreadyExists"`
	Blob          *BlobMeta    `json:"blob,omitempty"`
	UploadID      string       `json:"uploadId,omitempty"`
	Mode          string       `json:"mode,omitempty"`
	UploadGrant   *UploadGrant `json:"uploadGrant,omitempty"`
	FallbackGrant *UploadGrant `json:"fallbackGrant,omitempty"`
}

type UploadSessionDetail struct {
	UploadID      string          `json:"uploadId"`
	ExpectedSHA   string          `json:"expectedSha256,omitempty"`
	SizeBytes     int64           `json:"sizeBytes"`
	Mode          string          `json:"mode"`
	Status        string          `json:"status"`
	UploadedParts []CompletedPart `json:"uploadedParts"`
}

type CreateAuthSessionRequest struct {
	DeviceName          string   `json:"deviceName"`
	Platform            string   `json:"platform,omitempty"`
	OSVersion           string   `json:"osVersion,omitempty"`
	Arch                string   `json:"arch,omitempty"`
	AppVersion          string   `json:"appVersion,omitempty"`
	RedirectURI         string   `json:"redirectUri,omitempty"`
	State               string   `json:"state,omitempty"`
	CodeChallenge       string   `json:"codeChallenge"`
	CodeChallengeMethod string   `json:"codeChallengeMethod"`
	Scopes              []string `json:"scopes,omitempty"`
}

type AuthSessionCreated struct {
	SessionID     string   `json:"sessionId"`
	AuthorizePath string   `json:"authorizePath"`
	Scopes        []string `json:"scopes"`
	ExpiresAt     int64    `json:"expiresAt"`
}

type ExchangeAuthRequest struct {
	SessionID    string `json:"sessionId"`
	Code         string `json:"code"`
	CodeVerifier string `json:"codeVerifier"`
}

type AuthExchanged struct {
	Token       string   `json:"token"`
	TokenID     string   `json:"tokenId"`
	TokenPrefix string   `json:"tokenPrefix"`
	Scopes      []string `json:"scopes"`
	ExpiresAt   *int64   `json:"expiresAt,omitempty"`
	AccountID   string   `json:"accountId"`
	UID         int64    `json:"uid"`
}

type RegisterClientRequest struct {
	ClientID       string   `json:"clientId,omitempty"`
	InstallationID string   `json:"installationId,omitempty"`
	DeviceName     string   `json:"deviceName"`
	DeviceKind     string   `json:"deviceKind,omitempty"`
	Platform       string   `json:"platform,omitempty"`
	OSVersion      string   `json:"osVersion,omitempty"`
	Arch           string   `json:"arch,omitempty"`
	AppVersion     string   `json:"appVersion,omitempty"`
	RootPathHint   string   `json:"rootPathHint,omitempty"`
	FSCapabilities []string `json:"fsCapabilities,omitempty"`
	SpaceIDs       []string `json:"spaceIds,omitempty"`
}

type SyncClient struct {
	ClientID          string   `json:"clientId"`
	AccountID         string   `json:"accountId"`
	DeviceName        string   `json:"deviceName"`
	Platform          string   `json:"platform"`
	AppVersion        string   `json:"appVersion"`
	SpaceIDs          []string `json:"spaceIds"`
	RemoteWipePending bool     `json:"remoteWipePending"`
}

type ManifestItem struct {
	NodeID    string `json:"nodeId"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	VersionNo int64  `json:"versionNo"`
	BlobHash  string `json:"blobHash,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	MIMEType  string `json:"mimeType,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type ManifestPage struct {
	SpaceID                 string         `json:"spaceId"`
	HeadRevision            int64          `json:"headRevision"`
	ACLEpoch                int64          `json:"aclEpoch"`
	Items                   []ManifestItem `json:"items"`
	NextCursor              string         `json:"nextCursor"`
	HasMore                 bool           `json:"hasMore"`
	IgnoredFilenamePatterns []string       `json:"ignoredFilenamePatterns,omitempty"`
}

type ChangeItem struct {
	RevisionNo int64  `json:"revisionNo"`
	Op         string `json:"op"`
	NodeID     string `json:"nodeId"`
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	OldPath    string `json:"oldPath,omitempty"`
	VersionNo  int64  `json:"versionNo,omitempty"`
	BlobHash   string `json:"blobHash,omitempty"`
	SizeBytes  int64  `json:"sizeBytes,omitempty"`
	MIMEType   string `json:"mimeType,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type ChangesPage struct {
	SpaceID            string       `json:"spaceId"`
	FromRevision       int64        `json:"fromRevision"`
	HeadRevision       int64        `json:"headRevision"`
	ACLEpoch           int64        `json:"aclEpoch"`
	ACLChanged         bool         `json:"aclChanged"`
	FullResyncRequired bool         `json:"fullResyncRequired"`
	Changes            []ChangeItem `json:"changes"`
}

type PushOp struct {
	Op            string `json:"op"` // create_file, update_file, create_folder, move, delete
	Path          string `json:"path"`
	OldPath       string `json:"oldPath,omitempty"`
	NodeID        string `json:"nodeId,omitempty"`
	BaseVersionNo int64  `json:"baseVersionNo,omitempty"`
	BlobHash      string `json:"blobHash,omitempty"`
	SizeBytes     int64  `json:"sizeBytes,omitempty"`
	MIMEType      string `json:"mimeType,omitempty"`
}

type SyncConflict struct {
	Op                  string `json:"op"`
	Path                string `json:"path"`
	Reason              string `json:"reason"`
	RemoteNodeID        string `json:"remoteNodeId,omitempty"`
	RemoteVersionNo     int64  `json:"remoteVersionNo,omitempty"`
	RemoteBlobHash      string `json:"remoteBlobHash,omitempty"`
	RemoteSizeBytes     int64  `json:"remoteSizeBytes,omitempty"`
	RemoteUpdatedAt     int64  `json:"remoteUpdatedAt,omitempty"`
	RemoteUpdatedBy     string `json:"remoteUpdatedBy,omitempty"`
	RemoteUpdatedByName string `json:"remoteUpdatedByName,omitempty"`
}

type SyncDenied struct {
	Op     string `json:"op"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type PlanUploadGrant struct {
	SHA256        string            `json:"sha256"`
	UploadID      string            `json:"uploadId"`
	Mode          string            `json:"mode"`
	URL           string            `json:"url,omitempty"`
	Method        string            `json:"method,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     int64             `json:"expiresAt"`
	FallbackGrant *UploadGrant      `json:"fallbackGrant,omitempty"`
}

type PlanPushRequest struct {
	ClientID     string   `json:"clientId,omitempty"`
	BaseRevision int64    `json:"baseRevision,omitempty"`
	Operations   []PushOp `json:"operations"`
}

type PlanPushResponse struct {
	PlanID        string            `json:"planId"`
	SpaceID       string            `json:"spaceId"`
	HeadRevision  int64             `json:"headRevision"`
	ACLEpoch      int64             `json:"aclEpoch"`
	AcceptedCount int               `json:"acceptedCount"`
	MissingHashes []string          `json:"missingHashes"`
	UploadGrants  []PlanUploadGrant `json:"uploadGrants"`
	Conflicts     []SyncConflict    `json:"conflicts"`
	DeniedOps     []SyncDenied      `json:"deniedOps"`
	ExpiresAt     int64             `json:"expiresAt"`
}

type CommitPushRequest struct {
	PlanID         string   `json:"planId,omitempty"`
	ClientID       string   `json:"clientId,omitempty"`
	Summary        string   `json:"summary,omitempty"`
	ConflictPolicy string   `json:"conflictPolicy,omitempty"`
	Operations     []PushOp `json:"operations,omitempty"`
}

type CommitPushResponse struct {
	BatchID       string            `json:"batchId"`
	SpaceID       string            `json:"spaceId"`
	RevisionNo    int64             `json:"revisionNo"`
	ACLEpoch      int64             `json:"aclEpoch"`
	AddedCount    int               `json:"addedCount"`
	ModifiedCount int               `json:"modifiedCount"`
	MovedCount    int               `json:"movedCount"`
	DeletedCount  int               `json:"deletedCount"`
	SkippedCount  int               `json:"skippedCount"`
	RenamedPaths  map[string]string `json:"renamedPaths"`
	Conflicts     []SyncConflict    `json:"conflicts"`
	DeniedOps     []SyncDenied      `json:"deniedOps"`
}

type SyncBatch struct {
	BatchID            string `json:"batchId"`
	SpaceID            string `json:"spaceId"`
	ClientID           string `json:"clientId,omitempty"`
	AccountID          string `json:"accountId"`
	RevisionNo         int64  `json:"revisionNo"`
	Summary            string `json:"summary"`
	ConflictPolicy     string `json:"conflictPolicy"`
	AddedCount         int    `json:"addedCount"`
	ModifiedCount      int    `json:"modifiedCount"`
	MovedCount         int    `json:"movedCount"`
	DeletedCount       int    `json:"deletedCount"`
	SkippedCount       int    `json:"skippedCount"`
	CreatedAt          int64  `json:"createdAt"`
	RolledBackAt       *int64 `json:"rolledBackAt,omitempty"`
	RollbackRevisionNo *int64 `json:"rollbackRevisionNo,omitempty"`
}

type BatchesPage struct {
	Items []SyncBatch `json:"items"`
}

type RollbackResult struct {
	BatchID            string `json:"batchId"`
	SpaceID            string `json:"spaceId"`
	OriginalRevisionNo int64  `json:"originalRevisionNo"`
	RollbackRevisionNo int64  `json:"rollbackRevisionNo"`
}

type RealtimeTicket struct {
	Ticket             string   `json:"ticket"`
	ExpiresAt          any      `json:"expiresAt"`
	Channels           []string `json:"channels"`
	WSPath             string   `json:"wsPath,omitempty"`
	SSEPath            string   `json:"ssePath,omitempty"`
	MaxChannelsPerConn int      `json:"maxChannelsPerSession,omitempty"`
}

// Client is a thread-safe Kanri HTTP API client for desktop sync operations.
type Client struct {
	mu         sync.RWMutex
	baseURL    string
	token      string
	clientID   string
	locale     string
	appVersion string
	http       *http.Client
}

func NewClient(baseURL, token, clientID string) *Client {
	return &Client{
		baseURL:  NormalizeServerURL(baseURL),
		token:    strings.TrimSpace(token),
		clientID: strings.TrimSpace(clientID),
		locale:   "en",
		http: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// NormalizeServerURL normalizes a user-supplied server URL.
// Explicit http:// or https:// is preserved; bare IP addresses, localhost, or explicit non-443 ports
// default to http:// while standard domain names default to https://.
func NormalizeServerURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/")
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	hostPort := s
	if slash := strings.IndexByte(hostPort, '/'); slash >= 0 {
		hostPort = hostPort[:slash]
	}
	host := hostPort
	port := ""
	if h, p, err := net.SplitHostPort(hostPort); err == nil {
		host = h
		port = p
	}
	lowerHost := strings.ToLower(strings.Trim(host, "[]"))
	if lowerHost == "localhost" || net.ParseIP(lowerHost) != nil || (port != "" && port != "443") {
		return "http://" + s
	}
	return "https://" + s
}

func (c *Client) SetCredentials(baseURL, token, clientID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if baseURL != "" {
		c.baseURL = NormalizeServerURL(baseURL)
	}
	c.token = strings.TrimSpace(token)
	c.clientID = strings.TrimSpace(clientID)
}

func (c *Client) SetAppVersion(version string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appVersion = strings.TrimSpace(version)
}

func (c *Client) SetLocale(locale string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(locale) != "" {
		c.locale = strings.TrimSpace(locale)
	}
}

func (c *Client) BaseURL() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.baseURL
}

func (c *Client) Token() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

func (c *Client) ClientID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.clientID
}

func (c *Client) HTTPClient() *http.Client {
	return c.http
}

// ResolveURL joins a possibly-relative backend URL (e.g. /api/v1/...) onto the configured server base URL.
func (c *Client) ResolveURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	base := c.BaseURL()
	if strings.HasPrefix(trimmed, "/") {
		return base + trimmed
	}
	return base + "/" + trimmed
}

type envelope struct {
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Params  map[string]any `json:"params"`
	} `json:"error"`
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any, withAuth bool) error {
	c.mu.RLock()
	base := c.baseURL
	tok := c.token
	cid := c.clientID
	loc := c.locale
	appVer := c.appVersion
	c.mu.RUnlock()

	if base == "" {
		return errors.New("kanri api: server URL is not configured")
	}
	fullURL := base + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if loc != "" {
		req.Header.Set("Accept-Language", loc)
	}
	if withAuth && tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if cid != "" {
		req.Header.Set("X-Kanri-Client-ID", cid)
	}
	if appVer != "" {
		req.Header.Set("X-Kanri-App-Version", appVer)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}

	var env envelope
	_ = json.Unmarshal(rawResp, &env)

	if resp.StatusCode >= 400 {
		apiErr := &APIError{Status: resp.StatusCode}
		if env.Error != nil {
			apiErr.Code = env.Error.Code
			apiErr.Message = env.Error.Message
			apiErr.Params = env.Error.Params
		} else {
			apiErr.Message = strings.TrimSpace(string(rawResp))
		}
		return apiErr
	}

	if out == nil {
		return nil
	}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		return json.Unmarshal(env.Data, out)
	}
	return json.Unmarshal(rawResp, out)
}

func (c *Client) GetSiteConfig(ctx context.Context) (SiteConfig, error) {
	var out SiteConfig
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/site/config", nil, nil, &out, false)
	return out, err
}

func (c *Client) GetMe(ctx context.Context) (MeResponse, error) {
	var out MeResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/me", nil, nil, &out, true)
	return out, err
}

func (c *Client) ListSpaces(ctx context.Context) ([]Space, error) {
	all := make([]Space, 0)
	seen := make(map[string]struct{})
	const pageSize = 100
	for page := 1; page <= 20; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		var raw json.RawMessage
		if err := c.doJSON(ctx, http.MethodGet, "/api/v1/spaces", q, nil, &raw, true); err != nil {
			return nil, err
		}
		var wrapped struct {
			Items []Space `json:"items"`
		}
		var pageItems []Space
		if err := json.Unmarshal(raw, &wrapped); err == nil && wrapped.Items != nil {
			pageItems = wrapped.Items
		} else {
			if err := json.Unmarshal(raw, &pageItems); err != nil {
				return nil, err
			}
		}
		added := 0
		for _, sp := range pageItems {
			if _, ok := seen[sp.SpaceID]; ok {
				continue
			}
			seen[sp.SpaceID] = struct{}{}
			all = append(all, sp)
			added++
		}
		if len(pageItems) < pageSize || added == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) ListSpaceTree(ctx context.Context, spaceID, parentID string) ([]TreeNode, error) {
	q := url.Values{}
	if parentID != "" {
		q.Set("parentId", parentID)
	}
	var raw json.RawMessage
	path := fmt.Sprintf("/api/v1/spaces/%s/tree", url.PathEscape(spaceID))
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &raw, true); err != nil {
		return nil, err
	}
	var wrapped struct {
		Items []TreeNode `json:"items"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil && wrapped.Items != nil {
		return wrapped.Items, nil
	}
	var list []TreeNode
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (c *Client) CreateDownloadSession(ctx context.Context, spaceID, nodeID string) (DownloadSession, error) {
	var out DownloadSession
	path := fmt.Sprintf("/api/v1/spaces/%s/nodes/%s/download-session", url.PathEscape(spaceID), url.PathEscape(nodeID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, map[string]any{}, &out, true)
	return out, err
}

func (c *Client) CreateShareLink(ctx context.Context, spaceID string, req CreateShareRequest) (ShareLink, error) {
	var out ShareLink
	path := fmt.Sprintf("/api/v1/spaces/%s/shares", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, req, &out, true)
	return out, err
}

func (c *Client) CreateUploadSession(ctx context.Context, req CreateUploadRequest) (UploadSession, error) {
	var out UploadSession
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/storage/uploads", nil, req, &out, true)
	return out, err
}

func (c *Client) GetUploadSession(ctx context.Context, uploadID string) (UploadSessionDetail, error) {
	var out UploadSessionDetail
	path := fmt.Sprintf("/api/v1/storage/uploads/%s", url.PathEscape(uploadID))
	err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &out, true)
	return out, err
}

func (c *Client) PresignUploadPart(ctx context.Context, uploadID string, partNumber int) (UploadGrant, error) {
	var out UploadGrant
	path := fmt.Sprintf("/api/v1/storage/uploads/%s/parts", url.PathEscape(uploadID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, map[string]any{"partNumber": partNumber}, &out, true)
	return out, err
}

func (c *Client) AckUploadPart(ctx context.Context, uploadID string, partNumber int, etag string) error {
	path := fmt.Sprintf("/api/v1/storage/uploads/%s/parts/%d/ack", url.PathEscape(uploadID), partNumber)
	return c.doJSON(ctx, http.MethodPost, path, nil, map[string]any{"etag": etag}, nil, true)
}

func (c *Client) CompleteUploadSession(ctx context.Context, uploadID string, parts []CompletedPart) (BlobMeta, error) {
	var out BlobMeta
	body := map[string]any{}
	if len(parts) > 0 {
		body["parts"] = parts
	}
	path := fmt.Sprintf("/api/v1/storage/uploads/%s/complete", url.PathEscape(uploadID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, body, &out, true)
	return out, err
}

func (c *Client) CreateAuthSession(ctx context.Context, req CreateAuthSessionRequest) (AuthSessionCreated, error) {
	var out AuthSessionCreated
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/sync/auth/sessions", nil, req, &out, false)
	return out, err
}

func (c *Client) ExchangeAuthSession(ctx context.Context, req ExchangeAuthRequest) (AuthExchanged, error) {
	var out AuthExchanged
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/sync/auth/exchange", nil, req, &out, false)
	return out, err
}

func (c *Client) RegisterClient(ctx context.Context, req RegisterClientRequest) (SyncClient, error) {
	var out SyncClient
	cur := req
	for attempt := 0; attempt < 3; attempt++ {
		err := c.doJSON(ctx, http.MethodPost, "/api/v1/sync/clients/register", nil, cur, &out, true)
		if err == nil {
			return out, nil
		}
		ae, ok := AsAPIError(err)
		if !ok {
			return out, err
		}
		// 1. Backward compatibility with pre-ISS-038 servers enforcing DisallowUnknownFields().
		if ae.Status == http.StatusBadRequest && strings.TrimSpace(cur.InstallationID) != "" {
			cur.InstallationID = ""
			continue
		}
		// 2. Self-heal stale/revoked cached clientId on fresh re-authentication by minting a new clientId.
		if strings.TrimSpace(cur.ClientID) != "" && (ae.Status == http.StatusUnauthorized && ae.Code == "desktop.client_revoked" || ae.Status == http.StatusForbidden) {
			cur.ClientID = ""
			continue
		}
		return out, err
	}
	return out, errors.New("kanri api: register client exceeded compatibility retries")
}

func (c *Client) RevokeClient(ctx context.Context, clientID string) error {
	path := fmt.Sprintf("/api/v1/sync/clients/%s", url.PathEscape(clientID))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil, true)
}

func (c *Client) UpdateClientCursor(ctx context.Context, clientID, spaceID string, lastRev, lastACLEpoch int64) error {
	path := fmt.Sprintf("/api/v1/sync/clients/%s/cursor", url.PathEscape(clientID))
	return c.doJSON(ctx, http.MethodPut, path, nil, map[string]any{
		"spaceId":      spaceID,
		"lastRevision": lastRev,
		"lastAclEpoch": lastACLEpoch,
	}, nil, true)
}

func (c *Client) GetManifest(ctx context.Context, spaceID, cursor, rootNodeID, prefix string, limit int) (ManifestPage, error) {
	q := url.Values{}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	if rootNodeID != "" {
		q.Set("rootNodeId", rootNodeID)
	}
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out ManifestPage
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/manifest", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out, true)
	return out, err
}

func (c *Client) GetChanges(ctx context.Context, spaceID string, sinceRev, aclEpoch int64, limit int) (ChangesPage, error) {
	q := url.Values{}
	q.Set("sinceRevision", strconv.FormatInt(sinceRev, 10))
	q.Set("aclEpoch", strconv.FormatInt(aclEpoch, 10))
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out ChangesPage
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/changes", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out, true)
	return out, err
}

func (c *Client) PlanPush(ctx context.Context, spaceID string, req PlanPushRequest) (PlanPushResponse, error) {
	var out PlanPushResponse
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/plan", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, req, &out, true)
	return out, err
}

func (c *Client) CommitPush(ctx context.Context, spaceID string, req CommitPushRequest) (CommitPushResponse, error) {
	var out CommitPushResponse
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/commit", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, req, &out, true)
	return out, err
}

func (c *Client) ListBatches(ctx context.Context, spaceID string, page, pageSize int) (BatchesPage, error) {
	q := url.Values{}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		q.Set("pageSize", strconv.Itoa(pageSize))
	}
	var out BatchesPage
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/batches", url.PathEscape(spaceID))
	err := c.doJSON(ctx, http.MethodGet, path, q, nil, &out, true)
	return out, err
}

func (c *Client) RollbackBatch(ctx context.Context, spaceID, batchID string) (RollbackResult, error) {
	var out RollbackResult
	path := fmt.Sprintf("/api/v1/spaces/%s/sync/batches/%s/rollback", url.PathEscape(spaceID), url.PathEscape(batchID))
	err := c.doJSON(ctx, http.MethodPost, path, nil, map[string]any{}, &out, true)
	return out, err
}

func (c *Client) IssueRealtimeTicket(ctx context.Context, channels []string) (RealtimeTicket, error) {
	var out RealtimeTicket
	body := map[string]any{}
	if len(channels) > 0 {
		body["channels"] = channels
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/realtime/tickets", nil, body, &out, true)
	return out, err
}

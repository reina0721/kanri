package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

func New(baseURL, token string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:      strings.TrimSpace(token),
		HTTPClient: &http.Client{Timeout: timeout},
	}
}

func ExchangeClientCredentials(ctx context.Context, baseURL, clientID, clientSecret, scope string, timeout time.Duration) (string, int, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
	}
	if strings.TrimSpace(scope) != "" {
		form.Set("scope", strings.TrimSpace(scope))
	}
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/api/v1/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hc := &http.Client{Timeout: timeout}
	resp, err := hc.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", 0, fmt.Errorf("oauth token exchange failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return "", 0, errors.New("invalid oauth token response")
	}
	return tok.AccessToken, tok.ExpiresIn, nil
}

func (c *Client) DoJSON(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s %s failed (HTTP %d): %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

type Space struct {
	SpaceID     string `json:"spaceId"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (c *Client) ListSpaces(ctx context.Context) ([]Space, error) {
	var env struct {
		Data struct {
			Items []Space `json:"items"`
		} `json:"data"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, "/api/v1/spaces?pageSize=100", nil, &env); err != nil {
		return nil, err
	}
	return env.Data.Items, nil
}

type LocalFile struct {
	RelPath  string
	Data     []byte
	SHA256   string
	MIMEType string
}

func HashLocalFile(relPath string, data []byte) LocalFile {
	sum := sha256.Sum256(data)
	mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(relPath)))
	if mt == "" {
		mt = "application/octet-stream"
	}
	return LocalFile{
		RelPath:  filepath.ToSlash(strings.TrimPrefix(relPath, "/")),
		Data:     data,
		SHA256:   hex.EncodeToString(sum[:]),
		MIMEType: mt,
	}
}

type PublishSummary struct {
	SpaceID       string `json:"spaceId"`
	FilesScanned  int    `json:"filesScanned"`
	BlobsUploaded int    `json:"blobsUploaded"`
	BlobsDeduped  int    `json:"blobsDeduped"`
	PlanID        string `json:"planId,omitempty"`
	BatchID       string `json:"batchId,omitempty"`
	DryRun        bool   `json:"dryRun"`
}

func (c *Client) UploadBlob(ctx context.Context, f LocalFile) error {
	var sess struct {
		Data struct {
			AlreadyExists bool   `json:"alreadyExists"`
			UploadID      string `json:"uploadId"`
			UploadGrant   *struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"uploadGrant"`
		} `json:"data"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, "/api/v1/storage/uploads", map[string]any{
		"expectedSha256": f.SHA256,
		"sizeBytes":      len(f.Data),
		"mimeType":       f.MIMEType,
		"multipart":      false,
	}, &sess); err != nil {
		return err
	}
	if sess.Data.AlreadyExists {
		return nil
	}
	if sess.Data.UploadGrant == nil || sess.Data.UploadGrant.URL == "" {
		return errors.New("missing uploadGrant URL from server")
	}
	putURL := sess.Data.UploadGrant.URL
	if strings.HasPrefix(putURL, "/") {
		putURL = c.BaseURL + putURL
	}
	method := sess.Data.UploadGrant.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, putURL, bytes.NewReader(f.Data))
	if err != nil {
		return err
	}
	for k, v := range sess.Data.UploadGrant.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", f.MIMEType)
	}
	if strings.HasPrefix(putURL, c.BaseURL) && c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("blob upload PUT failed (HTTP %d)", resp.StatusCode)
	}
	return c.DoJSON(ctx, http.MethodPost, "/api/v1/storage/uploads/"+url.PathEscape(sess.Data.UploadID)+"/complete", map[string]any{}, nil)
}

func (c *Client) PublishFiles(ctx context.Context, spaceID, prefix string, files []LocalFile, dryRun bool) (PublishSummary, error) {
	summary := PublishSummary{SpaceID: spaceID, FilesScanned: len(files), DryRun: dryRun}
	if len(files) == 0 {
		return summary, nil
	}
	hashes := make([]string, 0, len(files))
	seen := map[string]bool{}
	for _, f := range files {
		if !seen[f.SHA256] {
			seen[f.SHA256] = true
			hashes = append(hashes, f.SHA256)
		}
	}
	var checkResp struct {
		Data struct {
			Missing []string `json:"missing"`
		} `json:"data"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, "/api/v1/storage/blobs/check", map[string]any{"hashes": hashes}, &checkResp); err != nil {
		return summary, err
	}
	missingSet := map[string]bool{}
	for _, h := range checkResp.Data.Missing {
		missingSet[h] = true
	}
	summary.BlobsDeduped = len(hashes) - len(missingSet)

	ops := make([]map[string]any, 0, len(files))
	for _, f := range files {
		rel := f.RelPath
		if pfx := strings.Trim(filepath.ToSlash(prefix), "/"); pfx != "" {
			rel = pfx + "/" + rel
		}
		ops = append(ops, map[string]any{
			"op":        "upsert_file",
			"path":      "/" + strings.TrimPrefix(rel, "/"),
			"blobHash":  f.SHA256,
			"sizeBytes": len(f.Data),
			"mimeType":  f.MIMEType,
		})
	}
	var planResp struct {
		Data struct {
			PlanID string `json:"planId"`
		} `json:"data"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, "/api/v1/spaces/"+url.PathEscape(spaceID)+"/sync/plan", map[string]any{
		"operations": ops,
	}, &planResp); err != nil {
		return summary, err
	}
	summary.PlanID = planResp.Data.PlanID
	if dryRun {
		return summary, nil
	}

	uploadedHash := map[string]bool{}
	for _, f := range files {
		if missingSet[f.SHA256] && !uploadedHash[f.SHA256] {
			if err := c.UploadBlob(ctx, f); err != nil {
				return summary, fmt.Errorf("upload %s: %w", f.RelPath, err)
			}
			uploadedHash[f.SHA256] = true
			summary.BlobsUploaded++
		}
	}
	var commitResp struct {
		Data struct {
			BatchID string `json:"batchId"`
		} `json:"data"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, "/api/v1/spaces/"+url.PathEscape(spaceID)+"/sync/commit", map[string]any{
		"planId":  summary.PlanID,
		"message": "Published via kanri-cli",
	}, &commitResp); err != nil {
		return summary, err
	}
	summary.BatchID = commitResp.Data.BatchID
	return summary, nil
}

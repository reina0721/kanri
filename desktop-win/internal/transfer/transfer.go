package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v5"
	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/winpath"
	"golang.org/x/sync/errgroup"
	"golang.org/x/time/rate"
)

// ProgressEvent reports active upload/download byte progress to the UI.
type ProgressEvent struct {
	SpaceID     string `json:"spaceId"`
	RelPath     string `json:"relPath"`
	Direction   string `json:"direction"` // "upload" | "download"
	BytesDone   int64  `json:"bytesDone"`
	BytesTotal  int64  `json:"bytesTotal"`
	Done        bool   `json:"done"`
	Error       string `json:"error,omitempty"`
}

// Manager performs resumable, bandwidth-throttled, bounded-concurrency uploads and downloads.
type Manager struct {
	client     *api.Client
	db         *state.DB
	policyFn   func() config.EffectivePolicy
	onProgress func(ProgressEvent)

	mu        sync.RWMutex
	upLimit   *rate.Limiter
	downLimit *rate.Limiter
	lastUp    int
	lastDown  int
	http      *http.Client
}

func NewManager(client *api.Client, db *state.DB, policyFn func() config.EffectivePolicy, onProgress func(ProgressEvent)) *Manager {
	return &Manager{
		client:     client,
		db:         db,
		policyFn:   policyFn,
		onProgress: onProgress,
		http: &http.Client{
			Timeout: 0, // per-request context timeouts govern large streaming transfers
		},
	}
}

func (m *Manager) effectivePolicy() config.EffectivePolicy {
	if m.policyFn != nil {
		return m.policyFn()
	}
	return config.ResolveEffective(config.DefaultUserPrefs(), config.DefaultServerPolicy())
}

func (m *Manager) uploadLimiter() *rate.Limiter {
	kbps := m.effectivePolicy().EffectiveUploadRateKbps
	m.mu.Lock()
	defer m.mu.Unlock()
	if kbps != m.lastUp {
		m.lastUp = kbps
		if kbps <= 0 {
			m.upLimit = nil
		} else {
			bps := kbps * 1024
			burst := max(bps, 64*1024)
			m.upLimit = rate.NewLimiter(rate.Limit(bps), burst)
		}
	}
	return m.upLimit
}

func (m *Manager) downloadLimiter() *rate.Limiter {
	kbps := m.effectivePolicy().EffectiveDownloadRateKbps
	m.mu.Lock()
	defer m.mu.Unlock()
	if kbps != m.lastDown {
		m.lastDown = kbps
		if kbps <= 0 {
			m.downLimit = nil
		} else {
			bps := kbps * 1024
			burst := max(bps, 64*1024)
			m.downLimit = rate.NewLimiter(rate.Limit(bps), burst)
		}
	}
	return m.downLimit
}

type throttledReader struct {
	ctx     context.Context
	r       io.Reader
	limiter *rate.Limiter
	onRead  func(n int)
}

func (t *throttledReader) Read(p []byte) (int, error) {
	if err := t.ctx.Err(); err != nil {
		return 0, err
	}
	// Cap read chunk so limiter bursts stay smooth.
	if t.limiter != nil && len(p) > 32*1024 {
		p = p[:32*1024]
	}
	n, err := t.r.Read(p)
	if n > 0 {
		if t.limiter != nil {
			if wErr := t.limiter.WaitN(t.ctx, n); wErr != nil {
				return n, wErr
			}
		}
		if t.onRead != nil {
			t.onRead(n)
		}
	}
	return n, err
}

// DownloadFile downloads a node via POST /download-session with HTTP Range resume into
// a hidden .kanri-tmp-* staging file, verifies expectedSHA256, and atomically replaces destPath.
func (m *Manager) DownloadFile(ctx context.Context, spaceID, nodeID, relPath, destPath, expectedSHA256 string, expectedSize int64) error {
	osDest := winpath.LongPath(destPath)
	if err := os.MkdirAll(filepath.Dir(osDest), 0o755); err != nil {
		return err
	}
	tmpPath := filepath.Join(filepath.Dir(osDest), ".kanri-tmp-"+sanitizeTmpName(nodeID))

	// Check existing partial staging file for Range resume.
	var resumeOffset int64
	if st, err := os.Stat(tmpPath); err == nil && !st.IsDir() {
		if expectedSize <= 0 || st.Size() < expectedSize {
			resumeOffset = st.Size()
		} else if st.Size() == expectedSize && expectedSHA256 != "" {
			if ok, _ := verifyFileHash(ctx, tmpPath, expectedSHA256); ok {
				return atomicReplace(tmpPath, osDest)
			}
			_ = os.Remove(tmpPath)
		} else {
			_ = os.Remove(tmpPath)
		}
	}

	op := func() (struct{}, error) {
		sess, err := m.client.CreateDownloadSession(ctx, spaceID, nodeID)
		if err != nil {
			if apiErr, ok := api.AsAPIError(err); ok && (apiErr.Status == 401 || apiErr.Status == 403 || apiErr.Status == 404) {
				return struct{}{}, backoff.Permanent(err)
			}
			return struct{}{}, err
		}
		dlURL := m.client.ResolveURL(sess.EffectiveURL())
		if dlURL == "" {
			return struct{}{}, backoff.Permanent(errors.New("transfer: empty download URL"))
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
		if err != nil {
			return struct{}{}, backoff.Permanent(err)
		}
		if strings.HasPrefix(dlURL, m.client.BaseURL()) && m.client.Token() != "" {
			req.Header.Set("Authorization", "Bearer "+m.client.Token())
		}
		if resumeOffset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeOffset))
		}

		resp, err := m.http.Do(req)
		if err != nil {
			return struct{}{}, err
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			resumeOffset = 0
			_ = os.Remove(tmpPath)
			return struct{}{}, errors.New("transfer: range reset")
		}
		if resp.StatusCode >= 400 {
			if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 {
				return struct{}{}, backoff.Permanent(fmt.Errorf("transfer: download failed HTTP %d", resp.StatusCode))
			}
			return struct{}{}, fmt.Errorf("transfer: download failed HTTP %d", resp.StatusCode)
		}

		openFlags := os.O_CREATE | os.O_WRONLY
		if resp.StatusCode == http.StatusPartialContent && resumeOffset > 0 {
			openFlags |= os.O_APPEND
		} else {
			resumeOffset = 0
			openFlags |= os.O_TRUNC
		}
		outFile, err := os.OpenFile(tmpPath, openFlags, 0o644)
		if err != nil {
			return struct{}{}, backoff.Permanent(err)
		}
		var written int64 = resumeOffset
		tr := &throttledReader{
			ctx:     ctx,
			r:       resp.Body,
			limiter: m.downloadLimiter(),
			onRead: func(n int) {
				written += int64(n)
				m.emitProgress(ProgressEvent{
					SpaceID:    spaceID,
					RelPath:    relPath,
					Direction:  "download",
					BytesDone:  written,
					BytesTotal: expectedSize,
				})
			},
		}
		_, copyErr := io.Copy(outFile, tr)
		closeErr := outFile.Close()
		if copyErr != nil {
			resumeOffset = written
			return struct{}{}, copyErr
		}
		if closeErr != nil {
			return struct{}{}, closeErr
		}
		return struct{}{}, nil
	}

	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 500 * time.Millisecond
	b.MaxInterval = 10 * time.Second
	if _, err := backoff.Retry(ctx, op, backoff.WithBackOff(b), backoff.WithMaxTries(4)); err != nil {
		return err
	}

	if expectedSHA256 != "" {
		ok, actual := verifyFileHash(ctx, tmpPath, expectedSHA256)
		if !ok {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("transfer: downloaded file hash mismatch (want %s, got %s)", expectedSHA256, actual)
		}
	}
	if err := atomicReplace(tmpPath, osDest); err != nil {
		return err
	}
	m.emitProgress(ProgressEvent{
		SpaceID:    spaceID,
		RelPath:    relPath,
		Direction:  "download",
		BytesDone:  expectedSize,
		BytesTotal: expectedSize,
		Done:       true,
	})
	return nil
}

// UploadBlob uploads a local file to Kanri CAS storage, choosing single PUT or resumable multipart
// dynamically based on server policy (MultipartThresholdMB, MultipartChunkSizeMB, MaxConcurrentUploads).
func (m *Manager) UploadBlob(ctx context.Context, spaceID, relPath, localPath, shaHex, mimeType string, sizeBytes int64, planGrant *api.PlanUploadGrant) error {
	pol := m.effectivePolicy()
	thresholdBytes := int64(max(pol.MultipartThresholdMB, 5)) << 20
	chunkSize := int64(max(pol.MultipartChunkSizeMB, 5)) << 20
	concurrency := max(pol.MaxConcurrentUploads, 1)

	useMultipart := sizeBytes > thresholdBytes
	if planGrant != nil && strings.EqualFold(planGrant.Mode, "multipart") {
		useMultipart = true
	}

	if !useMultipart {
		return m.uploadSingle(ctx, spaceID, relPath, localPath, shaHex, mimeType, sizeBytes, planGrant)
	}
	return m.uploadMultipart(ctx, spaceID, relPath, localPath, shaHex, mimeType, sizeBytes, chunkSize, concurrency, planGrant)
}

func (m *Manager) uploadSingle(ctx context.Context, spaceID, relPath, localPath, shaHex, mimeType string, sizeBytes int64, planGrant *api.PlanUploadGrant) error {
	var uploadID string
	var primaryGrant *api.UploadGrant
	var fallbackGrant *api.UploadGrant

	if planGrant != nil && planGrant.UploadID != "" && planGrant.URL != "" {
		uploadID = planGrant.UploadID
		primaryGrant = &api.UploadGrant{
			URL:           planGrant.URL,
			Method:        planGrant.Method,
			Headers:       planGrant.Headers,
			FallbackGrant: planGrant.FallbackGrant,
		}
		fallbackGrant = planGrant.FallbackGrant
	} else {
		sess, err := m.client.CreateUploadSession(ctx, api.CreateUploadRequest{
			ExpectedSHA256: shaHex,
			SizeBytes:      sizeBytes,
			MIMEType:       mimeType,
			Multipart:      false,
		})
		if err != nil {
			return err
		}
		if sess.AlreadyExists {
			m.emitProgress(ProgressEvent{SpaceID: spaceID, RelPath: relPath, Direction: "upload", BytesDone: sizeBytes, BytesTotal: sizeBytes, Done: true})
			return nil
		}
		uploadID = sess.UploadID
		primaryGrant = sess.UploadGrant
		fallbackGrant = sess.FallbackGrant
		if fallbackGrant == nil && primaryGrant != nil {
			fallbackGrant = primaryGrant.FallbackGrant
		}
	}

	if primaryGrant == nil || primaryGrant.URL == "" {
		return errors.New("transfer: server did not return upload grant")
	}

	err := m.putFileWithGrant(ctx, spaceID, relPath, localPath, sizeBytes, primaryGrant)
	if err != nil && fallbackGrant != nil && fallbackGrant.URL != "" {
		// Automatic S3-to-backend relay fallback (ISS-031).
		err = m.putFileWithGrant(ctx, spaceID, relPath, localPath, sizeBytes, fallbackGrant)
	}
	if err != nil {
		return err
	}

	if _, err := m.client.CompleteUploadSession(ctx, uploadID, nil); err != nil {
		return err
	}
	m.emitProgress(ProgressEvent{SpaceID: spaceID, RelPath: relPath, Direction: "upload", BytesDone: sizeBytes, BytesTotal: sizeBytes, Done: true})
	return nil
}

func (m *Manager) uploadMultipart(ctx context.Context, spaceID, relPath, localPath, shaHex, mimeType string, sizeBytes, chunkSize int64, concurrency int, planGrant *api.PlanUploadGrant) error {
	var uploadID string
	acked := make(map[int]string)

	// 1. Try resuming an existing SQLite upload checkpoint for this (spaceID, sha256)
	if m.db != nil {
		if cp, err := m.db.GetUploadCheckpoint(ctx, spaceID, shaHex); err == nil && cp.UploadID != "" && cp.TotalSize == sizeBytes {
			if detail, gErr := m.client.GetUploadSession(ctx, cp.UploadID); gErr == nil && detail.Status != "aborted" && detail.Status != "expired" {
				uploadID = cp.UploadID
				if cp.ChunkSize > 0 {
					chunkSize = cp.ChunkSize
				}
				for k, v := range cp.AckedPartsETag {
					acked[k] = v
				}
				for _, p := range detail.UploadedParts {
					acked[p.PartNumber] = p.ETag
				}
			} else {
				_ = m.db.DeleteUploadCheckpoint(ctx, spaceID, shaHex)
			}
		}
	}

	// 2. Otherwise use planGrant uploadId or create a new multipart session
	if uploadID == "" {
		if planGrant != nil && planGrant.UploadID != "" && strings.EqualFold(planGrant.Mode, "multipart") {
			uploadID = planGrant.UploadID
		} else {
			sess, err := m.client.CreateUploadSession(ctx, api.CreateUploadRequest{
				ExpectedSHA256: shaHex,
				SizeBytes:      sizeBytes,
				MIMEType:       mimeType,
				Multipart:      true,
			})
			if err != nil {
				return err
			}
			if sess.AlreadyExists {
				m.emitProgress(ProgressEvent{SpaceID: spaceID, RelPath: relPath, Direction: "upload", BytesDone: sizeBytes, BytesTotal: sizeBytes, Done: true})
				return nil
			}
			uploadID = sess.UploadID
		}
	}

	totalParts := int((sizeBytes + chunkSize - 1) / chunkSize)
	if totalParts < 1 {
		totalParts = 1
	}

	var mu sync.Mutex
	var uploadedBytes int64
	for partNo := range acked {
		uploadedBytes += partSize(sizeBytes, chunkSize, partNo)
	}

	saveCheckpoint := func() {
		if m.db == nil {
			return
		}
		mu.Lock()
		cpMap := make(map[int]string, len(acked))
		for k, v := range acked {
			cpMap[k] = v
		}
		mu.Unlock()
		_ = m.db.SaveUploadCheckpoint(ctx, state.UploadCheckpoint{
			SpaceID:        spaceID,
			BlobHash:       shaHex,
			RelPath:        relPath,
			UploadID:       uploadID,
			ChunkSize:      chunkSize,
			TotalSize:      sizeBytes,
			AckedPartsETag: cpMap,
		})
	}
	saveCheckpoint()

	eg, egCtx := errgroup.WithContext(ctx)
	eg.SetLimit(concurrency)

	for partNo := 1; partNo <= totalParts; partNo++ {
		mu.Lock()
		_, done := acked[partNo]
		mu.Unlock()
		if done {
			continue
		}
		pNum := partNo
		eg.Go(func() error {
			offset := int64(pNum-1) * chunkSize
			pSize := partSize(sizeBytes, chunkSize, pNum)
			etag, err := m.uploadOnePart(egCtx, uploadID, localPath, pNum, offset, pSize)
			if err != nil {
				return err
			}
			if err := m.client.AckUploadPart(egCtx, uploadID, pNum, etag); err != nil {
				return err
			}
			mu.Lock()
			acked[pNum] = etag
			uploadedBytes += pSize
			curBytes := uploadedBytes
			mu.Unlock()
			saveCheckpoint()
			m.emitProgress(ProgressEvent{
				SpaceID:    spaceID,
				RelPath:    relPath,
				Direction:  "upload",
				BytesDone:  curBytes,
				BytesTotal: sizeBytes,
			})
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return err
	}

	completed := make([]api.CompletedPart, 0, totalParts)
	for partNo := 1; partNo <= totalParts; partNo++ {
		completed = append(completed, api.CompletedPart{
			PartNumber: partNo,
			ETag:       acked[partNo],
		})
	}
	sort.Slice(completed, func(i, j int) bool { return completed[i].PartNumber < completed[j].PartNumber })

	if _, err := m.client.CompleteUploadSession(ctx, uploadID, completed); err != nil {
		return err
	}
	if m.db != nil {
		_ = m.db.DeleteUploadCheckpoint(ctx, spaceID, shaHex)
	}
	m.emitProgress(ProgressEvent{SpaceID: spaceID, RelPath: relPath, Direction: "upload", BytesDone: sizeBytes, BytesTotal: sizeBytes, Done: true})
	return nil
}

func (m *Manager) uploadOnePart(ctx context.Context, uploadID, localPath string, partNum int, offset, length int64) (string, error) {
	op := func() (string, error) {
		grant, err := m.client.PresignUploadPart(ctx, uploadID, partNum)
		if err != nil {
			if apiErr, ok := api.AsAPIError(err); ok && (apiErr.Status == 401 || apiErr.Status == 403 || apiErr.Status == 404) {
				return "", backoff.Permanent(err)
			}
			return "", err
		}
		f, err := os.Open(winpath.LongPath(localPath))
		if err != nil {
			return "", backoff.Permanent(err)
		}
		buf := make([]byte, length)
		_, rErr := io.ReadFull(io.NewSectionReader(f, offset, length), buf)
		_ = f.Close()
		if rErr != nil {
			return "", backoff.Permanent(rErr)
		}

		etag, putErr := m.putBytesWithGrant(ctx, buf, &grant)
		if putErr != nil && grant.FallbackGrant != nil && grant.FallbackGrant.URL != "" {
			etag, putErr = m.putBytesWithGrant(ctx, buf, grant.FallbackGrant)
		}
		if putErr != nil {
			return "", putErr
		}
		return etag, nil
	}
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 500 * time.Millisecond
	b.MaxInterval = 10 * time.Second
	return backoff.Retry(ctx, op, backoff.WithBackOff(b), backoff.WithMaxTries(4))
}

func (m *Manager) putFileWithGrant(ctx context.Context, spaceID, relPath, localPath string, sizeBytes int64, grant *api.UploadGrant) error {
	op := func() (struct{}, error) {
		f, err := os.Open(winpath.LongPath(localPath))
		if err != nil {
			return struct{}{}, backoff.Permanent(err)
		}
		defer f.Close()
		var sent int64
		tr := &throttledReader{
			ctx:     ctx,
			r:       f,
			limiter: m.uploadLimiter(),
			onRead: func(n int) {
				sent += int64(n)
				m.emitProgress(ProgressEvent{
					SpaceID:    spaceID,
					RelPath:    relPath,
					Direction:  "upload",
					BytesDone:  sent,
					BytesTotal: sizeBytes,
				})
			},
		}
		method := grant.Method
		if method == "" {
			method = http.MethodPut
		}
		targetURL := m.client.ResolveURL(grant.URL)
		var body io.Reader = tr
		if sizeBytes == 0 {
			// Pass http.NoBody so Go net/http emits explicit Content-Length: 0 rather than Transfer-Encoding: chunked.
			body = http.NoBody
		}
		req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
		if err != nil {
			return struct{}{}, backoff.Permanent(err)
		}
		req.ContentLength = sizeBytes
		for k, v := range grant.Headers {
			req.Header.Set(k, v)
		}
		if strings.HasPrefix(targetURL, m.client.BaseURL()) && m.client.Token() != "" && req.Header.Get("Authorization") == "" {
			req.Header.Set("Authorization", "Bearer "+m.client.Token())
		}
		resp, err := m.http.Do(req)
		if err != nil {
			return struct{}{}, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode >= 400 {
			if resp.StatusCode == 401 || resp.StatusCode == 403 {
				return struct{}{}, backoff.Permanent(fmt.Errorf("transfer: upload HTTP %d", resp.StatusCode))
			}
			return struct{}{}, fmt.Errorf("transfer: upload HTTP %d", resp.StatusCode)
		}
		return struct{}{}, nil
	}
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 500 * time.Millisecond
	b.MaxInterval = 10 * time.Second
	_, err := backoff.Retry(ctx, op, backoff.WithBackOff(b), backoff.WithMaxTries(4))
	return err
}

func (m *Manager) putBytesWithGrant(ctx context.Context, data []byte, grant *api.UploadGrant) (string, error) {
	method := grant.Method
	if method == "" {
		method = http.MethodPut
	}
	targetURL := m.client.ResolveURL(grant.URL)
	tr := &throttledReader{
		ctx:     ctx,
		r:       bytes.NewReader(data),
		limiter: m.uploadLimiter(),
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, tr)
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(data))
	for k, v := range grant.Headers {
		req.Header.Set(k, v)
	}
	if strings.HasPrefix(targetURL, m.client.BaseURL()) && m.client.Token() != "" && req.Header.Get("Authorization") == "" {
		req.Header.Set("Authorization", "Bearer "+m.client.Token())
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("transfer: part upload HTTP %d", resp.StatusCode)
	}
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)
	if etag == "" && len(respBody) > 0 {
		var bodyEnv struct {
			ETag string `json:"etag"`
			Data struct {
				ETag string `json:"etag"`
			} `json:"data"`
		}
		if json.Unmarshal(respBody, &bodyEnv) == nil {
			if bodyEnv.Data.ETag != "" {
				etag = strings.Trim(bodyEnv.Data.ETag, `"`)
			} else if bodyEnv.ETag != "" {
				etag = strings.Trim(bodyEnv.ETag, `"`)
			}
		}
	}
	if etag == "" {
		return "", errors.New("transfer: part upload response missing ETag")
	}
	return etag, nil
}

func (m *Manager) emitProgress(ev ProgressEvent) {
	if m.onProgress != nil {
		m.onProgress(ev)
	}
}

func partSize(total, chunk int64, partNo int) int64 {
	offset := int64(partNo-1) * chunk
	rem := total - offset
	if rem < chunk {
		return rem
	}
	return chunk
}

func sanitizeTmpName(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "blob"
	}
	return b.String()
}

func verifyFileHash(ctx context.Context, path, expected string) (bool, string) {
	f, err := os.Open(path)
	if err != nil {
		return false, ""
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 256*1024)
	for {
		if ctx.Err() != nil {
			return false, ""
		}
		n, rErr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return false, ""
		}
	}
	actual := hex.EncodeToString(h.Sum(nil))
	return strings.EqualFold(actual, expected), actual
}

func atomicReplace(tmpPath, destPath string) error {
	if err := os.Rename(tmpPath, destPath); err == nil {
		return nil
	}
	// On Windows os.Rename may fail if destPath exists and is read-only; remove and retry cleanly.
	_ = os.Remove(destPath)
	return os.Rename(tmpPath, destPath)
}

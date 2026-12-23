package s3driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

const (
	defaultRegion                = "us-east-1"
	defaultPresignTTL            = 15 * time.Minute
	defaultResponseHeaderTimeout = 180 * time.Second
	maxListKeys                  = 1000
	maxPartNumber                = int32(10000)
	maxInMemorySpoolBytes        = 4 << 20 // 4 MiB RAM cap before spilling unseekable bodies to temp file
)

type Options struct {
	Endpoint              string
	PublicBaseURL         string
	UploadMode            string // "" | "inherit" | "proxy" | "auto" | "direct"
	SSEMode               string // "" | "none" | "sse-s3" | "sse-kms"
	SSEKMSKeyID           string
	Bucket                string
	Region                string
	AccessKeyID           string
	SecretAccessKey       string
	PathStyle             bool
	ResponseHeaderTimeout time.Duration
	HTTPClient            *http.Client
	Gate                  dependency.Gate
	Clock                 clock.Source
}

type Store struct {
	bucket      string
	uploadMode  string
	sseMode     string
	sseKMSKeyID string
	client          *s3.Client
	presigner       *s3.PresignClient
	clonedTransport *http.Transport
	gate            dependency.Gate
	clock           clock.Source
}

func normalizeUploadMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "proxy", "auto", "direct":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func normalizeSSEMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "sse-s3", "aes256":
		return "sse-s3"
	case "sse-kms", "aws:kms":
		return "sse-kms"
	default:
		return ""
	}
}

func (s *Store) applySSE(setAlg func(types.ServerSideEncryption), setKey func(*string)) {
	switch s.sseMode {
	case "sse-s3":
		setAlg(types.ServerSideEncryptionAes256)
	case "sse-kms":
		setAlg(types.ServerSideEncryptionAwsKms)
		if s.sseKMSKeyID != "" {
			setKey(aws.String(s.sseKMSKeyID))
		}
	}
}

func New(opts Options) *Store {
	st := &Store{
		bucket:      strings.TrimSpace(opts.Bucket),
		uploadMode:  normalizeUploadMode(opts.UploadMode),
		sseMode:     normalizeSSEMode(opts.SSEMode),
		sseKMSKeyID: strings.TrimSpace(opts.SSEKMSKeyID),
		gate:        opts.Gate,
		clock:       opts.Clock,
	}
	if st.bucket == "" || opts.AccessKeyID == "" || opts.SecretAccessKey == "" || opts.HTTPClient == nil {
		return st
	}

	region := strings.TrimSpace(opts.Region)
	if region == "" {
		region = defaultRegion
	}

	// Clone Transport with a generous ResponseHeaderTimeout so large CompleteMultipartUpload,
	// CopyObject, and slow UploadPart calls are not aborted by the 10s shared outbound pool default.
	// Leave httpClient.Timeout unset so per-request contexts govern streaming transfer budgets.
	headerTimeout := opts.ResponseHeaderTimeout
	if headerTimeout <= 0 {
		headerTimeout = defaultResponseHeaderTimeout
	}
	rt := opts.HTTPClient.Transport
	const maxIdleConnTimeout = 30 * time.Second
	applyTimeout := func(tr *http.Transport) {
		if tr.ResponseHeaderTimeout == 0 || tr.ResponseHeaderTimeout < headerTimeout {
			tr.ResponseHeaderTimeout = headerTimeout
		}
		// Close idle pooled connections before SeaweedFS/S3/proxy idle timeouts
		// so subsequent GetObject reads do not hit stale half-closed sockets.
		if tr.IdleConnTimeout == 0 || tr.IdleConnTimeout > maxIdleConnTimeout {
			tr.IdleConnTimeout = maxIdleConnTimeout
		}
	}
	if cloner, ok := rt.(interface {
		CloneTransport(func(*http.Transport)) (http.RoundTripper, *http.Transport, bool)
	}); ok {
		if wrapped, cloned, clonedOK := cloner.CloneTransport(applyTimeout); clonedOK {
			st.clonedTransport = cloned
			rt = wrapped
		}
	} else {
		cur := rt
		for cur != nil {
			if baseTr, ok := cur.(*http.Transport); ok && baseTr != nil {
				cloned := baseTr.Clone()
				applyTimeout(cloned)
				st.clonedTransport = cloned
				rt = cloned
				break
			}
			u, ok := cur.(interface{ Unwrap() http.RoundTripper })
			if !ok {
				break
			}
			cur = u.Unwrap()
		}
	}
	httpClient := &http.Client{
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	s3Opts := s3.Options{
		Region:                     region,
		Credentials:                aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(opts.AccessKeyID, opts.SecretAccessKey, "")),
		HTTPClient:                 httpClient,
		UsePathStyle:               opts.PathStyle,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if ep := strings.TrimSpace(opts.Endpoint); ep != "" {
		s3Opts.BaseEndpoint = aws.String(ep)
	}

	client := s3.New(s3Opts)
	st.client = client
	presignClient := client
	if pub := strings.TrimRight(strings.TrimSpace(opts.PublicBaseURL), "/"); pub != "" && pub != strings.TrimRight(strings.TrimSpace(opts.Endpoint), "/") {
		pubOpts := s3Opts
		pubOpts.BaseEndpoint = aws.String(pub)
		presignClient = s3.New(pubOpts)
	}
	st.presigner = s3.NewPresignClient(presignClient)
	return st
}

func (s *Store) DriverName() string { return "s3" }

func (s *Store) UploadTransportMode() string { return s.uploadMode }

func (s *Store) Open(context.Context) error { return nil }

func (s *Store) Close() error {
	if s != nil && s.clonedTransport != nil {
		s.clonedTransport.CloseIdleConnections()
	}
	return nil
}

func (s *Store) configured() error {
	if s.client == nil || s.presigner == nil || s.bucket == "" {
		return objectstore.ErrUnavailable
	}
	return nil
}

func (s *Store) runGated(ctx context.Context, fn func(context.Context) (upstreamFailure bool, err error)) error {
	parent := ctx
	gatedCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return err
	}
	upstreamFailure := false
	defer func() {
		finish(upstreamFailure && parent.Err() == nil && !errors.Is(err, context.Canceled))
	}()
	upstreamFailure, err = fn(gatedCtx)
	return err
}

func (s *Store) PutObject(ctx context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.ObjectInfo{}, err
	}

	body, exactSize, cleanup, err := ensureSeekableBody(ctx, in.Body, in.Size)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	defer cleanup()

	input := &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(in.Key),
		Body:          body,
		ContentLength: aws.Int64(exactSize),
	}
	if ct := strings.TrimSpace(in.ContentType); ct != "" {
		input.ContentType = aws.String(ct)
	}
	if cc := strings.TrimSpace(in.CacheControl); cc != "" {
		input.CacheControl = aws.String(cc)
	}
	if len(in.Metadata) > 0 {
		input.Metadata = in.Metadata
	}
	s.applySSE(func(a types.ServerSideEncryption) { input.ServerSideEncryption = a }, func(k *string) { input.SSEKMSKeyId = k })

	var out *s3.PutObjectOutput
	err = s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.PutObject(callCtx, input)
		mapped, failed := mapS3Error("PutObject", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}

	return objectstore.ObjectInfo{
		Key:          in.Key,
		Size:         exactSize,
		ETag:         trimETag(aws.ToString(out.ETag)),
		ContentType:  strings.TrimSpace(in.ContentType),
		LastModified: clock.Now(s.clock).UTC(),
	}, nil
}

func (s *Store) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.GetOutput{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.GetOutput{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.GetOutput{}, err
	}

	input := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(in.Key),
	}
	if in.Start != nil || in.End != nil {
		rng, err := formatRangeHeader(in.Start, in.End)
		if err != nil {
			return objectstore.GetOutput{}, err
		}
		input.Range = aws.String(rng)
	}

	gatedCtx, finish, err := dependency.Begin(ctx, s.gate)
	if err != nil {
		return objectstore.GetOutput{}, err
	}
	out, callErr := s.client.GetObject(gatedCtx, input)
	if callErr != nil {
		mapped, failed := mapS3Error("GetObject", callErr)
		finish(failed && ctx.Err() == nil && !errors.Is(mapped, context.Canceled))
		return objectstore.GetOutput{}, mapped
	}

	contentLen := aws.ToInt64(out.ContentLength)
	info := objectstore.ObjectInfo{
		Key:          in.Key,
		Size:         contentLen,
		ETag:         trimETag(aws.ToString(out.ETag)),
		ContentType:  aws.ToString(out.ContentType),
		LastModified: aws.ToTime(out.LastModified).UTC(),
	}
	// Tie gate release and context cancellation to Body.Close so streaming reads are not canceled prematurely.
	body := &gatedReadCloser{
		rc:        out.Body,
		parentCtx: ctx,
		finish:    finish,
	}
	return objectstore.GetOutput{
		Body:          body,
		Info:          info,
		ContentLength: contentLen,
		ContentRange:  aws.ToString(out.ContentRange),
	}, nil
}

func (s *Store) HeadObject(ctx context.Context, key string) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.ObjectInfo{}, err
	}

	var out *s3.HeadObjectOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.HeadObject(callCtx, &s3.HeadObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    aws.String(key),
		})
		mapped, failed := mapS3Error("HeadObject", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}

	return objectstore.ObjectInfo{
		Key:          key,
		Size:         aws.ToInt64(out.ContentLength),
		ETag:         trimETag(aws.ToString(out.ETag)),
		ContentType:  aws.ToString(out.ContentType),
		LastModified: aws.ToTime(out.LastModified).UTC(),
	}, nil
}

func (s *Store) DeleteObject(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return err
	}

	return s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		_, callErr := s.client.DeleteObject(callCtx, &s3.DeleteObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    aws.String(key),
		})
		mapped, failed := mapS3Error("DeleteObject", callErr)
		if errors.Is(mapped, objectstore.ErrNotFound) {
			return false, nil
		}
		return failed, mapped
	})
}

func (s *Store) ListPrefix(ctx context.Context, prefix string, maxKeys int, continuationToken string) (objectstore.ListOutput, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ListOutput{}, err
	}
	if err := s.configured(); err != nil {
		return objectstore.ListOutput{}, err
	}
	if maxKeys <= 0 || maxKeys > maxListKeys {
		maxKeys = maxListKeys
	}

	input := &s3.ListObjectsV2Input{
		Bucket:  aws.String(s.bucket),
		MaxKeys: aws.Int32(int32(maxKeys)),
	}
	if prefix != "" {
		input.Prefix = aws.String(prefix)
	}
	if continuationToken != "" {
		input.ContinuationToken = aws.String(continuationToken)
	}

	var out *s3.ListObjectsV2Output
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.ListObjectsV2(callCtx, input)
		mapped, failed := mapS3Error("ListObjectsV2", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ListOutput{}, err
	}

	items := make([]objectstore.ObjectInfo, 0, len(out.Contents))
	for _, obj := range out.Contents {
		items = append(items, objectstore.ObjectInfo{
			Key:          aws.ToString(obj.Key),
			Size:         aws.ToInt64(obj.Size),
			ETag:         trimETag(aws.ToString(obj.ETag)),
			LastModified: aws.ToTime(obj.LastModified).UTC(),
		})
	}
	return objectstore.ListOutput{
		Objects:               items,
		NextContinuationToken: aws.ToString(out.NextContinuationToken),
		Truncated:             aws.ToBool(out.IsTruncated),
	}, nil
}

func (s *Store) PresignPut(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.PresignGrant{}, err
	}

	expires := normalizeTTL(in.Expires)
	input := &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(in.Key),
	}
	if ct := strings.TrimSpace(in.ContentType); ct != "" {
		input.ContentType = aws.String(ct)
	}
	s.applySSE(func(a types.ServerSideEncryption) { input.ServerSideEncryption = a }, func(k *string) { input.SSEKMSKeyId = k })
	req, err := s.presigner.PresignPutObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return objectstore.PresignGrant{
		URL:       req.URL,
		Method:    req.Method,
		Headers:   flattenSignedHeaders(req.SignedHeader),
		ExpiresAt: clock.Now(s.clock).UTC().Add(expires),
	}, nil
}

func (s *Store) PresignGet(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(in.Key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.PresignGrant{}, err
	}

	expires := normalizeTTL(in.Expires)
	input := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(in.Key),
	}
	if ct := strings.TrimSpace(in.ContentType); ct != "" {
		input.ResponseContentType = aws.String(ct)
	}
	if cd := strings.TrimSpace(in.ContentDisposition); cd != "" {
		input.ResponseContentDisposition = aws.String(cd)
	}
	req, err := s.presigner.PresignGetObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return objectstore.PresignGrant{
		URL:       req.URL,
		Method:    req.Method,
		Headers:   flattenSignedHeaders(req.SignedHeader),
		ExpiresAt: clock.Now(s.clock).UTC().Add(expires),
	}, nil
}

func (s *Store) InitMultipart(ctx context.Context, key, contentType string) (objectstore.MultipartInit, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.MultipartInit{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.MultipartInit{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.MultipartInit{}, err
	}

	input := &s3.CreateMultipartUploadInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}
	if ct := strings.TrimSpace(contentType); ct != "" {
		input.ContentType = aws.String(ct)
	}
	s.applySSE(func(a types.ServerSideEncryption) { input.ServerSideEncryption = a }, func(k *string) { input.SSEKMSKeyId = k })

	var out *s3.CreateMultipartUploadOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.CreateMultipartUpload(callCtx, input)
		mapped, failed := mapS3Error("InitMultipart", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.MultipartInit{}, err
	}
	return objectstore.MultipartInit{
		UploadID: aws.ToString(out.UploadId),
		Key:      key,
	}, nil
}

func (s *Store) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.PresignGrant{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.PresignGrant{}, objectstore.ErrInvalidKey
	}
	if strings.TrimSpace(uploadID) == "" || partNumber < 1 || partNumber > maxPartNumber {
		return objectstore.PresignGrant{}, errors.New("invalid multipart part parameters")
	}
	if err := s.configured(); err != nil {
		return objectstore.PresignGrant{}, err
	}

	ttl := normalizeTTL(expires)
	req, err := s.presigner.PresignUploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(s.bucket),
		Key:        aws.String(key),
		UploadId:   aws.String(uploadID),
		PartNumber: aws.Int32(partNumber),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return objectstore.PresignGrant{
		URL:       req.URL,
		Method:    req.Method,
		Headers:   flattenSignedHeaders(req.SignedHeader),
		ExpiresAt: clock.Now(s.clock).UTC().Add(ttl),
	}, nil
}

func (s *Store) CompleteMultipart(ctx context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if strings.TrimSpace(uploadID) == "" || len(parts) == 0 {
		return objectstore.ObjectInfo{}, errors.New("invalid multipart completion parameters")
	}
	if err := s.configured(); err != nil {
		return objectstore.ObjectInfo{}, err
	}

	ordered := slices.Clone(parts)
	slices.SortFunc(ordered, func(a, b objectstore.CompletedPart) int {
		if a.PartNumber < b.PartNumber {
			return -1
		}
		if a.PartNumber > b.PartNumber {
			return 1
		}
		return 0
	})
	s3Parts := make([]types.CompletedPart, 0, len(ordered))
	for i, part := range ordered {
		if part.PartNumber < 1 || part.PartNumber > maxPartNumber {
			return objectstore.ObjectInfo{}, errors.New("invalid multipart part number")
		}
		if i > 0 && ordered[i-1].PartNumber == part.PartNumber {
			return objectstore.ObjectInfo{}, errors.New("duplicate multipart part number")
		}
		etag := quoteETag(part.ETag)
		s3Parts = append(s3Parts, types.CompletedPart{
			PartNumber: aws.Int32(part.PartNumber),
			ETag:       aws.String(etag),
		})
	}

	var out *s3.CompleteMultipartUploadOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.CompleteMultipartUpload(callCtx, &s3.CompleteMultipartUploadInput{
			Bucket:   aws.String(s.bucket),
			Key:      aws.String(key),
			UploadId: aws.String(uploadID),
			MultipartUpload: &types.CompletedMultipartUpload{
				Parts: s3Parts,
			},
		})
		mapped, failed := mapS3Error("CompleteMultipart", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}

	return objectstore.ObjectInfo{
		Key:          key,
		ETag:         trimETag(aws.ToString(out.ETag)),
		LastModified: clock.Now(s.clock).UTC(),
	}, nil
}

func (s *Store) AbortMultipart(ctx context.Context, key, uploadID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !objectstore.ValidObjectKey(key) {
		return objectstore.ErrInvalidKey
	}
	if strings.TrimSpace(uploadID) == "" {
		return errors.New("invalid multipart upload id")
	}
	if err := s.configured(); err != nil {
		return err
	}

	return s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		_, callErr := s.client.AbortMultipartUpload(callCtx, &s3.AbortMultipartUploadInput{
			Bucket:   aws.String(s.bucket),
			Key:      aws.String(key),
			UploadId: aws.String(uploadID),
		})
		mapped, failed := mapS3Error("AbortMultipart", callErr)
		if errors.Is(mapped, objectstore.ErrNotFound) || errors.Is(mapped, objectstore.ErrMultipartInvalid) {
			return false, nil
		}
		return failed, mapped
	})
}

func normalizeTTL(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultPresignTTL
	}
	return d
}

func trimETag(etag string) string {
	return strings.Trim(strings.TrimSpace(etag), `"`)
}

func quoteETag(etag string) string {
	clean := trimETag(etag)
	if clean == "" {
		return ""
	}
	return `"` + clean + `"`
}

type gatedReadCloser struct {
	rc        io.ReadCloser
	parentCtx context.Context
	finish    func(bool)
	once      sync.Once
	readErr   error
}

func (g *gatedReadCloser) Read(p []byte) (int, error) {
	n, err := g.rc.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && g.readErr == nil {
		g.readErr = err
	}
	return n, err
}

func (g *gatedReadCloser) Close() error {
	err := g.rc.Close()
	g.once.Do(func() {
		if g.finish != nil {
			failed := g.readErr != nil && g.parentCtx.Err() == nil && !errors.Is(g.readErr, context.Canceled)
			g.finish(failed)
		}
	})
	return err
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ensureSeekableBody guarantees an io.ReadSeeker with an exact byte length so AWS SDK v2
// can always compute standard SigV4 payload hashes over both HTTP and HTTPS and retry safely.
// Bodies <= 4 MiB buffer in memory; larger or unknown-length streams spill to a self-cleaning temp file.
func ensureSeekableBody(ctx context.Context, body io.Reader, size int64) (io.ReadSeeker, int64, func(), error) {
	noop := func() {}
	if err := ctx.Err(); err != nil {
		return nil, 0, noop, err
	}
	if body == nil {
		return bytes.NewReader(nil), 0, noop, nil
	}
	if rs, ok := body.(io.ReadSeeker); ok {
		if size > 0 {
			return rs, size, noop, nil
		}
		if cur, err := rs.Seek(0, io.SeekCurrent); err == nil {
			if end, err := rs.Seek(0, io.SeekEnd); err == nil {
				if _, err := rs.Seek(cur, io.SeekStart); err == nil {
					return rs, end - cur, noop, nil
				}
			}
		}
	}
	src := ctxReader{ctx: ctx, r: body}
	head, err := io.ReadAll(io.LimitReader(src, maxInMemorySpoolBytes+1))
	if err != nil {
		return nil, 0, noop, err
	}
	if int64(len(head)) <= maxInMemorySpoolBytes {
		return bytes.NewReader(head), int64(len(head)), noop, nil
	}
	tmp, err := os.CreateTemp("", "kanri-s3-spool-*")
	if err != nil {
		return nil, 0, noop, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()       // Ephemeral S3 upload spool descriptor is closed after upload finishes or aborts.
		_ = os.Remove(tmpName) // Ephemeral S3 upload spool file is unreferenced outside this request.
	}
	if _, err := tmp.Write(head); err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	rest, err := io.Copy(tmp, src)
	if err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	return tmp, int64(len(head)) + rest, cleanup, nil
}

func flattenSignedHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vals := range h {
		if strings.EqualFold(k, "Host") || len(vals) == 0 {
			continue
		}
		out[k] = strings.Join(vals, ",")
	}
	return out
}

func formatRangeHeader(start, end *int64) (string, error) {
	switch {
	case start != nil && end != nil:
		if *start < 0 || *end < *start {
			return "", errors.New("invalid byte range")
		}
		return fmt.Sprintf("bytes=%d-%d", *start, *end), nil
	case start != nil:
		if *start < 0 {
			return "", errors.New("invalid byte range")
		}
		return fmt.Sprintf("bytes=%d-", *start), nil
	case end != nil:
		if *end < 0 {
			return "", errors.New("invalid byte range")
		}
		return fmt.Sprintf("bytes=0-%d", *end), nil
	default:
		return "", nil
	}
}

func mapS3Error(op string, err error) (error, bool) {
	if err == nil {
		return nil, false
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled, false
	}

	var noSuchKey *types.NoSuchKey
	var notFound *types.NotFound
	if errors.As(err, &noSuchKey) || errors.As(err, &notFound) {
		return objectstore.ErrNotFound, false
	}

	var status int
	var respErr *smithyhttp.ResponseError
	if errors.As(err, &respErr) {
		status = respErr.HTTPStatusCode()
	}

	var code, msg string
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code = strings.TrimSpace(apiErr.ErrorCode())
		msg = strings.TrimSpace(apiErr.ErrorMessage())
	}

	wrap := func(sentinel error, failed bool) (error, bool) {
		return &objectstore.StorageError{
			Sentinel:        sentinel,
			Driver:          "s3",
			Operation:       op,
			HTTPStatus:      status,
			UpstreamCode:    code,
			UpstreamMessage: msg,
			Cause:           err,
		}, failed
	}

	switch code {
	case "NoSuchKey", "NotFound":
		return objectstore.ErrNotFound, false
	case "NoSuchUpload", "InvalidPart", "InvalidPartOrder", "BadDigest", "InvalidDigest", "MalformedXML":
		return wrap(objectstore.ErrMultipartInvalid, false)
	case "EntityTooLarge", "MaxMessageLengthExceeded":
		return wrap(objectstore.ErrEntityTooLarge, false)
	case "EntityTooSmall":
		return wrap(objectstore.ErrEntityTooSmall, false)
	case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "AccountProblem", "AllAccessDisabled", "ExpiredToken", "InvalidToken":
		return wrap(objectstore.ErrAccessDenied, false)
	case "QuotaExceeded", "InsufficientStorage", "XMinioStorageFull", "StorageQuotaExceeded":
		return wrap(objectstore.ErrStorageFull, true)
	case "SlowDown", "Throttling", "ThrottlingException", "RequestLimitExceeded":
		return wrap(objectstore.ErrThrottled, true)
	case "RequestTimeout":
		return wrap(objectstore.ErrTimeout, true)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return wrap(objectstore.ErrTimeout, true)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return wrap(objectstore.ErrTimeout, true)
	}

	switch status {
	case http.StatusNotFound:
		return objectstore.ErrNotFound, false
	case http.StatusRequestEntityTooLarge:
		return wrap(objectstore.ErrEntityTooLarge, false)
	case http.StatusUnauthorized, http.StatusForbidden:
		return wrap(objectstore.ErrAccessDenied, false)
	case http.StatusInsufficientStorage:
		return wrap(objectstore.ErrStorageFull, true)
	case http.StatusTooManyRequests:
		return wrap(objectstore.ErrThrottled, true)
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return wrap(objectstore.ErrTimeout, true)
	}

	if status >= 400 && status < 500 {
		return wrap(objectstore.ErrUnavailable, false)
	}
	return wrap(transport.HTTPFailure(err, objectstore.ErrUnavailable), true)
}

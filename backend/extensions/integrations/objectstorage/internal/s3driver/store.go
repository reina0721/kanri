package s3driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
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
	defaultRegion     = "us-east-1"
	defaultPresignTTL = 15 * time.Minute
	maxListKeys       = 1000
	maxPartNumber     = int32(10000)
)

type Options struct {
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
	HTTPClient      *http.Client
	Gate            dependency.Gate
	Clock           clock.Source
}

type Store struct {
	bucket    string
	client    *s3.Client
	presigner *s3.PresignClient
	gate      dependency.Gate
	clock     clock.Source
}

func New(opts Options) *Store {
	st := &Store{
		bucket: strings.TrimSpace(opts.Bucket),
		gate:   opts.Gate,
		clock:  opts.Clock,
	}
	if st.bucket == "" || opts.AccessKeyID == "" || opts.SecretAccessKey == "" || opts.HTTPClient == nil {
		return st
	}

	region := strings.TrimSpace(opts.Region)
	if region == "" {
		region = defaultRegion
	}

	// Borrow transport and timeout without replaying signed headers or cookies across redirects.
	httpClient := &http.Client{
		Transport: opts.HTTPClient.Transport,
		Timeout:   opts.HTTPClient.Timeout,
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
	st.presigner = s3.NewPresignClient(client)
	return st
}

func (s *Store) DriverName() string { return "s3" }

func (s *Store) Open(context.Context) error { return nil }

func (s *Store) Close() error { return nil }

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

	body := in.Body
	if body == nil {
		body = bytes.NewReader(nil)
	}
	input := &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(in.Key),
		Body:   body,
	}
	if in.Size > 0 {
		input.ContentLength = aws.Int64(in.Size)
	} else if in.Body == nil {
		input.ContentLength = aws.Int64(0)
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

	var out *s3.PutObjectOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.PutObject(callCtx, input)
		mapped, failed := mapS3Error(callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}

	return objectstore.ObjectInfo{
		Key:          in.Key,
		Size:         in.Size,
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

	var out *s3.GetObjectOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.GetObject(callCtx, input)
		mapped, failed := mapS3Error(callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.GetOutput{}, err
	}

	contentLen := aws.ToInt64(out.ContentLength)
	info := objectstore.ObjectInfo{
		Key:          in.Key,
		Size:         contentLen,
		ETag:         trimETag(aws.ToString(out.ETag)),
		ContentType:  aws.ToString(out.ContentType),
		LastModified: aws.ToTime(out.LastModified).UTC(),
	}
	return objectstore.GetOutput{
		Body:          out.Body,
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
		mapped, failed := mapS3Error(callErr)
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
		mapped, failed := mapS3Error(callErr)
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
		mapped, failed := mapS3Error(callErr)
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

	var out *s3.CreateMultipartUploadOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.CreateMultipartUpload(callCtx, input)
		mapped, failed := mapS3Error(callErr)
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
		etag := strings.TrimSpace(part.ETag)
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
		mapped, failed := mapS3Error(callErr)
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
		mapped, failed := mapS3Error(callErr)
		if errors.Is(mapped, objectstore.ErrNotFound) {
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

func mapS3Error(err error) (error, bool) {
	if err == nil {
		return nil, false
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled, false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded, true
	}

	var noSuchKey *types.NoSuchKey
	var notFound *types.NotFound
	if errors.As(err, &noSuchKey) || errors.As(err, &notFound) {
		return objectstore.ErrNotFound, false
	}

	var respErr *smithyhttp.ResponseError
	if errors.As(err, &respErr) {
		status := respErr.HTTPStatusCode()
		if status == http.StatusNotFound {
			return objectstore.ErrNotFound, false
		}
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests && status != http.StatusRequestTimeout {
			return fmt.Errorf("%w: http %d", objectstore.ErrUnavailable, status), false
		}
		return transport.HTTPFailure(err, objectstore.ErrUnavailable), true
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound", "NoSuchUpload":
			return objectstore.ErrNotFound, false
		}
	}
	return transport.HTTPFailure(err, objectstore.ErrUnavailable), true
}

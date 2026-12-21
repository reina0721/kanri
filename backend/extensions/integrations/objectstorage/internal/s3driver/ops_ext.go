package s3driver

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

var (
	_ objectstore.Copier             = (*Store)(nil)
	_ objectstore.BatchDeleter       = (*Store)(nil)
	_ objectstore.MultipartLister    = (*Store)(nil)
	_ objectstore.PartUploader       = (*Store)(nil)
	_ objectstore.UploadModeProvider = (*Store)(nil)
)

// escapeCopySource percent-encodes each path segment while preserving literal '/' separators
// as required by S3 and S3-compatible engines (RustFS, MinIO, SeaweedFS, R2).
func escapeCopySource(bucket, key string) string {
	parts := strings.Split(key, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return url.PathEscape(bucket) + "/" + strings.Join(parts, "/")
}

// UploadPart streams one multipart chunk directly to S3 on behalf of a same-origin upload relay
// and returns the authoritative S3 ETag without requiring browser CORS ExposeHeaders.
func (s *Store) UploadPart(ctx context.Context, key, uploadID string, partNumber int32, body io.Reader, size int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !objectstore.ValidObjectKey(key) {
		return "", objectstore.ErrInvalidKey
	}
	if strings.TrimSpace(uploadID) == "" || partNumber < 1 || partNumber > maxPartNumber {
		return "", errors.New("invalid multipart part parameters")
	}
	if err := s.configured(); err != nil {
		return "", err
	}
	seekable, exactSize, cleanup, err := ensureSeekableBody(ctx, body, size)
	if err != nil {
		return "", err
	}
	defer cleanup()

	var out *s3.UploadPartOutput
	err = s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.UploadPart(callCtx, &s3.UploadPartInput{
			Bucket:        aws.String(s.bucket),
			Key:           aws.String(key),
			UploadId:      aws.String(uploadID),
			PartNumber:    aws.Int32(partNumber),
			Body:          seekable,
			ContentLength: aws.Int64(exactSize),
		})
		mapped, failed := mapS3Error("UploadPart", callErr)
		return failed, mapped
	})
	if err != nil {
		return "", err
	}
	return trimETag(aws.ToString(out.ETag)), nil
}

// CopyObject executes a server-side S3 CopyObject within the same bucket so staging-to-CAS
// promotion avoids re-downloading and re-uploading bytes through the application server.
func (s *Store) CopyObject(ctx context.Context, srcKey, dstKey, contentType string) (objectstore.ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if !objectstore.ValidObjectKey(srcKey) || !objectstore.ValidObjectKey(dstKey) {
		return objectstore.ObjectInfo{}, objectstore.ErrInvalidKey
	}
	if err := s.configured(); err != nil {
		return objectstore.ObjectInfo{}, err
	}
	copySource := escapeCopySource(s.bucket, srcKey)
	input := &s3.CopyObjectInput{
		Bucket:     aws.String(s.bucket),
		Key:        aws.String(dstKey),
		CopySource: aws.String(copySource),
	}
	if ct := strings.TrimSpace(contentType); ct != "" {
		input.ContentType = aws.String(ct)
		input.MetadataDirective = types.MetadataDirectiveReplace
	}
	s.applySSE(func(a types.ServerSideEncryption) { input.ServerSideEncryption = a }, func(k *string) { input.SSEKMSKeyId = k })
	var out *s3.CopyObjectOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.CopyObject(callCtx, input)
		mapped, failed := mapS3Error("CopyObject", callErr)
		return failed, mapped
	})
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	etag := ""
	lastMod := clock.Now(s.clock).UTC()
	if out != nil && out.CopyObjectResult != nil {
		etag = trimETag(aws.ToString(out.CopyObjectResult.ETag))
		if out.CopyObjectResult.LastModified != nil {
			lastMod = out.CopyObjectResult.LastModified.UTC()
		}
	}
	return objectstore.ObjectInfo{
		Key:          dstKey,
		ETag:         etag,
		ContentType:  strings.TrimSpace(contentType),
		LastModified: lastMod,
	}, nil
}

// DeleteObjects removes keys in S3 DeleteObjects batches of up to 1,000 objects per request.
func (s *Store) DeleteObjects(ctx context.Context, keys []string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := s.configured(); err != nil {
		return 0, err
	}
	valid := make([]types.ObjectIdentifier, 0, len(keys))
	for _, k := range keys {
		if objectstore.ValidObjectKey(k) {
			valid = append(valid, types.ObjectIdentifier{Key: aws.String(k)})
		}
	}
	if len(valid) == 0 {
		return 0, nil
	}
	const chunkSize = 1000
	deleted := 0
	for start := 0; start < len(valid); start += chunkSize {
		chunk := valid[start:min(start+chunkSize, len(valid))]
		var out *s3.DeleteObjectsOutput
		err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
			var callErr error
			out, callErr = s.client.DeleteObjects(callCtx, &s3.DeleteObjectsInput{
				Bucket: aws.String(s.bucket),
				Delete: &types.Delete{Objects: chunk, Quiet: aws.Bool(false)},
			})
			mapped, failed := mapS3Error("DeleteObjects", callErr)
			return failed, mapped
		})
		if err != nil {
			return deleted, err
		}
		if out != nil {
			deleted += len(out.Deleted)
		}
	}
	return deleted, nil
}

// ListIncompleteMultiparts lists uncommitted S3 multipart uploads under prefix.
func (s *Store) ListIncompleteMultiparts(ctx context.Context, prefix string, maxKeys int) ([]objectstore.IncompleteMultipart, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.configured(); err != nil {
		return nil, err
	}
	if maxKeys <= 0 || maxKeys > maxListKeys {
		maxKeys = maxListKeys
	}
	input := &s3.ListMultipartUploadsInput{
		Bucket:     aws.String(s.bucket),
		MaxUploads: aws.Int32(int32(maxKeys)),
	}
	if p := strings.TrimSpace(prefix); p != "" {
		input.Prefix = aws.String(p)
	}
	var out *s3.ListMultipartUploadsOutput
	err := s.runGated(ctx, func(callCtx context.Context) (bool, error) {
		var callErr error
		out, callErr = s.client.ListMultipartUploads(callCtx, input)
		mapped, failed := mapS3Error("ListIncompleteMultiparts", callErr)
		return failed, mapped
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, nil
	}
	res := make([]objectstore.IncompleteMultipart, 0, len(out.Uploads))
	for _, u := range out.Uploads {
		item := objectstore.IncompleteMultipart{
			Key:      aws.ToString(u.Key),
			UploadID: aws.ToString(u.UploadId),
		}
		if u.Initiated != nil {
			item.InitiatedAt = u.Initiated.UTC()
		}
		res = append(res, item)
	}
	return res, nil
}

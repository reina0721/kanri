package registry

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	blobCircuitFailureThreshold = 5
	blobCircuitOpenDuration     = 10 * time.Second
)

type blobTrafficReporter interface {
	LiveTrafficStats() storage.LiveTrafficStats
	CircuitOpen() bool
}

// observedBlobStore wraps an objectstore.Store with lock-free atomic traffic counters,
// EWMA latency tracking, and a lightweight circuit breaker while preserving optional
// capabilities (Copier, BatchDeleter) strictly when implemented by the inner driver.
type observedBlobStore struct {
	inner objectstore.Store

	ingressBytes     atomic.Int64
	egressBytes      atomic.Int64
	readOps          atomic.Int64
	writeOps         atomic.Int64
	deleteOps        atomic.Int64
	errOps           atomic.Int64
	ewmaNs           atomic.Int64
	consecFailures   atomic.Int32
	circuitOpenUntil atomic.Int64
}

type obsBlobCopierAdapter struct {
	base  *observedBlobStore
	inner objectstore.Copier
}

func (a obsBlobCopierAdapter) CopyObject(ctx context.Context, srcKey, dstKey, contentType string) (objectstore.ObjectInfo, error) {
	started := time.Now()
	info, err := a.inner.CopyObject(ctx, srcKey, dstKey, contentType)
	a.base.writeOps.Add(1)
	if err == nil && info.Size > 0 {
		a.base.ingressBytes.Add(info.Size)
	}
	a.base.recordOutcome(started, err)
	return info, err
}

type obsBlobBatchDeleterAdapter struct {
	base  *observedBlobStore
	inner objectstore.BatchDeleter
}

func (a obsBlobBatchDeleterAdapter) DeleteObjects(ctx context.Context, keys []string) (int, error) {
	started := time.Now()
	n, err := a.inner.DeleteObjects(ctx, keys)
	if n > 0 {
		a.base.deleteOps.Add(int64(n))
	} else {
		a.base.deleteOps.Add(1)
	}
	a.base.recordOutcome(started, err)
	return n, err
}

type obsBlobPartUploaderAdapter struct {
	base  *observedBlobStore
	inner objectstore.PartUploader
}

func (a obsBlobPartUploaderAdapter) UploadPart(ctx context.Context, key, uploadID string, partNumber int32, body io.Reader, size int64) (string, error) {
	started := time.Now()
	var counter *countingReader
	if body != nil {
		if rs, ok := body.(io.ReadSeeker); ok {
			crs := &countingReadSeeker{rs: rs}
			counter = &crs.countingReader
			body = crs
		} else {
			counter = &countingReader{r: body}
			body = counter
		}
	}
	etag, err := a.inner.UploadPart(ctx, key, uploadID, partNumber, body, size)
	a.base.writeOps.Add(1)
	if counter != nil && counter.n > 0 {
		a.base.ingressBytes.Add(counter.n)
	} else if err == nil && size > 0 {
		a.base.ingressBytes.Add(size)
	}
	a.base.recordOutcome(started, err)
	return etag, err
}

type obsBlobMoverAdapter struct {
	base  *observedBlobStore
	inner objectstore.Mover
}

func (a obsBlobMoverAdapter) MoveObject(ctx context.Context, srcKey, dstKey, contentType string) (objectstore.ObjectInfo, error) {
	started := time.Now()
	info, err := a.inner.MoveObject(ctx, srcKey, dstKey, contentType)
	a.base.writeOps.Add(1)
	a.base.recordOutcome(started, err)
	return info, err
}

type observedBlobWithCopier struct {
	*observedBlobStore
	obsBlobCopierAdapter
}

type observedBlobWithBatchDeleter struct {
	*observedBlobStore
	obsBlobBatchDeleterAdapter
}

type observedBlobWithCopierAndBatchDeleter struct {
	*observedBlobStore
	obsBlobCopierAdapter
	obsBlobBatchDeleterAdapter
}

type observedBlobFullS3 struct {
	*observedBlobStore
	obsBlobCopierAdapter
	obsBlobBatchDeleterAdapter
	obsBlobPartUploaderAdapter
}

type observedBlobFullLocal struct {
	*observedBlobStore
	obsBlobCopierAdapter
	obsBlobBatchDeleterAdapter
	obsBlobMoverAdapter
}

type observedBlobFullAll struct {
	*observedBlobStore
	obsBlobCopierAdapter
	obsBlobBatchDeleterAdapter
	obsBlobPartUploaderAdapter
	obsBlobMoverAdapter
}

var (
	_ objectstore.Store        = (*observedBlobStore)(nil)
	_ blobTrafficReporter      = (*observedBlobStore)(nil)
	_ objectstore.Copier       = (*observedBlobWithCopier)(nil)
	_ objectstore.BatchDeleter = (*observedBlobWithBatchDeleter)(nil)
	_ objectstore.Copier       = (*observedBlobWithCopierAndBatchDeleter)(nil)
	_ objectstore.BatchDeleter = (*observedBlobWithCopierAndBatchDeleter)(nil)
	_ objectstore.PartUploader = (*observedBlobFullS3)(nil)
	_ objectstore.Mover        = (*observedBlobFullLocal)(nil)
	_ objectstore.PartUploader = (*observedBlobFullAll)(nil)
	_ objectstore.Mover        = (*observedBlobFullAll)(nil)
)

func wrapObservedBlobStore(s objectstore.Store) objectstore.Store {
	if s == nil {
		return nil
	}
	if _, ok := unwrapObservedBlobStore(s); ok {
		return s
	}
	base := &observedBlobStore{inner: s}
	cp, hasCP := objectstore.AsCopier(s)
	bd, hasBD := objectstore.AsBatchDeleter(s)
	pu, hasPU := objectstore.AsPartUploader(s)
	mv, hasMV := objectstore.AsMover(s)
	switch {
	case hasCP && hasBD && hasPU && hasMV:
		return &observedBlobFullAll{
			observedBlobStore:          base,
			obsBlobCopierAdapter:       obsBlobCopierAdapter{base: base, inner: cp},
			obsBlobBatchDeleterAdapter: obsBlobBatchDeleterAdapter{base: base, inner: bd},
			obsBlobPartUploaderAdapter: obsBlobPartUploaderAdapter{base: base, inner: pu},
			obsBlobMoverAdapter:        obsBlobMoverAdapter{base: base, inner: mv},
		}
	case hasCP && hasBD && hasPU:
		return &observedBlobFullS3{
			observedBlobStore:          base,
			obsBlobCopierAdapter:       obsBlobCopierAdapter{base: base, inner: cp},
			obsBlobBatchDeleterAdapter: obsBlobBatchDeleterAdapter{base: base, inner: bd},
			obsBlobPartUploaderAdapter: obsBlobPartUploaderAdapter{base: base, inner: pu},
		}
	case hasCP && hasBD && hasMV:
		return &observedBlobFullLocal{
			observedBlobStore:          base,
			obsBlobCopierAdapter:       obsBlobCopierAdapter{base: base, inner: cp},
			obsBlobBatchDeleterAdapter: obsBlobBatchDeleterAdapter{base: base, inner: bd},
			obsBlobMoverAdapter:        obsBlobMoverAdapter{base: base, inner: mv},
		}
	case hasCP && hasBD:
		return &observedBlobWithCopierAndBatchDeleter{
			observedBlobStore:          base,
			obsBlobCopierAdapter:       obsBlobCopierAdapter{base: base, inner: cp},
			obsBlobBatchDeleterAdapter: obsBlobBatchDeleterAdapter{base: base, inner: bd},
		}
	case hasCP:
		return &observedBlobWithCopier{
			observedBlobStore:    base,
			obsBlobCopierAdapter: obsBlobCopierAdapter{base: base, inner: cp},
		}
	case hasBD:
		return &observedBlobWithBatchDeleter{
			observedBlobStore:          base,
			obsBlobBatchDeleterAdapter: obsBlobBatchDeleterAdapter{base: base, inner: bd},
		}
	default:
		return base
	}
}

func unwrapObservedBlobStore(s objectstore.Store) (*observedBlobStore, bool) {
	switch v := s.(type) {
	case *observedBlobStore:
		return v, true
	case *observedBlobWithCopier:
		return v.observedBlobStore, true
	case *observedBlobWithBatchDeleter:
		return v.observedBlobStore, true
	case *observedBlobWithCopierAndBatchDeleter:
		return v.observedBlobStore, true
	case *observedBlobFullS3:
		return v.observedBlobStore, true
	case *observedBlobFullLocal:
		return v.observedBlobStore, true
	case *observedBlobFullAll:
		return v.observedBlobStore, true
	default:
		return nil, false
	}
}

func (s *observedBlobStore) Unwrap() objectstore.Store { return s.inner }

func (s *observedBlobStore) recordOutcome(started time.Time, err error) {
	dur := time.Since(started).Nanoseconds()
	if dur < 0 {
		dur = 0
	}
	for {
		prev := s.ewmaNs.Load()
		var next int64
		if prev == 0 {
			next = dur
		} else {
			next = (prev*3 + dur) / 4
		}
		if s.ewmaNs.CompareAndSwap(prev, next) {
			break
		}
	}
	if err == nil {
		s.consecFailures.Store(0)
		s.circuitOpenUntil.Store(0)
		return
	}
	if errors.Is(err, objectstore.ErrNotFound) ||
		errors.Is(err, objectstore.ErrInvalidKey) ||
		errors.Is(err, objectstore.ErrEntityTooLarge) ||
		errors.Is(err, objectstore.ErrEntityTooSmall) ||
		errors.Is(err, objectstore.ErrMultipartInvalid) ||
		errors.Is(err, context.Canceled) {
		return
	}
	s.errOps.Add(1)
	if s.consecFailures.Add(1) >= blobCircuitFailureThreshold {
		s.circuitOpenUntil.Store(time.Now().Add(blobCircuitOpenDuration).UnixNano())
	}
}

func (s *observedBlobStore) CircuitOpen() bool {
	until := s.circuitOpenUntil.Load()
	return until > 0 && time.Now().UnixNano() < until
}

func (s *observedBlobStore) LiveTrafficStats() storage.LiveTrafficStats {
	state := "closed"
	if s.CircuitOpen() {
		state = "open"
	}
	return storage.LiveTrafficStats{
		IngressBytesTotal: s.ingressBytes.Load(),
		EgressBytesTotal:  s.egressBytes.Load(),
		ReadOpsTotal:      s.readOps.Load(),
		WriteOpsTotal:     s.writeOps.Load(),
		DeleteOpsTotal:    s.deleteOps.Load(),
		ErrorTotal:        s.errOps.Load(),
		EWMALatencyMs:     s.ewmaNs.Load() / int64(time.Millisecond),
		CircuitState:      state,
	}
}

func (s *observedBlobStore) DriverName() string { return s.inner.DriverName() }

func (s *observedBlobStore) PutObject(ctx context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	started := time.Now()
	var counter *countingReader
	if in.Body != nil {
		if rs, ok := in.Body.(io.ReadSeeker); ok {
			crs := &countingReadSeeker{rs: rs}
			counter = &crs.countingReader
			in.Body = crs
		} else {
			counter = &countingReader{r: in.Body}
			in.Body = counter
		}
	}
	info, err := s.inner.PutObject(ctx, in)
	s.writeOps.Add(1)
	if counter != nil && counter.n > 0 {
		s.ingressBytes.Add(counter.n)
	} else if err == nil && info.Size > 0 {
		s.ingressBytes.Add(info.Size)
	}
	s.recordOutcome(started, err)
	return info, err
}

func (s *observedBlobStore) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	started := time.Now()
	out, err := s.inner.GetObject(ctx, in)
	s.readOps.Add(1)
	s.recordOutcome(started, err)
	if err == nil && out.Body != nil {
		out.Body = &countingReadCloser{rc: out.Body, counter: &s.egressBytes}
	}
	return out, err
}

func (s *observedBlobStore) HeadObject(ctx context.Context, key string) (objectstore.ObjectInfo, error) {
	started := time.Now()
	info, err := s.inner.HeadObject(ctx, key)
	s.readOps.Add(1)
	s.recordOutcome(started, err)
	return info, err
}

func (s *observedBlobStore) DeleteObject(ctx context.Context, key string) error {
	started := time.Now()
	err := s.inner.DeleteObject(ctx, key)
	s.deleteOps.Add(1)
	s.recordOutcome(started, err)
	return err
}

func (s *observedBlobStore) ListPrefix(ctx context.Context, prefix string, maxKeys int, token string) (objectstore.ListOutput, error) {
	started := time.Now()
	out, err := s.inner.ListPrefix(ctx, prefix, maxKeys, token)
	s.readOps.Add(1)
	s.recordOutcome(started, err)
	return out, err
}

func (s *observedBlobStore) PresignPut(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	started := time.Now()
	g, err := s.inner.PresignPut(ctx, in)
	s.writeOps.Add(1)
	s.recordOutcome(started, err)
	return g, err
}

func (s *observedBlobStore) PresignGet(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	started := time.Now()
	g, err := s.inner.PresignGet(ctx, in)
	s.readOps.Add(1)
	s.recordOutcome(started, err)
	return g, err
}

func (s *observedBlobStore) InitMultipart(ctx context.Context, key, contentType string) (objectstore.MultipartInit, error) {
	started := time.Now()
	init, err := s.inner.InitMultipart(ctx, key, contentType)
	s.writeOps.Add(1)
	s.recordOutcome(started, err)
	return init, err
}

func (s *observedBlobStore) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	started := time.Now()
	g, err := s.inner.PresignUploadPart(ctx, key, uploadID, partNumber, expires)
	s.writeOps.Add(1)
	s.recordOutcome(started, err)
	return g, err
}

func (s *observedBlobStore) CompleteMultipart(ctx context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	started := time.Now()
	info, err := s.inner.CompleteMultipart(ctx, key, uploadID, parts)
	s.writeOps.Add(1)
	if err == nil && info.Size > 0 {
		s.ingressBytes.Add(info.Size)
	}
	s.recordOutcome(started, err)
	return info, err
}

func (s *observedBlobStore) AbortMultipart(ctx context.Context, key, uploadID string) error {
	started := time.Now()
	err := s.inner.AbortMultipart(ctx, key, uploadID)
	s.deleteOps.Add(1)
	s.recordOutcome(started, err)
	return err
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
	}
	return n, err
}

// countingReadSeeker preserves io.ReadSeeker for S3 SigV4 payload hashing without unnecessary spooling.
type countingReadSeeker struct {
	countingReader
	rs io.ReadSeeker
}

func (c *countingReadSeeker) Read(p []byte) (int, error) {
	n, err := c.rs.Read(p)
	if n > 0 {
		c.n += int64(n)
	}
	return n, err
}

func (c *countingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	pos, err := c.rs.Seek(offset, whence)
	if err == nil && whence == io.SeekStart && offset == 0 {
		c.n = 0
	}
	return pos, err
}

type countingReadCloser struct {
	rc      io.ReadCloser
	counter *atomic.Int64
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.rc.Read(p)
	if n > 0 {
		c.counter.Add(int64(n))
	}
	return n, err
}

func (c *countingReadCloser) Close() error { return c.rc.Close() }

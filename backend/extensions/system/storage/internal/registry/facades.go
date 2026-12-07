package registry

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

var errRateStoreDisabled = errors.New("ratestore: disabled")

func (r *Registry) DefaultCacheFacade() cache.RemoteStore { return &defaultCacheFacade{reg: r} }
func (r *Registry) DefaultRateStoreFacade() admission.DistributedStore {
	return &defaultRateFacade{reg: r}
}
func (r *Registry) DefaultBlobFacade() objectstore.Store { return &defaultBlobFacade{reg: r} }
func (r *Registry) DefaultLocalTokensFacade() objectstore.LocalTokenHandler {
	return &defaultLocalTokensFacade{reg: r}
}
func (r *Registry) DefaultBrokerFacade() realtime.Broker { return &defaultBrokerFacade{reg: r} }

type defaultCacheFacade struct{ reg *Registry }

func (f *defaultCacheFacade) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if s := f.reg.CacheRouter().For(""); s != nil {
		return s.Get(ctx, key)
	}
	return nil, false, nil
}
func (f *defaultCacheFacade) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if s := f.reg.CacheRouter().For(""); s != nil {
		return s.Set(ctx, key, value, ttl)
	}
	return nil
}
func (f *defaultCacheFacade) Delete(ctx context.Context, keys ...string) error {
	if s := f.reg.CacheRouter().For(""); s != nil {
		return s.Delete(ctx, keys...)
	}
	return nil
}

type defaultRateFacade struct{ reg *Registry }

func (f *defaultRateFacade) Allow(ctx context.Context, bucketKey string, limit int, window time.Duration) (bool, time.Duration, error) {
	if s := f.reg.resolveRateStore(); s != nil {
		return s.Allow(ctx, bucketKey, limit, window)
	}
	return true, 0, errRateStoreDisabled
}

type defaultBlobFacade struct{ reg *Registry }

func (f *defaultBlobFacade) store() (objectstore.Store, error) {
	return f.reg.BlobRouter().For("")
}
func (f *defaultBlobFacade) DriverName() string {
	if s, err := f.store(); err == nil {
		return s.DriverName()
	}
	return "unavailable"
}
func (f *defaultBlobFacade) PutObject(ctx context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	return s.PutObject(ctx, in)
}
func (f *defaultBlobFacade) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.GetOutput{}, err
	}
	return s.GetObject(ctx, in)
}
func (f *defaultBlobFacade) HeadObject(ctx context.Context, key string) (objectstore.ObjectInfo, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	return s.HeadObject(ctx, key)
}
func (f *defaultBlobFacade) DeleteObject(ctx context.Context, key string) error {
	s, err := f.store()
	if err != nil {
		return err
	}
	return s.DeleteObject(ctx, key)
}
func (f *defaultBlobFacade) ListPrefix(ctx context.Context, prefix string, maxKeys int, token string) (objectstore.ListOutput, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.ListOutput{}, err
	}
	return s.ListPrefix(ctx, prefix, maxKeys, token)
}
func (f *defaultBlobFacade) PresignPut(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return s.PresignPut(ctx, in)
}
func (f *defaultBlobFacade) PresignGet(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return s.PresignGet(ctx, in)
}
func (f *defaultBlobFacade) InitMultipart(ctx context.Context, key, contentType string) (objectstore.MultipartInit, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.MultipartInit{}, err
	}
	return s.InitMultipart(ctx, key, contentType)
}
func (f *defaultBlobFacade) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return s.PresignUploadPart(ctx, key, uploadID, partNumber, expires)
}
func (f *defaultBlobFacade) CompleteMultipart(ctx context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	s, err := f.store()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	return s.CompleteMultipart(ctx, key, uploadID, parts)
}
func (f *defaultBlobFacade) AbortMultipart(ctx context.Context, key, uploadID string) error {
	s, err := f.store()
	if err != nil {
		return err
	}
	return s.AbortMultipart(ctx, key, uploadID)
}

type defaultLocalTokensFacade struct{ reg *Registry }

func (f *defaultLocalTokensFacade) VerifyToken(token string, now time.Time) (objectstore.LocalTokenClaims, error) {
	h := f.reg.BlobRouter().LocalTokensFor("")
	if h == nil {
		return objectstore.LocalTokenClaims{}, objectstore.ErrUnavailable
	}
	return h.VerifyToken(token, now)
}
func (f *defaultLocalTokensFacade) VerifyAndWriteUpload(ctx context.Context, token string, r io.Reader, size int64) (string, int64, error) {
	h := f.reg.BlobRouter().LocalTokensFor("")
	if h == nil {
		return "", 0, objectstore.ErrUnavailable
	}
	return h.VerifyAndWriteUpload(ctx, token, r, size)
}
func (f *defaultLocalTokensFacade) VerifyDownload(token string) (string, string, string, error) {
	h := f.reg.BlobRouter().LocalTokensFor("")
	if h == nil {
		return "", "", "", objectstore.ErrUnavailable
	}
	return h.VerifyDownload(token)
}
func (f *defaultLocalTokensFacade) PutMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader) (string, error) {
	h := f.reg.BlobRouter().LocalTokensFor("")
	if h == nil {
		return "", objectstore.ErrUnavailable
	}
	return h.PutMultipartPart(ctx, key, uploadID, partNumber, r)
}

type defaultBrokerFacade struct{ reg *Registry }

func (f *defaultBrokerFacade) Publish(ctx context.Context, channel string, payload []byte) error {
	if b := f.reg.PubSubRouter().For(""); b != nil {
		return b.Publish(ctx, channel, payload)
	}
	return nil
}
func (f *defaultBrokerFacade) Subscribe(ctx context.Context, channel string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	if b := f.reg.PubSubRouter().For(""); b != nil {
		return b.Subscribe(ctx, channel, handler)
	}
	return func() {}, nil
}

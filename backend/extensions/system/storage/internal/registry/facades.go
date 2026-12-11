package registry

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"sync"
	"sync/atomic"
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
func (r *Registry) DefaultBrokerFacade() realtime.Broker { return r.brokerFacade }

type defaultCacheFacade struct{ reg *Registry }

func (f *defaultCacheFacade) Enabled() bool {
	return cache.IsActive(f.reg.CacheRouter().For(""))
}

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

var _ admission.MultiDistributedStore = (*defaultRateFacade)(nil)

func (f *defaultRateFacade) Enabled() bool {
	return f.reg.resolveRateStore() != nil
}

func (f *defaultRateFacade) Allow(ctx context.Context, bucketKey string, limit int, window time.Duration) (bool, time.Duration, error) {
	if s := f.reg.resolveRateStore(); s != nil {
		return s.Allow(ctx, bucketKey, limit, window)
	}
	return true, 0, errRateStoreDisabled
}

func (f *defaultRateFacade) AllowMulti(ctx context.Context, quotas []admission.RateQuota) (bool, time.Duration, error) {
	if s := f.reg.resolveRateStore(); s != nil {
		return admission.AllowMulti(ctx, s, quotas)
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

type trackedBrokerSub struct {
	channel      string
	handler      func(ctx context.Context, payload []byte)
	cancelInner  func()
	cancelBridge func()
	closed       bool
}

type defaultBrokerFacade struct {
	reg    *Registry
	mu     sync.Mutex
	nextID uint64
	subs   map[uint64]*trackedBrokerSub

	bridgeActive atomic.Bool
	bridgeMu     sync.RWMutex
	bridgeBroker realtime.Broker
	bridgeUntil  time.Time
	bridgeTimer  *time.Timer

	seenMu sync.Mutex
	seen   map[[32]byte]time.Time
}

func newDefaultBrokerFacade(reg *Registry) *defaultBrokerFacade {
	return &defaultBrokerFacade{
		reg:  reg,
		subs: make(map[uint64]*trackedBrokerSub),
		seen: make(map[[32]byte]time.Time),
	}
}

// Active reports whether an underlying pub/sub broker is currently open and bound.
func (f *defaultBrokerFacade) Active() bool {
	return f != nil && f.reg != nil && f.reg.PubSubRouter().For("") != nil
}

func (f *defaultBrokerFacade) deduplicate(channel string, payload []byte) bool {
	if !f.bridgeActive.Load() {
		return false
	}
	h := sha256.New()
	_, _ = h.Write([]byte(channel))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(payload)
	var key [32]byte
	h.Sum(key[:0])

	now := time.Now()
	f.seenMu.Lock()
	defer f.seenMu.Unlock()
	if exp, ok := f.seen[key]; ok && now.Before(exp) {
		return true
	}
	if len(f.seen) >= 4096 {
		for k, exp := range f.seen {
			if !now.Before(exp) {
				delete(f.seen, k)
			}
		}
		if len(f.seen) >= 4096 {
			clear(f.seen)
		}
	}
	f.seen[key] = now.Add(45 * time.Second)
	return false
}

func (f *defaultBrokerFacade) wrapHandler(channel string, handler func(ctx context.Context, payload []byte)) func(ctx context.Context, payload []byte) {
	return func(ctx context.Context, payload []byte) {
		if f.deduplicate(channel, payload) {
			return
		}
		handler(ctx, payload)
	}
}

func (f *defaultBrokerFacade) Publish(ctx context.Context, channel string, payload []byte) error {
	var err error
	if b := f.reg.PubSubRouter().For(""); b != nil {
		err = b.Publish(ctx, channel, payload)
	}
	if f.bridgeActive.Load() {
		f.bridgeMu.RLock()
		oldB := f.bridgeBroker
		until := f.bridgeUntil
		f.bridgeMu.RUnlock()
		if oldB != nil && time.Now().Before(until) {
			// Best-effort dual-publish during live PubSub bridge grace so peers switching over still receive events.
			_ = oldB.Publish(ctx, channel, payload)
		}
	}
	return err
}

func (f *defaultBrokerFacade) Subscribe(ctx context.Context, channel string, handler func(ctx context.Context, payload []byte)) (func(), error) {
	wrapped := f.wrapHandler(channel, handler)
	var cancelInner func()
	if b := f.reg.PubSubRouter().For(""); b != nil {
		unsub, err := b.Subscribe(ctx, channel, wrapped)
		if err != nil {
			return nil, err
		}
		cancelInner = unsub
	}
	var cancelBridge func()
	if f.bridgeActive.Load() {
		f.bridgeMu.RLock()
		oldB := f.bridgeBroker
		until := f.bridgeUntil
		f.bridgeMu.RUnlock()
		if oldB != nil && time.Now().Before(until) {
			if unsubOld, err := oldB.Subscribe(ctx, channel, wrapped); err == nil {
				cancelBridge = unsubOld
			}
		}
	}
	f.mu.Lock()
	f.nextID++
	id := f.nextID
	sub := &trackedBrokerSub{
		channel:      channel,
		handler:      handler,
		cancelInner:  cancelInner,
		cancelBridge: cancelBridge,
	}
	f.subs[id] = sub
	f.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			s, ok := f.subs[id]
			if ok {
				s.closed = true
				delete(f.subs, id)
			}
			f.mu.Unlock()
			if ok {
				if s.cancelInner != nil {
					s.cancelInner()
				}
				if s.cancelBridge != nil {
					s.cancelBridge()
				}
			}
		})
	}, nil
}

// BeginBridge activates a bounded dual-publish + deduplicating subscription bridge during
// a zero-restart KindPubSub switch, then tears down the superseded broker after grace elapses.
func (f *defaultBrokerFacade) BeginBridge(ctx context.Context, oldBroker, newBroker realtime.Broker, grace time.Duration, onFinish func()) {
	if f == nil || f.reg == nil {
		if onFinish != nil {
			onFinish()
		}
		return
	}
	if oldBroker == nil || newBroker == nil || oldBroker == newBroker || grace <= 0 {
		f.ResubscribeAll(ctx)
		if onFinish != nil {
			onFinish()
		}
		return
	}

	// Cancel any superseded bridge timer first.
	f.endBridgeNow()

	f.bridgeMu.Lock()
	f.bridgeBroker = oldBroker
	f.bridgeUntil = time.Now().Add(grace)
	f.bridgeActive.Store(true)
	f.bridgeMu.Unlock()

	// Subscribe every tracked listener onto the new broker while retaining its old subscription
	// inside cancelBridge during the overlap window.
	f.mu.Lock()
	snapshot := make([]*trackedBrokerSub, 0, len(f.subs))
	for _, s := range f.subs {
		snapshot = append(snapshot, s)
	}
	f.mu.Unlock()

	for _, s := range snapshot {
		f.mu.Lock()
		if s.closed {
			f.mu.Unlock()
			continue
		}
		prevCancel := s.cancelInner
		prevBridge := s.cancelBridge
		f.mu.Unlock()

		if prevBridge != nil {
			prevBridge()
		}
		unsubNew, err := newBroker.Subscribe(ctx, s.channel, f.wrapHandler(s.channel, s.handler))
		if err != nil {
			continue
		}
		f.mu.Lock()
		if s.closed {
			f.mu.Unlock()
			if unsubNew != nil {
				unsubNew()
			}
			continue
		}
		s.cancelInner = unsubNew
		s.cancelBridge = prevCancel
		f.mu.Unlock()
	}

	f.bridgeMu.Lock()
	f.bridgeTimer = time.AfterFunc(grace, func() {
		f.endBridgeNow()
		if onFinish != nil {
			onFinish()
		}
	})
	f.bridgeMu.Unlock()
}

func (f *defaultBrokerFacade) endBridgeNow() {
	if f == nil {
		return
	}
	f.bridgeMu.Lock()
	if f.bridgeTimer != nil {
		f.bridgeTimer.Stop()
		f.bridgeTimer = nil
	}
	f.bridgeBroker = nil
	f.bridgeUntil = time.Time{}
	f.bridgeActive.Store(false)
	f.bridgeMu.Unlock()

	f.mu.Lock()
	var cancels []func()
	for _, s := range f.subs {
		if s.cancelBridge != nil {
			cancels = append(cancels, s.cancelBridge)
			s.cancelBridge = nil
		}
	}
	f.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	f.seenMu.Lock()
	clear(f.seen)
	f.seenMu.Unlock()
}

// ResubscribeAll re-attaches all tracked subscriptions onto the currently active
// pub/sub broker after an in-place KindPubSub UpsertStore swap.
func (f *defaultBrokerFacade) ResubscribeAll(ctx context.Context) {
	if f == nil || f.reg == nil {
		return
	}
	f.endBridgeNow()
	b := f.reg.PubSubRouter().For("")
	f.mu.Lock()
	snapshot := make([]*trackedBrokerSub, 0, len(f.subs))
	for _, s := range f.subs {
		snapshot = append(snapshot, s)
	}
	f.mu.Unlock()

	for _, s := range snapshot {
		f.mu.Lock()
		if s.closed {
			f.mu.Unlock()
			continue
		}
		oldCancel := s.cancelInner
		s.cancelInner = nil
		f.mu.Unlock()

		if oldCancel != nil {
			oldCancel()
		}
		if b == nil {
			continue
		}
		unsub, err := b.Subscribe(ctx, s.channel, f.wrapHandler(s.channel, s.handler))
		if err != nil {
			continue
		}
		f.mu.Lock()
		if s.closed {
			f.mu.Unlock()
			if unsub != nil {
				unsub()
			}
			continue
		}
		s.cancelInner = unsub
		f.mu.Unlock()
	}
}

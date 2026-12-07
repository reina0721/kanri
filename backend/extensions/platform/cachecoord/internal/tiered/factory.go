package tiered

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

// Options configures a tiered cache Factory.
type Options struct {
	L1          hotcache.Factory
	CacheRouter cache.Router
	Remote      cache.RemoteStore
	Broker      realtime.Broker
	NodeID      string
}

type invalidationMessage struct {
	OriginNode string   `json:"originNode"`
	Keys       []string `json:"keys"`
}

// Factory implements contracts/infra/cache.TieredFactory.
type Factory struct {
	nodeID      string
	l1          hotcache.Factory
	cacheRouter cache.Router
	remote      cache.RemoteStore
	broker      realtime.Broker

	subCtx    context.Context
	subCancel context.CancelFunc

	mu     sync.Mutex
	closed bool
	unsubs []func()
}

// NewFactory creates a new L1+L2+invalidation tiered cache factory.
func NewFactory(opts Options) *Factory {
	nodeID := opts.NodeID
	if nodeID == "" {
		nodeID = generateNodeID()
	}
	subCtx, subCancel := context.WithCancel(context.Background())
	return &Factory{
		nodeID:      nodeID,
		l1:          opts.L1,
		cacheRouter: opts.CacheRouter,
		remote:      opts.Remote,
		broker:      opts.Broker,
		subCtx:      subCtx,
		subCancel:   subCancel,
	}
}

func generateNodeID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(raw[:])
}

func invalidationChannel(namespace string) string {
	return "cache:inv:" + namespace
}

// Namespace opens an isolated L1+L2 cache namespace subscribed to cross-node invalidations.
func (f *Factory) Namespace(name string, maxEntries int, defaultTTL time.Duration) (cache.TieredNamespace, error) {
	if name == "" || maxEntries <= 0 {
		return nil, hotcache.ErrInvalidSpec
	}
	var l1NS hotcache.Namespace
	if f.l1 != nil {
		var err error
		l1NS, err = f.l1.Namespace(hotcache.Spec{
			Name:       name,
			MaxEntries: maxEntries,
			DefaultTTL: defaultTTL,
		})
		if err != nil {
			return nil, err
		}
	}

	ns := &namespace{
		name:        name,
		nodeID:      f.nodeID,
		defaultTTL:  defaultTTL,
		l1:          l1NS,
		cacheRouter: f.cacheRouter,
		remote:      f.remote,
		broker:      f.broker,
	}

	if f.broker != nil && l1NS != nil {
		f.mu.Lock()
		isClosed := f.closed
		f.mu.Unlock()
		if !isClosed {
			unsub, err := f.broker.Subscribe(f.subCtx, invalidationChannel(name), ns.onInvalidation)
			if err == nil && unsub != nil {
				f.mu.Lock()
				if f.closed {
					f.mu.Unlock()
					unsub()
				} else {
					f.unsubs = append(f.unsubs, unsub)
					f.mu.Unlock()
				}
			}
		}
	}
	return ns, nil
}

// Close unsubscribes all active cross-node invalidation channels.
func (f *Factory) Close(_ context.Context) error {
	f.subCancel()
	f.mu.Lock()
	f.closed = true
	unsubs := f.unsubs
	f.unsubs = nil
	f.mu.Unlock()
	for _, unsub := range unsubs {
		unsub()
	}
	return nil
}

type namespace struct {
	name        string
	nodeID      string
	defaultTTL  time.Duration
	l1          hotcache.Namespace
	cacheRouter cache.Router
	remote      cache.RemoteStore
	broker      realtime.Broker
}

func (n *namespace) resolveRemote() cache.RemoteStore {
	if n.cacheRouter != nil {
		if st := n.cacheRouter.For(n.name); st != nil {
			return st
		}
		if st := n.cacheRouter.For(""); st != nil {
			return st
		}
	}
	return n.remote
}

func (n *namespace) remoteKey(key string) string {
	return n.name + ":" + key
}

func (n *namespace) GetOrLoad(ctx context.Context, key string, load func(context.Context) ([]byte, time.Duration, error)) ([]byte, error) {
	if n.l1 != nil {
		val, err := hotcache.GetOrLoadWithTTL(ctx, n.l1, key, func(loadCtx context.Context) ([]byte, time.Duration, error) {
			return n.loadFromL2OrOrigin(loadCtx, key, load)
		})
		if err != nil {
			return nil, err
		}
		return bytes.Clone(val), nil
	}
	val, _, err := n.loadFromL2OrOrigin(ctx, key, load)
	if err != nil {
		return nil, err
	}
	return bytes.Clone(val), nil
}

func (n *namespace) loadFromL2OrOrigin(ctx context.Context, key string, load func(context.Context) ([]byte, time.Duration, error)) ([]byte, time.Duration, error) {
	remote := n.resolveRemote()
	if remote != nil {
		if val, hit, err := remote.Get(ctx, n.remoteKey(key)); err == nil && hit {
			return bytes.Clone(val), n.defaultTTL, nil
		}
	}
	val, ttl, err := load(ctx)
	if err != nil {
		return nil, 0, err
	}
	cloned := bytes.Clone(val)
	effTTL := ttl
	if effTTL == 0 {
		effTTL = n.defaultTTL
	}
	if remote != nil && effTTL > 0 {
		// Remote backfill failure is non-fatal; L1 and the current caller still succeed.
		_ = remote.Set(ctx, n.remoteKey(key), cloned, effTTL)
	}
	return cloned, ttl, nil
}

func (n *namespace) Invalidate(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	if n.l1 != nil {
		for _, k := range keys {
			n.l1.Delete(k)
		}
	}
	var errs []error
	if remote := n.resolveRemote(); remote != nil {
		rKeys := make([]string, len(keys))
		for i, k := range keys {
			rKeys[i] = n.remoteKey(k)
		}
		if err := remote.Delete(ctx, rKeys...); err != nil {
			errs = append(errs, err)
		}
	}
	if n.broker != nil {
		raw, err := json.Marshal(invalidationMessage{
			OriginNode: n.nodeID,
			Keys:       keys,
		})
		if err != nil {
			errs = append(errs, err)
		} else if err := n.broker.Publish(ctx, invalidationChannel(n.name), raw); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (n *namespace) onInvalidation(_ context.Context, payload []byte) {
	if n.l1 == nil {
		return
	}
	var msg invalidationMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return
	}
	if msg.OriginNode == n.nodeID {
		return
	}
	for _, k := range msg.Keys {
		n.l1.Delete(k)
	}
}

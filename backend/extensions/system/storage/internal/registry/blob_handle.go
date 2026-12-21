package registry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

type blobMember struct {
	storeID string
	store   objectstore.Store
}

type blobRouteSlot struct {
	mode          string // "single_active" | "active_standby" | "read_fallback"
	primaryID     string
	primary       objectstore.Store
	primaryLocal  objectstore.LocalTokenHandler
	readFallbacks []blobMember
	syncReplicas  []blobMember
	readFailover  bool
	syncTimeout   time.Duration
}

// blobHandle provides a lock-free atomic.Pointer routing handle for one owner's object
// storage binding. In single_active mode it resolves straight to the primary store in a
// single atomic load (~1 ns) with zero allocations.
type blobHandle struct {
	ownerID string
	slot    atomic.Pointer[blobRouteSlot]
}

var _ objectstore.Store = (*blobHandle)(nil)

func newBlobHandle(ownerID string) *blobHandle {
	return &blobHandle{ownerID: ownerID}
}

func (h *blobHandle) swap(slot *blobRouteSlot) {
	h.slot.Store(slot)
}

func (h *blobHandle) PrimaryStoreID() string {
	if s := h.slot.Load(); s != nil {
		return s.primaryID
	}
	return ""
}

func (h *blobHandle) LocalTokens() objectstore.LocalTokenHandler {
	if s := h.slot.Load(); s != nil {
		return s.primaryLocal
	}
	return nil
}

// Unwrap exposes the active primary objectstore.Store so capability helpers
// (objectstore.AsCopier, AsBatchDeleter, AsVolumeStatser, AsMultipartLister)
// reach the instrumented primary store transparently.
func (h *blobHandle) Unwrap() objectstore.Store {
	if s := h.slot.Load(); s != nil {
		return s.primary
	}
	return nil
}

func (h *blobHandle) loadPrimary() (*blobRouteSlot, error) {
	s := h.slot.Load()
	if s == nil || s.primary == nil {
		return nil, objectstore.ErrUnavailable
	}
	return s, nil
}

func (h *blobHandle) DriverName() string {
	if s := h.slot.Load(); s != nil && s.primary != nil {
		return s.primary.DriverName()
	}
	return "unavailable"
}

func (h *blobHandle) PutObject(ctx context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	// Fast path: single_active or async replication (99% case, zero buffering overhead).
	if len(s.syncReplicas) == 0 {
		return s.primary.PutObject(ctx, in)
	}
	// Opt-in synchronous replication buffers body once (in RAM <= 8 MiB, else spooled to temp file)
	// and writes primary + replicas without risking OOM on large blobs.
	const spoolThreshold = 8 << 20
	var (
		rawBuf   []byte
		spool    *os.File
		bodySize int64
	)
	limited := io.LimitReader(in.Body, spoolThreshold+1)
	head, readErr := io.ReadAll(limited)
	if readErr != nil {
		return objectstore.ObjectInfo{}, readErr
	}
	if int64(len(head)) <= spoolThreshold {
		rawBuf = head
		bodySize = int64(len(head))
	} else {
		f, fErr := os.CreateTemp("", "kanri-sync-put-*")
		if fErr != nil {
			return objectstore.ObjectInfo{}, fErr
		}
		defer func() {
			// Best-effort temp spool close after dual-write put completes or returns error.
			_ = f.Close()
			// Best-effort temp spool removal; leftover temp file does not affect object store state.
			_ = os.Remove(f.Name())
		}()
		if _, wErr := f.Write(head); wErr != nil {
			return objectstore.ObjectInfo{}, wErr
		}
		rest, cErr := io.Copy(f, in.Body)
		if cErr != nil {
			return objectstore.ObjectInfo{}, cErr
		}
		spool = f
		bodySize = int64(len(head)) + rest
	}
	openReader := func() (io.Reader, error) {
		if spool != nil {
			if _, sErr := spool.Seek(0, io.SeekStart); sErr != nil {
				return nil, sErr
			}
			return spool, nil
		}
		return bytes.NewReader(rawBuf), nil
	}

	pReader, rErr := openReader()
	if rErr != nil {
		return objectstore.ObjectInfo{}, rErr
	}
	primaryIn := in
	primaryIn.Body = pReader
	primaryIn.Size = bodySize
	info, err := s.primary.PutObject(ctx, primaryIn)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	timeout := s.syncTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	for _, rep := range s.syncReplicas {
		repReader, rErr := openReader()
		if rErr != nil {
			return info, rErr
		}
		repCtx, cancel := context.WithTimeout(ctx, timeout)
		repIn := in
		repIn.Body = repReader
		repIn.Size = bodySize
		_, repErr := rep.store.PutObject(repCtx, repIn)
		cancel()
		if repErr != nil {
			return info, repErr
		}
	}
	return info, nil
}

func primaryCircuitOpen(st objectstore.Store) bool {
	if rep, ok := st.(blobTrafficReporter); ok {
		return rep.CircuitOpen()
	}
	return false
}

func (h *blobHandle) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.GetOutput{}, err
	}
	// Fast path: single_active or active_standby without failover.
	if len(s.readFallbacks) == 0 {
		return s.primary.GetObject(ctx, in)
	}
	if s.mode == "active_standby" && s.readFailover && primaryCircuitOpen(s.primary) {
		for _, fb := range s.readFallbacks {
			if out, fbErr := fb.store.GetObject(ctx, in); fbErr == nil {
				return out, nil
			}
		}
	}
	out, err := s.primary.GetObject(ctx, in)
	if err == nil {
		return out, nil
	}
	if s.mode == "read_fallback" && errors.Is(err, objectstore.ErrNotFound) {
		for _, fb := range s.readFallbacks {
			if fbOut, fbErr := fb.store.GetObject(ctx, in); fbErr == nil {
				return fbOut, nil
			}
		}
		return objectstore.GetOutput{}, err
	}
	if s.mode == "active_standby" && s.readFailover && !errors.Is(err, objectstore.ErrInvalidKey) {
		for _, fb := range s.readFallbacks {
			if fbOut, fbErr := fb.store.GetObject(ctx, in); fbErr == nil {
				return fbOut, nil
			}
		}
	}
	return objectstore.GetOutput{}, err
}

func (h *blobHandle) HeadObject(ctx context.Context, key string) (objectstore.ObjectInfo, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	if len(s.readFallbacks) == 0 {
		return s.primary.HeadObject(ctx, key)
	}
	if s.mode == "active_standby" && s.readFailover && primaryCircuitOpen(s.primary) {
		for _, fb := range s.readFallbacks {
			if info, fbErr := fb.store.HeadObject(ctx, key); fbErr == nil {
				return info, nil
			}
		}
	}
	info, err := s.primary.HeadObject(ctx, key)
	if err == nil {
		return info, nil
	}
	if s.mode == "read_fallback" && errors.Is(err, objectstore.ErrNotFound) {
		for _, fb := range s.readFallbacks {
			if fbInfo, fbErr := fb.store.HeadObject(ctx, key); fbErr == nil {
				return fbInfo, nil
			}
		}
		return objectstore.ObjectInfo{}, err
	}
	if s.mode == "active_standby" && s.readFailover && !errors.Is(err, objectstore.ErrInvalidKey) {
		for _, fb := range s.readFallbacks {
			if fbInfo, fbErr := fb.store.HeadObject(ctx, key); fbErr == nil {
				return fbInfo, nil
			}
		}
	}
	return objectstore.ObjectInfo{}, err
}

func (h *blobHandle) DeleteObject(ctx context.Context, key string) error {
	s, err := h.loadPrimary()
	if err != nil {
		return err
	}
	err = s.primary.DeleteObject(ctx, key)
	if s.mode == "read_fallback" || s.mode == "active_standby" {
		seen := make(map[string]bool, len(s.readFallbacks)+len(s.syncReplicas))
		propagate := func(members []blobMember) {
			for _, m := range members {
				if m.store == nil || seen[m.storeID] {
					continue
				}
				seen[m.storeID] = true
				if delErr := m.store.DeleteObject(ctx, key); delErr != nil && !errors.Is(delErr, objectstore.ErrNotFound) {
					slog.WarnContext(ctx, "blob standby delete propagation failed",
						"owner", h.ownerID,
						"mode", s.mode,
						"replicaStoreId", m.storeID,
						"key", key,
						"err", delErr,
					)
				}
			}
		}
		propagate(s.readFallbacks)
		if s.mode == "active_standby" {
			propagate(s.syncReplicas)
		}
	}
	return err
}

func (h *blobHandle) ListPrefix(ctx context.Context, prefix string, maxKeys int, token string) (objectstore.ListOutput, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.ListOutput{}, err
	}
	return s.primary.ListPrefix(ctx, prefix, maxKeys, token)
}

func (h *blobHandle) PresignPut(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return s.primary.PresignPut(ctx, in)
}

func (h *blobHandle) PresignGet(ctx context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	if s.mode == "active_standby" && s.readFailover && len(s.readFallbacks) > 0 {
		if primaryCircuitOpen(s.primary) {
			for _, fb := range s.readFallbacks {
				if grant, fbErr := fb.store.PresignGet(ctx, in); fbErr == nil {
					return grant, nil
				}
			}
		}
		grant, pErr := s.primary.PresignGet(ctx, in)
		if pErr == nil {
			return grant, nil
		}
		if !errors.Is(pErr, objectstore.ErrInvalidKey) {
			for _, fb := range s.readFallbacks {
				if fbGrant, fbErr := fb.store.PresignGet(ctx, in); fbErr == nil {
					return fbGrant, nil
				}
			}
		}
		return objectstore.PresignGrant{}, pErr
	}
	if s.mode == "read_fallback" && len(s.readFallbacks) > 0 {
		if _, headErr := s.primary.HeadObject(ctx, in.Key); errors.Is(headErr, objectstore.ErrNotFound) {
			for _, fb := range s.readFallbacks {
				if _, fbHeadErr := fb.store.HeadObject(ctx, in.Key); fbHeadErr == nil {
					return fb.store.PresignGet(ctx, in)
				}
			}
		}
	}
	return s.primary.PresignGet(ctx, in)
}

func (h *blobHandle) InitMultipart(ctx context.Context, key, contentType string) (objectstore.MultipartInit, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.MultipartInit{}, err
	}
	return s.primary.InitMultipart(ctx, key, contentType)
}

func (h *blobHandle) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.PresignGrant{}, err
	}
	return s.primary.PresignUploadPart(ctx, key, uploadID, partNumber, expires)
}

func (h *blobHandle) CompleteMultipart(ctx context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	s, err := h.loadPrimary()
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	info, err := s.primary.CompleteMultipart(ctx, key, uploadID, parts)
	if err != nil || len(s.syncReplicas) == 0 {
		return info, err
	}
	timeout := s.syncTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	for _, rep := range s.syncReplicas {
		repCtx, cancel := context.WithTimeout(ctx, timeout)
		getOut, gErr := s.primary.GetObject(repCtx, objectstore.GetInput{Key: key})
		if gErr != nil {
			cancel()
			return info, gErr
		}
		_, putErr := rep.store.PutObject(repCtx, objectstore.PutInput{
			Key:         key,
			Body:        getOut.Body,
			Size:        getOut.ContentLength,
			ContentType: getOut.Info.ContentType,
		})
		// Best-effort close of primary read stream after sync replica upload finishes.
		_ = getOut.Body.Close()
		cancel()
		if putErr != nil {
			return info, putErr
		}
	}
	return info, nil
}

func (h *blobHandle) AbortMultipart(ctx context.Context, key, uploadID string) error {
	s, err := h.loadPrimary()
	if err != nil {
		return err
	}
	return s.primary.AbortMultipart(ctx, key, uploadID)
}

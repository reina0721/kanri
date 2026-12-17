package mobility

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func (e *Engine) acquireBlobLeases(ctx context.Context, jobID string, storeIDs ...string) func() {
	if e.inv == nil {
		return func() {}
	}
	now := e.nowMs()
	var leaseIDs []string
	for _, sid := range storeIDs {
		sid = strings.TrimSpace(sid)
		if sid == "" {
			continue
		}
		lid := "mobility:" + jobID + ":" + sid
		if err := e.inv.AcquireMobilityLease(ctx, lid, sid, 2*time.Hour, now); err == nil {
			leaseIDs = append(leaseIDs, lid)
		}
	}
	return func() {
		relCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, lid := range leaseIDs {
			// Best-effort release of mobility GC lease when job completes or stops.
			_ = e.inv.ReleaseMobilityLease(relCtx, lid)
		}
	}
}

func waitRate(ctx context.Context, byteLimiter, iopsLimiter *rate.Limiter, nBytes int64) error {
	if iopsLimiter != nil {
		if err := iopsLimiter.Wait(ctx); err != nil {
			return err
		}
	}
	if byteLimiter != nil && nBytes > 0 {
		burst := int64(byteLimiter.Burst())
		rem := nBytes
		for rem > 0 {
			chunk := min(rem, burst)
			if err := byteLimiter.WaitN(ctx, int(chunk)); err != nil {
				return err
			}
			rem -= chunk
		}
	}
	return nil
}

func copyVerifiedBlob(ctx context.Context, src, dst objectstore.Store, info BlobInfo) (int64, error) {
	out, err := src.GetObject(ctx, objectstore.GetInput{Key: info.ObjectKey})
	if err != nil {
		return 0, err
	}
	defer func() {
		// Best-effort close of source stream after copy finishes or aborts.
		_ = out.Body.Close()
	}()
	// Stream through a SHA-256 verifier while uploading to target.
	// Using a pipe avoids buffering large objects in memory while guaranteeing integrity.
	pr, pw := io.Pipe()
	hasher := sha256.New()
	var copied int64
	copyDone := make(chan error, 1)
	go func() {
		mw := io.MultiWriter(pw, hasher)
		n, cErr := io.Copy(mw, out.Body)
		copied = n
		_ = pw.CloseWithError(cErr)
		copyDone <- cErr
	}()

	_, putErr := dst.PutObject(ctx, objectstore.PutInput{
		Key:         info.ObjectKey,
		Body:        pr,
		Size:        info.SizeBytes,
		ContentType: info.MIMEType,
	})
	// Closing pipe reader ensures producer goroutine exits even if PutObject returned early.
	_ = pr.Close()
	streamErr := <-copyDone
	if streamErr != nil {
		return 0, streamErr
	}
	if putErr != nil {
		return 0, putErr
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if actualHash != info.SHA256 {
		// Remove corrupted target write immediately so target never serves corrupt bytes.
		_ = dst.DeleteObject(ctx, info.ObjectKey)
		return 0, fmt.Errorf("sha256 mismatch on %s: expected %s got %s", info.ObjectKey, info.SHA256, actualHash)
	}
	return copied, nil
}

func (e *Engine) syncBlobsBetweenStores(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext, srcID, dstID string, srcStore, dstStore objectstore.Store, maxAgeCutoffMs int64) error {
	if e.inv == nil {
		return errors.New("mobility: blob inventory manager unavailable")
	}
	byteLimiter, iopsLimiter, _, _ := e.effectiveLimits(ctx, rec.Options)

	targetPlaced, err := e.inv.ListPlacedHashes(ctx, dstID)
	if err != nil {
		return err
	}

	rec.Status = StatusCopying
	rec.Progress.CurrentPhase = "copying"
	cursor := rec.Progress.LastCursor
	batchCounter := 0

	// rtt-guard:bounded paginated CAS delta scan with checkpointing
	for {
		if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
			return nil
		}
		blobsPage, err := e.inv.ListKnownBlobs(ctx, cursor, 200)
		if err != nil {
			return err
		}
		if len(blobsPage) == 0 {
			break
		}
		for _, b := range blobsPage {
			cursor = b.SHA256
			rec.Progress.LastCursor = cursor
			rec.Progress.CurrentItem = b.SHA256

			if maxAgeCutoffMs > 0 && b.CreatedAt > maxAgeCutoffMs {
				rec.Progress.SkippedItems++
				continue
			}
			if _, exists := targetPlaced[b.SHA256]; exists {
				rec.Progress.SkippedItems++
				continue
			}
			// Fast skip if object already exists on target with matching size.
			if head, hErr := dstStore.HeadObject(ctx, b.ObjectKey); hErr == nil && head.Size == b.SizeBytes {
				_ = e.inv.RecordPlacement(ctx, b.SHA256, dstID, b.SizeBytes, e.nowMs())
				targetPlaced[b.SHA256] = struct{}{}
				rec.Progress.SkippedItems++
				continue
			}

			if err := waitRate(ctx, byteLimiter, iopsLimiter, b.SizeBytes); err != nil {
				return err
			}
			n, copyErr := copyVerifiedBlob(ctx, srcStore, dstStore, b)
			if copyErr != nil {
				if errors.Is(copyErr, objectstore.ErrNotFound) {
					rec.Progress.SkippedItems++
					continue
				}
				rec.Progress.FailedItems++
				return copyErr
			}
			if err := e.inv.RecordPlacement(ctx, b.SHA256, dstID, n, e.nowMs()); err != nil {
				return err
			}
			targetPlaced[b.SHA256] = struct{}{}
			rec.Progress.ProcessedItems++
			rec.Progress.VerifiedItems++
			rec.Progress.ProcessedBytes += n

			if rec.Options.DeleteSourceAfter && rec.Kind == KindBlobTierRebalance {
				if delErr := srcStore.DeleteObject(ctx, b.ObjectKey); delErr == nil || errors.Is(delErr, objectstore.ErrNotFound) {
					_ = e.inv.DeletePlacement(ctx, b.SHA256, srcID)
				}
			}

			batchCounter++
			if batchCounter%25 == 0 {
				if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
					return err
				}
				if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
					return nil
				}
			}
		}
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) execBlobDeltaClone(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, rec.SourceStoreID, rec.TargetStoreID)
	defer releaseLeases()

	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	dstOpened, relDst, err := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if err != nil {
		return err
	}
	defer relDst()
	if srcOpened.Blob == nil || dstOpened.Blob == nil {
		return errors.New("mobility: blob handle unavailable on source or target")
	}

	if err := e.syncBlobsBetweenStores(ctx, rec, jobCtx, rec.SourceStoreID, rec.TargetStoreID, srcOpened.Blob, dstOpened.Blob, 0); err != nil {
		return err
	}
	// Refresh target inventory snapshot so Console immediately shows accurate target usage.
	if e.inv != nil {
		_, _ = e.inv.ScanStoreInventory(ctx, rec.TargetStoreID, dstOpened.Blob, e.nowMs())
	}
	return nil
}

func (e *Engine) execBlobOnlineMigrate(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil || e.blobGroups == nil {
		return errors.New("mobility: blob group manager unavailable")
	}
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, rec.SourceStoreID, rec.TargetStoreID)
	defer releaseLeases()

	// Save original bindings for instant rollback if needed.
	doc := e.coord.TopologyDocumentCopy()
	origRoles := doc.Roles
	origBindings := doc.Clone().Bindings
	rec.RollbackRoles = &origRoles
	rec.RollbackBindings = origBindings

	// 1. Create temporary read_fallback BlobGroup (new target primary, old source fallback) so
	//    all new writes immediately land on target while existing reads transparently fall back!
	tempGroupID := "mig-" + rec.TargetStoreID
	if len(tempGroupID) > 48 {
		tempGroupID = tempGroupID[:48]
	}
	if _, err := e.blobGroups.UpsertBlobGroup(ctx, tempGroupID, storage.BlobGroupSpec{
		Mode:             "read_fallback",
		PrimaryStoreID:   rec.TargetStoreID,
		FallbackStoreIDs: []string{rec.SourceStoreID},
	}); err != nil {
		return fmt.Errorf("create read_fallback migration group: %w", err)
	}

	nextRoles := origRoles
	nextBindings := doc.Clone().Bindings
	if len(rec.Options.Owners) == 0 {
		nextRoles.Blob = tempGroupID
	} else {
		if nextBindings == nil {
			nextBindings = map[string]storage.DomainBinding{}
		}
		for _, owner := range rec.Options.Owners {
			b := nextBindings[owner]
			b.Blob = tempGroupID
			nextBindings[owner] = b
		}
	}
	if _, err := e.manager.ApplyBindings(ctx, nextRoles, nextBindings); err != nil {
		return fmt.Errorf("activate read_fallback group: %w", err)
	}

	// 2. Backfill historical objects from source -> target.
	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	dstOpened, relDst, err := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if err != nil {
		return err
	}
	defer relDst()
	if err := e.syncBlobsBetweenStores(ctx, rec, jobCtx, rec.SourceStoreID, rec.TargetStoreID, srcOpened.Blob, dstOpened.Blob, 0); err != nil {
		return err
	}
	if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
		return nil
	}

	// 3. Final cutover directly onto TargetStoreID (zero fallback overhead) and retire temp group.
	rec.Status = StatusCuttingOver
	rec.Progress.CurrentPhase = "cutting_over"
	_ = e.saveJob(ctx, rec)

	finalRoles := origRoles
	finalBindings := doc.Clone().Bindings
	if len(rec.Options.Owners) == 0 {
		finalRoles.Blob = rec.TargetStoreID
	} else {
		if finalBindings == nil {
			finalBindings = map[string]storage.DomainBinding{}
		}
		for _, owner := range rec.Options.Owners {
			b := finalBindings[owner]
			b.Blob = rec.TargetStoreID
			finalBindings[owner] = b
		}
	}
	if _, err := e.manager.ApplyBindings(ctx, finalRoles, finalBindings); err != nil {
		return fmt.Errorf("final blob migration cutover: %w", err)
	}
	// Best-effort cleanup of temporary read_fallback group after live bindings switched off it.
	_, _ = e.blobGroups.DeleteBlobGroup(ctx, tempGroupID)
	if e.inv != nil {
		_, _ = e.inv.ScanStoreInventory(ctx, rec.TargetStoreID, dstOpened.Blob, e.nowMs())
	}
	return nil
}

func (e *Engine) execBlobReplicaSync(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	doc := e.coord.TopologyDocumentCopy()
	grp, ok := doc.ResolveBlobGroup(rec.Options.GroupID)
	if !ok {
		return fmt.Errorf("blob group %q not found", rec.Options.GroupID)
	}
	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, grp.PrimaryStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	for _, repID := range grp.ReplicaStoreIDs {
		repOpened, relRep, rErr := e.coord.OpenStoreTransient(ctx, repID)
		if rErr != nil {
			return rErr
		}
		syncErr := e.syncBlobsBetweenStores(ctx, rec, jobCtx, grp.PrimaryStoreID, repID, srcOpened.Blob, repOpened.Blob, 0)
		relRep()
		if syncErr != nil {
			return syncErr
		}
	}
	return nil
}

func (e *Engine) execBlobBitrotScrub(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil || e.inv == nil {
		return errors.New("mobility coordinator or blob inventory unavailable")
	}
	byteLimiter, iopsLimiter, _, _ := e.effectiveLimits(ctx, rec.Options)
	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	if srcOpened.Blob == nil {
		return errors.New("source blob store unavailable")
	}

	// Discover optional healthy replica peers in any BlobGroup containing SourceStoreID for self-healing.
	doc := e.coord.TopologyDocumentCopy()
	var healPeerIDs []string
	for _, grp := range doc.BlobGroups {
		members := append([]string{grp.PrimaryStoreID}, grp.ReplicaStoreIDs...)
		containsSrc := false
		for _, m := range members {
			if m == rec.SourceStoreID {
				containsSrc = true
				break
			}
		}
		if containsSrc {
			for _, m := range members {
				if m != rec.SourceStoreID {
					healPeerIDs = append(healPeerIDs, m)
				}
			}
		}
	}

	rec.Status = StatusVerifying
	rec.Progress.CurrentPhase = "scrubbing"
	cursor := rec.Progress.LastCursor

	// rtt-guard:bounded paginated bitrot scrub with checkpointing
	for {
		if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
			return nil
		}
		page, err := e.inv.ListKnownBlobs(ctx, cursor, 200)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		for _, b := range page {
			cursor = b.SHA256
			rec.Progress.LastCursor = cursor
			if err := waitRate(ctx, byteLimiter, iopsLimiter, b.SizeBytes); err != nil {
				return err
			}
			out, getErr := srcOpened.Blob.GetObject(ctx, objectstore.GetInput{Key: b.ObjectKey})
			if errors.Is(getErr, objectstore.ErrNotFound) {
				rec.Progress.SkippedItems++
				continue
			}
			if getErr != nil {
				rec.Progress.FailedItems++
				continue
			}
			hasher := sha256.New()
			n, copyErr := io.Copy(hasher, out.Body)
			// Best-effort close of scrub read stream after digest computation completed.
			_ = out.Body.Close()
			if copyErr != nil {
				rec.Progress.FailedItems++
				continue
			}
			rec.Progress.ProcessedItems++
			rec.Progress.ProcessedBytes += n
			if hex.EncodeToString(hasher.Sum(nil)) == b.SHA256 {
				rec.Progress.VerifiedItems++
				continue
			}

			// Corrupt object detected! Attempt automatic self-heal from any healthy replica peer.
			healed := false
			for _, peerID := range healPeerIDs {
				peerOpened, relPeer, pErr := e.coord.OpenStoreTransient(ctx, peerID)
				if pErr != nil || peerOpened.Blob == nil {
					if relPeer != nil {
						relPeer()
					}
					continue
				}
				peerOut, pgErr := peerOpened.Blob.GetObject(ctx, objectstore.GetInput{Key: b.ObjectKey})
				if pgErr == nil {
					spool, spErr := os.CreateTemp("", "kanri-heal-*")
					if spErr == nil {
						h := sha256.New()
						written, cErr := io.Copy(io.MultiWriter(spool, h), peerOut.Body)
						// Best-effort close of healthy replica stream after spooling recovery bytes.
						_ = peerOut.Body.Close()
						if cErr == nil && hex.EncodeToString(h.Sum(nil)) == b.SHA256 {
							if _, sErr := spool.Seek(0, io.SeekStart); sErr == nil {
								if _, putErr := srcOpened.Blob.PutObject(ctx, objectstore.PutInput{
									Key:         b.ObjectKey,
									Body:        spool,
									Size:        written,
									ContentType: b.MIMEType,
								}); putErr == nil {
									healed = true
									rec.Progress.HealedItems++
								}
							}
						}
						// Best-effort temp spool cleanup; peer body has already been verified and copied.
						_ = spool.Close()
						// Best-effort temp spool removal; leftover temp files do not affect blob integrity.
						_ = os.Remove(spool.Name())
					} else {
						// Best-effort close on failed temp spool creation; peer connection is released below.
						_ = peerOut.Body.Close()
					}
				}
				relPeer()
				if healed {
					break
				}
			}
			if !healed {
				rec.Progress.FailedItems++
				if len(rec.Progress.CorruptKeys) < 50 {
					rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, b.ObjectKey)
				}
			}
		}
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) execBlobTierRebalance(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, rec.SourceStoreID, rec.TargetStoreID)
	defer releaseLeases()

	days := rec.Options.ColdThresholdDays
	if days <= 0 {
		days = 90
	}
	cutoffMs := e.nowMs() - int64(days)*24*int64(time.Hour/time.Millisecond)

	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	dstOpened, relDst, err := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if err != nil {
		return err
	}
	defer relDst()
	if srcOpened.Blob == nil || dstOpened.Blob == nil {
		return errors.New("mobility: blob handle unavailable on source or target")
	}
	return e.syncBlobsBetweenStores(ctx, rec, jobCtx, rec.SourceStoreID, rec.TargetStoreID, srcOpened.Blob, dstOpened.Blob, cutoffMs)
}

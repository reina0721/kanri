package mobility

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var nonCASBlobPrefixes = []string{"avatars/", "previews/"}

func (e *Engine) acquireBlobLeases(ctx context.Context, jobID string, storeIDs ...string) func() {
	if e.inv == nil {
		return func() {}
	}
	now := e.nowMs()
	type heldLease struct {
		leaseID string
		storeID string
	}
	var leases []heldLease
	for _, sid := range storeIDs {
		sid = strings.TrimSpace(sid)
		if sid == "" {
			continue
		}
		lid := "mobility:" + jobID + ":" + sid
		if err := e.inv.AcquireMobilityLease(ctx, lid, sid, 2*time.Hour, now); err == nil {
			leases = append(leases, heldLease{leaseID: lid, storeID: sid})
		}
	}
	if len(leases) == 0 {
		return func() {}
	}

	// Renew leases every 15 minutes so multi-hour migrations never expire their 2h GC protection.
	hbCtx, hbCancel := context.WithCancel(context.Background())
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				renewAt := e.nowMs()
				for _, l := range leases {
					// Best-effort lease heartbeat renewal; final release cleans up on job exit.
					_ = e.inv.AcquireMobilityLease(hbCtx, l.leaseID, l.storeID, 2*time.Hour, renewAt)
				}
			}
		}
	}()

	return func() {
		hbCancel()
		hbWG.Wait()
		relCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, l := range leases {
			// Best-effort release of mobility GC lease when job completes or stops.
			_ = e.inv.ReleaseMobilityLease(relCtx, l.leaseID)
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

func copyRawObject(ctx context.Context, src, dst objectstore.Store, obj objectstore.ObjectInfo) (int64, error) {
	out, err := src.GetObject(ctx, objectstore.GetInput{Key: obj.Key})
	if err != nil {
		return 0, err
	}
	defer func() {
		// Best-effort close of raw source stream after copy finishes or aborts.
		_ = out.Body.Close()
	}()
	size := obj.Size
	if size <= 0 && out.ContentLength > 0 {
		size = out.ContentLength
	}
	pr, pw := io.Pipe()
	var copied int64
	copyDone := make(chan error, 1)
	go func() {
		n, cErr := io.Copy(pw, out.Body)
		copied = n
		// Signal EOF/error to PutObject reader; pipe writer close error is non-actionable.
		_ = pw.CloseWithError(cErr)
		copyDone <- cErr
	}()
	_, putErr := dst.PutObject(ctx, objectstore.PutInput{
		Key:         obj.Key,
		Body:        pr,
		Size:        size,
		ContentType: out.Info.ContentType,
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
	return copied, nil
}

func (e *Engine) syncBlobsBetweenStores(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext, srcID, dstID string, srcStore, dstStore objectstore.Store, maxAgeCutoffMs int64) error {
	_, err := e.syncBlobsWithCursor(ctx, rec, jobCtx, srcID, dstID, srcStore, dstStore, maxAgeCutoffMs, rec.Progress.LastCursor, func(sha string) string {
		return sha
	})
	return err
}

func (e *Engine) syncBlobsWithCursor(
	ctx context.Context,
	rec *JobRecord,
	jobCtx jobs.JobContext,
	srcID, dstID string,
	srcStore, dstStore objectstore.Store,
	maxAgeCutoffMs int64,
	startCursor string,
	formatCursor func(sha string) string,
) (stopped bool, err error) {
	if e.inv == nil {
		return false, errors.New("mobility: blob inventory manager unavailable")
	}
	byteLimiter, iopsLimiter, conc, _ := e.effectiveLimits(ctx, rec.Options)

	targetPlaced, err := e.inv.ListPlacedHashes(ctx, dstID)
	if err != nil {
		return false, err
	}

	rec.Status = StatusCopying
	rec.Progress.CurrentPhase = "copying"
	if err := e.saveJob(ctx, rec); err != nil {
		return false, err
	}

	cursor := startCursor
	workers := max(conc, 1)

	// rtt-guard:bounded paginated CAS delta scan with checkpointing
	for {
		if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
			return false, sigErr
		} else if sig == StatusPaused || sig == StatusCancelled {
			return true, nil
		}
		blobsPage, err := e.inv.ListKnownBlobs(ctx, cursor, 200)
		if err != nil {
			return false, err
		}
		if len(blobsPage) == 0 {
			break
		}

		pageCtx, cancelPage := context.WithCancel(ctx)
		itemCh := make(chan BlobInfo, len(blobsPage))
		for _, b := range blobsPage {
			itemCh <- b
		}
		close(itemCh)

		var (
			mu          sync.Mutex
			firstErr    error
			pageStopped bool
			wg          sync.WaitGroup
		)
		pageWorkers := min(workers, len(blobsPage))
		for range pageWorkers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for b := range itemCh {
					if pageCtx.Err() != nil {
						return
					}
					if maxAgeCutoffMs > 0 && b.CreatedAt > maxAgeCutoffMs {
						mu.Lock()
						rec.Progress.SkippedItems++
						mu.Unlock()
						continue
					}
					mu.Lock()
					_, exists := targetPlaced[b.SHA256]
					mu.Unlock()
					if exists {
						mu.Lock()
						rec.Progress.SkippedItems++
						mu.Unlock()
						continue
					}
					// Fast skip if object already exists on target with matching size.
					if head, hErr := dstStore.HeadObject(pageCtx, b.ObjectKey); hErr == nil && head.Size == b.SizeBytes {
						_ = e.inv.RecordPlacement(pageCtx, b.SHA256, dstID, b.SizeBytes, e.nowMs())
						mu.Lock()
						targetPlaced[b.SHA256] = struct{}{}
						rec.Progress.SkippedItems++
						mu.Unlock()
						continue
					}

					if err := waitRate(pageCtx, byteLimiter, iopsLimiter, b.SizeBytes); err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = err
						}
						mu.Unlock()
						cancelPage()
						return
					}
					n, copyErr := copyVerifiedBlob(pageCtx, srcStore, dstStore, b)
					if copyErr != nil {
						if errors.Is(copyErr, objectstore.ErrNotFound) {
							mu.Lock()
							rec.Progress.SkippedItems++
							mu.Unlock()
							continue
						}
						mu.Lock()
						rec.Progress.FailedItems++
						if firstErr == nil {
							firstErr = copyErr
						}
						mu.Unlock()
						cancelPage()
						return
					}
					if err := e.inv.RecordPlacement(pageCtx, b.SHA256, dstID, n, e.nowMs()); err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = err
						}
						mu.Unlock()
						cancelPage()
						return
					}

					mu.Lock()
					targetPlaced[b.SHA256] = struct{}{}
					rec.Progress.ProcessedItems++
					rec.Progress.VerifiedItems++
					rec.Progress.ProcessedBytes += n
					rec.Progress.CurrentItem = b.SHA256
					mu.Unlock()

					if rec.Options.DeleteSourceAfter && rec.Kind == KindBlobTierRebalance {
						if delErr := srcStore.DeleteObject(pageCtx, b.ObjectKey); delErr == nil || errors.Is(delErr, objectstore.ErrNotFound) {
							_ = e.inv.DeletePlacement(pageCtx, b.SHA256, srcID)
						}
					}

					if sig, sigErr := e.checkControlSignal(pageCtx, rec.JobID); sigErr != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = sigErr
						}
						mu.Unlock()
						cancelPage()
						return
					} else if sig == StatusPaused || sig == StatusCancelled {
						mu.Lock()
						pageStopped = true
						mu.Unlock()
						cancelPage()
						return
					}
				}
			}()
		}
		wg.Wait()
		cancelPage()

		if pageStopped {
			return true, nil
		}
		if firstErr != nil {
			return false, firstErr
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		cursor = blobsPage[len(blobsPage)-1].SHA256
		rec.Progress.LastCursor = formatCursor(cursor)
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (e *Engine) syncNonCASPrefixes(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext, srcStore, dstStore objectstore.Store) (bool, error) {
	byteLimiter, iopsLimiter, conc, _ := e.effectiveLimits(ctx, rec.Options)
	workers := max(conc, 1)

	for _, prefix := range nonCASBlobPrefixes {
		token := ""
		// rtt-guard:bounded paginated non-CAS prefix copy (avatars/, previews/)
		for {
			if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
				return false, sigErr
			} else if sig == StatusPaused || sig == StatusCancelled {
				return true, nil
			}
			listed, err := srcStore.ListPrefix(ctx, prefix, 200, token)
			if err != nil {
				return false, fmt.Errorf("list prefix %s: %w", prefix, err)
			}
			if len(listed.Objects) > 0 {
				pageCtx, cancelPage := context.WithCancel(ctx)
				ch := make(chan objectstore.ObjectInfo, len(listed.Objects))
				for _, obj := range listed.Objects {
					ch <- obj
				}
				close(ch)

				var (
					mu       sync.Mutex
					firstErr error
					wg       sync.WaitGroup
				)
				for range min(workers, len(listed.Objects)) {
					wg.Add(1)
					go func() {
						defer wg.Done()
						for obj := range ch {
							if pageCtx.Err() != nil {
								return
							}
							if head, hErr := dstStore.HeadObject(pageCtx, obj.Key); hErr == nil && head.Size == obj.Size {
								mu.Lock()
								rec.Progress.SkippedItems++
								mu.Unlock()
								continue
							}
							if err := waitRate(pageCtx, byteLimiter, iopsLimiter, obj.Size); err != nil {
								mu.Lock()
								if firstErr == nil {
									firstErr = err
								}
								mu.Unlock()
								cancelPage()
								return
							}
							n, copyErr := copyRawObject(pageCtx, srcStore, dstStore, obj)
							if copyErr != nil {
								if errors.Is(copyErr, objectstore.ErrNotFound) {
									mu.Lock()
									rec.Progress.SkippedItems++
									mu.Unlock()
									continue
								}
								mu.Lock()
								rec.Progress.FailedItems++
								if firstErr == nil {
									firstErr = copyErr
								}
								mu.Unlock()
								cancelPage()
								return
							}
							mu.Lock()
							rec.Progress.ProcessedItems++
							rec.Progress.VerifiedItems++
							rec.Progress.ProcessedBytes += n
							rec.Progress.CurrentItem = obj.Key
							mu.Unlock()
						}
					}()
				}
				wg.Wait()
				cancelPage()
				if firstErr != nil {
					return false, firstErr
				}
				if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
					return false, err
				}
			}
			if !listed.Truncated || listed.NextContinuationToken == "" {
				break
			}
			token = listed.NextContinuationToken
		}
	}
	return false, nil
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
	if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
		return sigErr
	} else if sig == StatusPaused || sig == StatusCancelled {
		return nil
	}
	if stopped, err := e.syncNonCASPrefixes(ctx, rec, jobCtx, srcOpened.Blob, dstOpened.Blob); err != nil {
		return err
	} else if stopped {
		return nil
	}
	// Refresh target inventory snapshot so Console immediately shows accurate target usage.
	if e.inv != nil {
		_, _ = e.inv.ScanStoreInventory(ctx, rec.TargetStoreID, dstOpened.Blob, e.nowMs())
	}
	return nil
}

func tempBlobMigrationGroupID(targetStoreID string) string {
	tempGroupID := "mig-" + targetStoreID
	if len(tempGroupID) > 48 {
		tempGroupID = tempGroupID[:48]
	}
	return tempGroupID
}

func (e *Engine) execBlobOnlineMigrate(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil || e.blobGroups == nil {
		return errors.New("mobility: blob group manager unavailable")
	}
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, rec.SourceStoreID, rec.TargetStoreID)
	defer releaseLeases()

	tempGroupID := tempBlobMigrationGroupID(rec.TargetStoreID)

	// Save original bindings ONCE for instant rollback (never overwrite with temporary mig-* group on resume).
	doc := e.coord.TopologyDocumentCopy()
	if rec.RollbackRoles == nil {
		origRoles := doc.Roles
		origBindings := doc.Clone().Bindings
		if origRoles.Blob == tempGroupID {
			origRoles.Blob = rec.SourceStoreID
		}
		for owner, b := range origBindings {
			if b.Blob == tempGroupID {
				b.Blob = rec.SourceStoreID
				origBindings[owner] = b
			}
		}
		rec.RollbackRoles = &origRoles
		rec.RollbackBindings = origBindings
	}

	// 1. Create temporary read_fallback BlobGroup (new target primary, old source fallback) so
	//    all new writes immediately land on target while existing reads transparently fall back!
	if _, err := e.blobGroups.UpsertBlobGroup(ctx, tempGroupID, storage.BlobGroupSpec{
		Mode:             "read_fallback",
		PrimaryStoreID:   rec.TargetStoreID,
		FallbackStoreIDs: []string{rec.SourceStoreID},
	}); err != nil {
		return fmt.Errorf("create read_fallback migration group: %w", err)
	}

	nextRoles := *rec.RollbackRoles
	nextBindings := map[string]storage.DomainBinding{}
	for k, v := range rec.RollbackBindings {
		nextBindings[k] = v
	}
	if len(rec.Options.Owners) == 0 {
		nextRoles.Blob = tempGroupID
	} else {
		for _, owner := range rec.Options.Owners {
			b := nextBindings[owner]
			b.Blob = tempGroupID
			nextBindings[owner] = b
		}
	}
	if _, err := e.manager.ApplyBindings(ctx, nextRoles, nextBindings); err != nil {
		return fmt.Errorf("activate read_fallback group: %w", err)
	}

	// 2. Backfill historical CAS objects + avatars/ + previews/ from source -> target.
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
	if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
		return sigErr
	} else if sig == StatusPaused || sig == StatusCancelled {
		return nil
	}
	if stopped, err := e.syncNonCASPrefixes(ctx, rec, jobCtx, srcOpened.Blob, dstOpened.Blob); err != nil {
		return err
	} else if stopped {
		return nil
	}

	// 3. Honor AutoCutover option: pause in verifying/awaiting_cutover when AutoCutover is false.
	if !rec.Options.AutoCutover {
		rec.Status = StatusVerifying
		rec.Progress.CurrentPhase = "awaiting_cutover"
		return e.saveJob(ctx, rec)
	}
	return e.finalizeBlobOnlineMigrateCutover(ctx, rec)
}

func (e *Engine) finalizeBlobOnlineMigrateCutover(ctx context.Context, rec *JobRecord) error {
	if e.coord == nil || e.manager == nil || e.blobGroups == nil {
		return errors.New("mobility: blob group manager unavailable for cutover")
	}
	rec.Status = StatusCuttingOver
	rec.Progress.CurrentPhase = "cutting_over"
	_ = e.saveJob(ctx, rec)

	tempGroupID := tempBlobMigrationGroupID(rec.TargetStoreID)
	doc := e.coord.TopologyDocumentCopy()
	finalRoles := doc.Roles
	finalBindings := doc.Clone().Bindings
	if rec.RollbackRoles != nil {
		finalRoles = *rec.RollbackRoles
		finalBindings = map[string]storage.DomainBinding{}
		for k, v := range rec.RollbackBindings {
			finalBindings[k] = v
		}
	}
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

	dstOpened, relDst, dErr := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if dErr == nil && dstOpened.Blob != nil {
		defer relDst()
		if e.inv != nil {
			_, _ = e.inv.ScanStoreInventory(ctx, rec.TargetStoreID, dstOpened.Blob, e.nowMs())
		}
		if rec.Options.DeleteSourceAfter {
			srcOpened, relSrc, sErr := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
			if sErr == nil && srcOpened.Blob != nil {
				defer relSrc()
				e.cleanupMigratedSourceBlobs(ctx, rec.SourceStoreID, srcOpened.Blob, dstOpened.Blob)
			}
		}
	} else if relDst != nil {
		relDst()
	}
	return nil
}

func (e *Engine) cleanupMigratedSourceBlobs(ctx context.Context, srcID string, srcStore, dstStore objectstore.Store) {
	if e.inv != nil {
		cursor := ""
		for {
			page, err := e.inv.ListKnownBlobs(ctx, cursor, 200)
			if err != nil || len(page) == 0 {
				break
			}
			for _, b := range page {
				cursor = b.SHA256
				if head, hErr := dstStore.HeadObject(ctx, b.ObjectKey); hErr == nil && head.Size == b.SizeBytes {
					if delErr := srcStore.DeleteObject(ctx, b.ObjectKey); delErr == nil || errors.Is(delErr, objectstore.ErrNotFound) {
						_ = e.inv.DeletePlacement(ctx, b.SHA256, srcID)
					}
				}
			}
		}
	}
	for _, prefix := range nonCASBlobPrefixes {
		token := ""
		for {
			listed, err := srcStore.ListPrefix(ctx, prefix, 200, token)
			if err != nil {
				break
			}
			for _, obj := range listed.Objects {
				if head, hErr := dstStore.HeadObject(ctx, obj.Key); hErr == nil && head.Size == obj.Size {
					_ = srcStore.DeleteObject(ctx, obj.Key)
				}
			}
			if !listed.Truncated || listed.NextContinuationToken == "" {
				break
			}
			token = listed.NextContinuationToken
		}
	}
}

func parseReplicaCursor(raw string) (int, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, ""
	}
	idxStr, sha, ok := strings.Cut(raw, "|")
	if !ok {
		return 0, raw
	}
	idx, err := strconv.Atoi(idxStr)
	if err != nil || idx < 0 {
		return 0, ""
	}
	return idx, sha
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
	leaseStores := append([]string{grp.PrimaryStoreID}, grp.ReplicaStoreIDs...)
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, leaseStores...)
	defer releaseLeases()

	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, grp.PrimaryStoreID)
	if err != nil {
		return err
	}
	defer relSrc()

	startIdx, startSHA := parseReplicaCursor(rec.Progress.LastCursor)
	for idx := startIdx; idx < len(grp.ReplicaStoreIDs); idx++ {
		repID := grp.ReplicaStoreIDs[idx]
		repOpened, relRep, rErr := e.coord.OpenStoreTransient(ctx, repID)
		if rErr != nil {
			return rErr
		}
		cursorForReplica := ""
		if idx == startIdx {
			cursorForReplica = startSHA
		}
		replicaIdx := idx
		stopped, syncErr := e.syncBlobsWithCursor(ctx, rec, jobCtx, grp.PrimaryStoreID, repID, srcOpened.Blob, repOpened.Blob, 0, cursorForReplica, func(sha string) string {
			return fmt.Sprintf("%d|%s", replicaIdx, sha)
		})
		if syncErr == nil && !stopped {
			stopped, syncErr = e.syncNonCASPrefixes(ctx, rec, jobCtx, srcOpened.Blob, repOpened.Blob)
		}
		relRep()
		if syncErr != nil {
			return syncErr
		}
		if stopped {
			return nil
		}
		// Advance cursor to next replica so replicas #2..N start from SHA "" instead of hitting EOF.
		rec.Progress.LastCursor = fmt.Sprintf("%d|", idx+1)
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) countScrubTargets(ctx context.Context, srcStore objectstore.Store) (items int64, totalBytes int64) {
	if e.inv != nil {
		cursor := ""
		for {
			page, err := e.inv.ListKnownBlobs(ctx, cursor, 500)
			if err != nil || len(page) == 0 {
				break
			}
			for _, b := range page {
				cursor = b.SHA256
				items++
				totalBytes += b.SizeBytes
			}
		}
	}
	for _, prefix := range nonCASBlobPrefixes {
		token := ""
		for {
			listed, err := srcStore.ListPrefix(ctx, prefix, 200, token)
			if err != nil {
				break
			}
			for _, obj := range listed.Objects {
				items++
				totalBytes += obj.Size
			}
			if !listed.Truncated || listed.NextContinuationToken == "" {
				break
			}
			token = listed.NextContinuationToken
		}
	}
	return items, totalBytes
}

type scrubCursorState struct {
	Stage       string // "cas" | "prefix" | "done"
	CASLastSHA  string
	PrefixIdx   int
	PrefixToken string
}

func parseScrubCursor(raw string) (scrubCursorState, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return scrubCursorState{Stage: "cas"}, false
	}
	if raw[0] == '{' {
		var wire struct {
			Stage       string `json:"stage"`
			CASLastSHA  string `json:"casLastSha,omitempty"`
			PrefixIdx   int    `json:"prefixIdx,omitempty"`
			PrefixToken string `json:"prefixToken,omitempty"`
		}
		if err := json.Unmarshal([]byte(raw), &wire); err == nil && wire.Stage != "" {
			return scrubCursorState{
				Stage:       wire.Stage,
				CASLastSHA:  wire.CASLastSHA,
				PrefixIdx:   wire.PrefixIdx,
				PrefixToken: wire.PrefixToken,
			}, true
		}
	}
	return scrubCursorState{Stage: "cas", CASLastSHA: raw}, true
}

func encodeScrubCursor(st scrubCursorState) string {
	wire := struct {
		Stage       string `json:"stage"`
		CASLastSHA  string `json:"casLastSha,omitempty"`
		PrefixIdx   int    `json:"prefixIdx,omitempty"`
		PrefixToken string `json:"prefixToken,omitempty"`
	}{
		Stage:       st.Stage,
		CASLastSHA:  st.CASLastSHA,
		PrefixIdx:   st.PrefixIdx,
		PrefixToken: st.PrefixToken,
	}
	raw, _ := json.Marshal(wire)
	return string(raw)
}

func (e *Engine) execBlobBitrotScrub(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil || e.inv == nil {
		return errors.New("mobility coordinator or blob inventory unavailable")
	}
	releaseLeases := e.acquireBlobLeases(ctx, rec.JobID, rec.SourceStoreID)
	defer releaseLeases()

	byteLimiter, iopsLimiter, conc, _ := e.effectiveLimits(ctx, rec.Options)
	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	if srcOpened.Blob == nil {
		return errors.New("source blob store unavailable")
	}

	scCursor, hasCursor := parseScrubCursor(rec.Progress.LastCursor)
	// Always recount live targets at the start of a fresh run so ProcessedItems / TotalItems
	// reflects the exact live CAS + avatars/ + previews/ counts rather than a stale preview snapshot.
	if !hasCursor {
		totalItems, totalBytes := e.countScrubTargets(ctx, srcOpened.Blob)
		rec.Progress.TotalItems = totalItems
		rec.Progress.TotalBytes = totalBytes
		rec.Progress.ProcessedItems = 0
		rec.Progress.ProcessedBytes = 0
		rec.Progress.VerifiedItems = 0
		rec.Progress.SkippedItems = 0
		rec.Progress.FailedItems = 0
		rec.Progress.HealedItems = 0
		rec.Progress.CorruptKeys = nil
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
	if err := e.saveJob(ctx, rec); err != nil {
		return err
	}

	workers := max(conc, 1)

	// 1. Scrub CAS blobs with SHA-256 verification and automatic replica self-healing.
	if scCursor.Stage == "cas" {
		cursor := scCursor.CASLastSHA
		// rtt-guard:bounded paginated bitrot scrub with checkpointing
		for {
			if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
				return sigErr
			} else if sig == StatusPaused || sig == StatusCancelled {
				return nil
			}
			page, err := e.inv.ListKnownBlobs(ctx, cursor, 200)
			if err != nil {
				return err
			}
			if len(page) == 0 {
				break
			}

			pageCtx, cancelPage := context.WithCancel(ctx)
			ch := make(chan BlobInfo, len(page))
			for _, b := range page {
				ch <- b
			}
			close(ch)

			var (
				mu          sync.Mutex
				firstErr    error
				pageStopped bool
				wg          sync.WaitGroup
			)
			for range min(workers, len(page)) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for b := range ch {
						if pageCtx.Err() != nil {
							return
						}
						if err := waitRate(pageCtx, byteLimiter, iopsLimiter, b.SizeBytes); err != nil {
							mu.Lock()
							if firstErr == nil {
								firstErr = err
							}
							mu.Unlock()
							cancelPage()
							return
						}
						out, getErr := srcOpened.Blob.GetObject(pageCtx, objectstore.GetInput{Key: b.ObjectKey})
						if errors.Is(getErr, objectstore.ErrNotFound) {
							mu.Lock()
							rec.Progress.SkippedItems++
							mu.Unlock()
							continue
						}
						if getErr != nil {
							mu.Lock()
							rec.Progress.FailedItems++
							if len(rec.Progress.CorruptKeys) < 50 {
								rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, b.ObjectKey)
							}
							mu.Unlock()
							continue
						}
						hasher := sha256.New()
						n, copyErr := io.Copy(hasher, out.Body)
						// Best-effort close of scrub read stream after digest computation completed.
						_ = out.Body.Close()
						if copyErr != nil {
							mu.Lock()
							rec.Progress.FailedItems++
							if len(rec.Progress.CorruptKeys) < 50 {
								rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, b.ObjectKey)
							}
							mu.Unlock()
							continue
						}
						mu.Lock()
						rec.Progress.ProcessedItems++
						rec.Progress.ProcessedBytes += n
						rec.Progress.CurrentItem = b.SHA256
						mu.Unlock()

						if hex.EncodeToString(hasher.Sum(nil)) == b.SHA256 {
							mu.Lock()
							rec.Progress.VerifiedItems++
							mu.Unlock()
							continue
						}

						// Corrupt object detected! Attempt automatic self-heal from any healthy replica peer.
						healed := false
						for _, peerID := range healPeerIDs {
							peerOpened, relPeer, pErr := e.coord.OpenStoreTransient(pageCtx, peerID)
							if pErr != nil || peerOpened.Blob == nil {
								if relPeer != nil {
									relPeer()
								}
								continue
							}
							peerOut, pgErr := peerOpened.Blob.GetObject(pageCtx, objectstore.GetInput{Key: b.ObjectKey})
							if pgErr == nil {
								spool, spErr := os.CreateTemp("", "kanri-heal-*")
								if spErr == nil {
									h := sha256.New()
									written, cErr := io.Copy(io.MultiWriter(spool, h), peerOut.Body)
									// Best-effort close of replica read stream after spooling for self-heal.
									_ = peerOut.Body.Close()
									if cErr == nil && hex.EncodeToString(h.Sum(nil)) == b.SHA256 {
										if _, sErr := spool.Seek(0, io.SeekStart); sErr == nil {
											if _, putErr := srcOpened.Blob.PutObject(pageCtx, objectstore.PutInput{
												Key:         b.ObjectKey,
												Body:        spool,
												Size:        written,
												ContentType: b.MIMEType,
											}); putErr == nil {
												healed = true
												mu.Lock()
												rec.Progress.HealedItems++
												mu.Unlock()
											}
										}
									}
									// Best-effort close of temporary self-heal spool file.
									_ = spool.Close()
									// Best-effort cleanup of temporary self-heal spool file.
									_ = os.Remove(spool.Name())
								} else {
									// Best-effort close of replica read stream when temp spool creation fails.
									_ = peerOut.Body.Close()
								}
							}
							relPeer()
							if healed {
								break
							}
						}
						if !healed {
							mu.Lock()
							rec.Progress.FailedItems++
							if len(rec.Progress.CorruptKeys) < 50 {
								rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, b.ObjectKey)
							}
							mu.Unlock()
						}

						if sig, sigErr := e.checkControlSignal(pageCtx, rec.JobID); sigErr != nil {
							mu.Lock()
							if firstErr == nil {
								firstErr = sigErr
							}
							mu.Unlock()
							cancelPage()
							return
						} else if sig == StatusPaused || sig == StatusCancelled {
							mu.Lock()
							pageStopped = true
							mu.Unlock()
							cancelPage()
							return
						}
					}
				}()
			}
			wg.Wait()
			cancelPage()

			if pageStopped {
				return nil
			}
			if firstErr != nil {
				return firstErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			cursor = page[len(page)-1].SHA256
			scCursor.CASLastSHA = cursor
			rec.Progress.LastCursor = encodeScrubCursor(scCursor)
			if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
				return err
			}
		}
		scCursor.Stage = "prefix"
		scCursor.PrefixIdx = 0
		scCursor.PrefixToken = ""
		rec.Progress.LastCursor = encodeScrubCursor(scCursor)
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return err
		}
	}

	// 2. Scrub avatars/ and previews/ prefixes for readability & size integrity with resume cursor tracking.
	if scCursor.Stage == "prefix" {
		for idx := scCursor.PrefixIdx; idx < len(nonCASBlobPrefixes); idx++ {
			prefix := nonCASBlobPrefixes[idx]
			token := ""
			if idx == scCursor.PrefixIdx {
				token = scCursor.PrefixToken
			}
			for {
				if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
					return sigErr
				} else if sig == StatusPaused || sig == StatusCancelled {
					return nil
				}
				listed, err := srcOpened.Blob.ListPrefix(ctx, prefix, 200, token)
				if err != nil {
					return fmt.Errorf("scrub list prefix %s: %w", prefix, err)
				}
				for _, obj := range listed.Objects {
					if err := waitRate(ctx, byteLimiter, iopsLimiter, obj.Size); err != nil {
						return err
					}
					out, gErr := srcOpened.Blob.GetObject(ctx, objectstore.GetInput{Key: obj.Key})
					if errors.Is(gErr, objectstore.ErrNotFound) {
						rec.Progress.SkippedItems++
						continue
					}
					if gErr != nil {
						rec.Progress.FailedItems++
						if len(rec.Progress.CorruptKeys) < 50 {
							rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, obj.Key)
						}
						continue
					}
					n, cErr := io.Copy(io.Discard, out.Body)
					// Best-effort close of non-CAS scrub stream after readability check completes.
					_ = out.Body.Close()
					rec.Progress.ProcessedItems++
					rec.Progress.ProcessedBytes += n
					if cErr != nil || (obj.Size > 0 && n != obj.Size) {
						rec.Progress.FailedItems++
						if len(rec.Progress.CorruptKeys) < 50 {
							rec.Progress.CorruptKeys = append(rec.Progress.CorruptKeys, obj.Key)
						}
						continue
					}
					rec.Progress.VerifiedItems++
				}
				if !listed.Truncated || listed.NextContinuationToken == "" {
					scCursor.PrefixIdx = idx + 1
					scCursor.PrefixToken = ""
					rec.Progress.LastCursor = encodeScrubCursor(scCursor)
					if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
						return err
					}
					break
				}
				token = listed.NextContinuationToken
				scCursor.PrefixIdx = idx
				scCursor.PrefixToken = token
				rec.Progress.LastCursor = encodeScrubCursor(scCursor)
				if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
					return err
				}
			}
		}
		scCursor.Stage = "done"
		rec.Progress.LastCursor = encodeScrubCursor(scCursor)
	}

	if rec.Progress.FailedItems > 0 || len(rec.Progress.CorruptKeys) > 0 {
		return fmt.Errorf("bitrot scrub detected %d corrupt/unreadable object(s)", max(rec.Progress.FailedItems, int64(len(rec.Progress.CorruptKeys))))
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

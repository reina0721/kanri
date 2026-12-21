package mobility

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var errControlSignalStop = errors.New("mobility: stopped by pause or cancel signal")

func isPIISkippedCollection(name string) bool {
	switch strings.ToLower(name) {
	case "sessions", "auth_sessions", "user_sessions", "refresh_tokens",
		"personal_access_tokens", "pats", "mfa_factors", "magic_links",
		"verification_challenges", "recovery_codes":
		return true
	default:
		return false
	}
}

func piiFieldRedactionKind(field string) string {
	switch strings.ToLower(field) {
	case "passwordhash", "password", "secret", "tokenhash", "token",
		"webhooksecret", "apikey", "totpsecret", "recoverycodes",
		"clientsecret", "accesskey", "secretkey", "signingsecret":
		return "secret"
	case "email", "useremail":
		return "email"
	default:
		return ""
	}
}

func redactValuePII(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return redactDocumentPII(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactValuePII(item)
		}
		return out
	default:
		return v
	}
}

func redactDocumentPII(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for k, v := range doc {
		if kind := piiFieldRedactionKind(k); kind != "" {
			if kind == "email" {
				raw := fmt.Sprint(v)
				sum := sha256.Sum256([]byte(raw))
				out[k] = "redacted-" + hex.EncodeToString(sum[:4]) + "@example.invalid"
			} else {
				out[k] = "[REDACTED]"
			}
			continue
		}
		out[k] = redactValuePII(v)
	}
	return out
}

func normalizeCanonicalValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeCanonicalValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = normalizeCanonicalValue(item)
		}
		return out
	case time.Time:
		return x.UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
	case string:
		if len(x) >= 20 && len(x) <= 40 && x[4] == '-' && x[7] == '-' && (x[10] == 'T' || x[10] == 't') {
			if ts, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return ts.UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
			}
		}
		return x
	case float64:
		if x == 0 {
			return int64(0)
		}
		if !math.IsNaN(x) && !math.IsInf(x, 0) && math.Trunc(x) == x && x >= -9007199254740992 && x <= 9007199254740992 {
			return int64(x)
		}
		return x
	case float32:
		return normalizeCanonicalValue(float64(x))
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint:
		return uint64(x)
	case uint32:
		return uint64(x)
	case uint64:
		return x
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return normalizeCanonicalValue(f)
		}
		return x.String()
	default:
		return v
	}
}

func canonicalHashDoc(doc map[string]any) string {
	// Normalize timestamps (UTC ms) and numbers across SQLite/PostgreSQL/MongoDB before deterministic JSON marshal.
	norm := normalizeCanonicalValue(doc)
	raw, _ := json.Marshal(norm)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func combineCollectionHashes(docHashes []string) string {
	sort.Strings(docHashes)
	h := sha256.New()
	for _, dh := range docHashes {
		_, _ = h.Write([]byte(dh))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type datastoreCursorState struct {
	CompletedCols []string
	CurrentCol    string
	LastID        string
	ColCursors    map[string]string
}

func parseDatastoreCursor(raw string) (datastoreCursorState, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw[0] != '{' {
		return datastoreCursorState{}, false
	}
	var wire struct {
		CompletedCols []string          `json:"completedCols,omitempty"`
		CurrentCol    string            `json:"currentCol,omitempty"`
		LastID        string            `json:"lastId,omitempty"`
		ColCursors    map[string]string `json:"colCursors,omitempty"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return datastoreCursorState{}, false
	}
	if wire.ColCursors == nil {
		wire.ColCursors = map[string]string{}
	}
	return datastoreCursorState{
		CompletedCols: wire.CompletedCols,
		CurrentCol:    wire.CurrentCol,
		LastID:        wire.LastID,
		ColCursors:    wire.ColCursors,
	}, true
}

func encodeDatastoreCursor(st datastoreCursorState) string {
	if len(st.CompletedCols) > 1 {
		sort.Strings(st.CompletedCols)
	}
	wire := struct {
		CompletedCols []string          `json:"completedCols,omitempty"`
		CurrentCol    string            `json:"currentCol,omitempty"`
		LastID        string            `json:"lastId,omitempty"`
		ColCursors    map[string]string `json:"colCursors,omitempty"`
	}{
		CompletedCols: st.CompletedCols,
		CurrentCol:    st.CurrentCol,
		LastID:        st.LastID,
		ColCursors:    st.ColCursors,
	}
	raw, _ := json.Marshal(wire)
	return string(raw)
}

func ensureTargetTablesOnly(ctx context.Context, descs []storage.DomainDescriptor, dstDS datastore.Store) error {
	if err := storage.BatchEnsureTablesOnly(ctx, dstDS, descs); err != nil {
		return fmt.Errorf("ensure target tables: %w", err)
	}
	return nil
}

func ensureTargetIndexesOnly(ctx context.Context, descs []storage.DomainDescriptor, dstDS datastore.Store) error {
	if err := storage.BatchEnsureIndexesOnly(ctx, dstDS, descs); err != nil {
		return fmt.Errorf("ensure target indexes: %w", err)
	}
	return nil
}

func (e *Engine) prepareTargetCollections(ctx context.Context, dstDS datastore.Store, descs []storage.DomainDescriptor, cols []string, rec *JobRecord, hasCursor bool) error {
	if !hasCursor && len(cols) > 0 {
		var nonEmpty []string
		var docCount int64
		if stats, err := dstDS.CollectionStats(ctx, cols); err == nil {
			for _, st := range stats {
				if st.EstimatedCount > 0 {
					nonEmpty = append(nonEmpty, st.Name)
					docCount += st.EstimatedCount
				}
			}
		}
		if docCount > 0 {
			if !rec.Options.OverwriteTarget {
				return fmt.Errorf("%w: target store %q already contains %d document(s)", ErrTargetNotEmpty, rec.TargetStoreID, docCount)
			}
			if err := datastore.TruncateCollections(ctx, dstDS, nonEmpty, true); err != nil {
				return fmt.Errorf("truncate target collections: %w", err)
			}
		}
	}
	return ensureTargetTablesOnly(ctx, descs, dstDS)
}

func (e *Engine) execDatastoreSnapshotClone(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	doc := e.coord.TopologyDocumentCopy()
	descs, cols, _ := e.resolveDatastoreScope(doc, rec.SourceStoreID, rec.Options.Owners)

	srcOpened, relSrc, err := e.coord.OpenStoreTransient(ctx, rec.SourceStoreID)
	if err != nil {
		return err
	}
	defer relSrc()
	if srcOpened.Datastore == nil {
		return errors.New("mobility: datastore handle unavailable on source")
	}

	// Embedded file-based datastore whole-store snapshot fast path (capability-based, vendor-neutral)
	// when no domain slicing or PII redaction is requested and source/target share the same driver.
	// Execute BEFORE opening target (so SQLite VACUUM INTO never collides with an open target handle).
	_, hasCursor := parseDatastoreCursor(rec.Progress.LastCursor)
	if !hasCursor && len(rec.Options.Owners) == 0 && !rec.Options.RedactPII && rec.Options.OverwriteTarget {
		if sc, ok := datastore.AsSnapshotCopier(srcOpened.Datastore); ok {
			if dstSpec, okSpec := doc.Stores[rec.TargetStoreID]; okSpec && srcOpened.Driver != "" && srcOpened.Driver == dstSpec.Driver {
				if dstPath, okPath := dstSpec.Config["path"].(string); okPath && strings.TrimSpace(dstPath) != "" {
					cleanDstPath := strings.TrimSpace(dstPath)
					rec.Status = StatusCopying
					rec.Progress.CurrentPhase = "embedded_snapshot"
					_ = e.saveJob(ctx, rec)

					tmpSnap := cleanDstPath + ".mobility-snap"
					// Best-effort removal of stale temp snapshot before VACUUM INTO creates it fresh.
					_ = os.Remove(tmpSnap)
					if snapErr := sc.CopySnapshotTo(ctx, tmpSnap); snapErr == nil {
						// Best-effort cleanup of stale target WAL/SHM/DB files before atomic snapshot rename.
						_ = os.Remove(cleanDstPath + "-wal")
						// Best-effort cleanup of stale target SHM file before atomic snapshot rename.
						_ = os.Remove(cleanDstPath + "-shm")
						// Best-effort cleanup of existing target DB file before atomic snapshot rename.
						_ = os.Remove(cleanDstPath)
						if renErr := os.Rename(tmpSnap, cleanDstPath); renErr == nil {
							if info, stErr := os.Stat(cleanDstPath); stErr == nil {
								rec.Progress.ProcessedBytes = info.Size()
							}
							// Re-open target after VACUUM INTO to verify accessibility.
							dstVerify, relVerify, vErr := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
							if vErr == nil && dstVerify.Datastore != nil {
								pingErr := dstVerify.Datastore.Ping(ctx)
								relVerify()
								if pingErr == nil {
									rec.Progress.VerifiedItems = max(rec.Progress.TotalItems, 1)
									rec.Progress.ProcessedItems = max(rec.Progress.TotalItems, 1)
									return nil
								}
							} else if relVerify != nil {
								relVerify()
							}
						} else {
							// Best-effort cleanup of temp snapshot when rename falls back to logical copy.
							_ = os.Remove(tmpSnap)
						}
					} else {
						// Best-effort cleanup of partial temp snapshot when VACUUM INTO falls back to logical copy.
						_ = os.Remove(tmpSnap)
					}
				}
			}
		}
	}

	dstOpened, relDst, err := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if err != nil {
		return err
	}
	defer relDst()
	if dstOpened.Datastore == nil {
		return errors.New("mobility: datastore handle unavailable on target")
	}

	// Enforce clean-target check (or truncate + drop secondary indexes when overwriteTarget=true)
	// before bulk copy so secondary unique-key collisions never happen.
	if err := e.prepareTargetCollections(ctx, dstOpened.Datastore, descs, cols, rec, hasCursor); err != nil {
		return err
	}

	resumedCols, stopped, err := e.copyCollections(ctx, rec, jobCtx, srcOpened.Datastore, dstOpened.Datastore, cols, rec.Options.RedactPII)
	if err != nil {
		return err
	}
	if stopped {
		return nil
	}

	// Build all declared secondary & unique indexes once over the copied dataset.
	if err := ensureTargetIndexesOnly(ctx, descs, dstOpened.Datastore); err != nil {
		return err
	}

	return e.verifyCollections(ctx, rec, srcOpened.Datastore, dstOpened.Datastore, cols, rec.Options.RedactPII, resumedCols, false)
}

func (e *Engine) execDatastoreOnlineMigrate(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	doc := e.coord.TopologyDocumentCopy()
	descs, cols, _ := e.resolveDatastoreScope(doc, rec.SourceStoreID, rec.Options.Owners)

	// Begin live write capture BEFORE baseline copy so mutations & deletes during copy are never lost.
	var capSess storage.DatastoreCaptureSession
	if e.captureCoord != nil {
		var cErr error
		capSess, cErr = e.captureCoord.BeginDatastoreCapture(rec.SourceStoreID)
		if cErr != nil {
			return fmt.Errorf("begin datastore capture on %s: %w", rec.SourceStoreID, cErr)
		}
		e.storeCapture(rec.JobID, capSess)
	}
	keepCapture := false
	defer func() {
		if !keepCapture {
			e.closeCapture(rec.JobID)
		}
	}()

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
	if srcOpened.Datastore == nil || dstOpened.Datastore == nil {
		return errors.New("mobility: datastore handle unavailable on source or target")
	}

	// 1. Enforce clean-target check (or truncate + drop secondary indexes when overwriteTarget=true)
	//    and create empty tables only (NO indexes, NO domain seeders) before bulk copy!
	_, hasCursor := parseDatastoreCursor(rec.Progress.LastCursor)
	if err := e.prepareTargetCollections(ctx, dstOpened.Datastore, descs, cols, rec, hasCursor); err != nil {
		return err
	}

	// 2. Baseline copy with real keyset resume & byte accounting.
	baselineWatermark := e.nowMs()
	resumedCols, stopped, err := e.copyCollections(ctx, rec, jobCtx, srcOpened.Datastore, dstOpened.Datastore, cols, false)
	if err != nil {
		return err
	}
	if stopped {
		return nil
	}
	if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
		return sigErr
	} else if sig == StatusPaused || sig == StatusCancelled {
		return nil
	}

	// 3. Build all secondary & unique indexes once over the bulk-copied dataset.
	if err := ensureTargetIndexesOnly(ctx, descs, dstOpened.Datastore); err != nil {
		return err
	}

	// 4. Delta catch-up pass: replay captured write/delete events (or fallback timestamp + delete reconciliation).
	rec.Status = StatusCatchingUp
	rec.Progress.CurrentPhase = "catching_up"
	if err := e.saveJob(ctx, rec); err != nil {
		return err
	}
	if capSess != nil {
		if err := e.drainAndApplyCapturedChanges(ctx, srcOpened.Datastore, dstOpened.Datastore, capSess, cols); err != nil {
			return err
		}
	} else {
		// rtt-guard:bounded per-collection delta catch-up pass over domain schema list
		for _, colName := range cols {
			if err := e.catchUpCollectionDelta(ctx, srcOpened.Datastore, dstOpened.Datastore, colName, baselineWatermark); err != nil {
				return err
			}
		}
	}

	// 5. Canonical hash verification across all migrated collections.
	if err := e.verifyCollections(ctx, rec, srcOpened.Datastore, dstOpened.Datastore, cols, false, resumedCols, true); err != nil {
		return err
	}

	// 6. Save original rollback binding snapshot once (never overwrite on resume).
	if rec.RollbackRoles == nil {
		origRoles := doc.Roles
		origBindings := doc.Clone().Bindings
		rec.RollbackRoles = &origRoles
		rec.RollbackBindings = origBindings
	}

	if !rec.Options.AutoCutover {
		// Keep capture session active while operator reviews verification hashes and triggers Cutover.
		keepCapture = true
		rec.Status = StatusVerifying
		rec.Progress.CurrentPhase = "awaiting_cutover"
		return e.saveJob(ctx, rec)
	}
	return e.cutoverDatastoreOnlineMigrate(ctx, rec)
}

func (e *Engine) cutoverDatastoreOnlineMigrate(ctx context.Context, rec *JobRecord) error {
	if e.coord == nil || e.manager == nil {
		return errors.New("topology manager unavailable for cutover")
	}
	_, fenceTimeout := e.mobilityExtraSettings(ctx)
	doc := e.coord.TopologyDocumentCopy()
	_, cols, _ := e.resolveDatastoreScope(doc, rec.SourceStoreID, rec.Options.Owners)

	capSess := e.takeCapture(rec.JobID)
	if capSess == nil && e.captureCoord != nil {
		var err error
		capSess, err = e.captureCoord.BeginDatastoreCapture(rec.SourceStoreID)
		if err != nil {
			return fmt.Errorf("begin cutover capture on %s: %w", rec.SourceStoreID, err)
		}
	}
	if capSess != nil {
		defer capSess.Close()
		releaseFence, err := capSess.AcquireWriteFence(ctx, fenceTimeout)
		if err != nil {
			return err
		}
		defer releaseFence()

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
		if srcOpened.Datastore == nil || dstOpened.Datastore == nil {
			return errors.New("mobility: datastore handle unavailable during cutover")
		}
		if err := e.drainAndApplyCapturedChanges(ctx, srcOpened.Datastore, dstOpened.Datastore, capSess, cols); err != nil {
			return err
		}
		if err := e.verifyCollections(ctx, rec, srcOpened.Datastore, dstOpened.Datastore, cols, false, nil, true); err != nil {
			return err
		}
	}
	return e.performBindingCutover(ctx, rec)
}

func (e *Engine) copyCollections(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext, srcDS, dstDS datastore.Store, cols []string, redactPII bool) (map[string]bool, bool, error) {
	_, iopsLimiter, conc, rttThresholdMs := e.effectiveLimits(ctx, rec.Options)
	cursorState, hasCursor := parseDatastoreCursor(rec.Progress.LastCursor)
	if !hasCursor {
		cursorState = datastoreCursorState{ColCursors: map[string]string{}}
		rec.Progress.ProcessedItems = 0
		rec.Progress.ProcessedBytes = 0
		rec.Progress.VerifiedItems = 0
		rec.Progress.SourceHashes = map[string]string{}
		rec.Progress.TargetHashes = map[string]string{}
	}
	if rec.Progress.SourceHashes == nil {
		rec.Progress.SourceHashes = map[string]string{}
	}
	if rec.Progress.TargetHashes == nil {
		rec.Progress.TargetHashes = map[string]string{}
	}

	// Persist StatusCopying immediately on entering copy phase.
	rec.Status = StatusCopying
	rec.Progress.CurrentPhase = "copying"
	if err := e.saveJob(ctx, rec); err != nil {
		return nil, false, err
	}

	completedSet := make(map[string]bool, len(cursorState.CompletedCols))
	for _, c := range cursorState.CompletedCols {
		completedSet[c] = true
	}

	var pendingCols []string
	for _, colName := range cols {
		if colName == "" || colName == JobsCollection {
			continue
		}
		if completedSet[colName] {
			continue
		}
		if redactPII && isPIISkippedCollection(colName) {
			rec.Progress.SkippedItems++
			completedSet[colName] = true
			cursorState.CompletedCols = append(cursorState.CompletedCols, colName)
			continue
		}
		pendingCols = append(pendingCols, colName)
	}
	if len(pendingCols) == 0 {
		return map[string]bool{}, false, nil
	}

	workers := min(max(conc, 1), len(pendingCols))
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	colCh := make(chan string, len(pendingCols))
	for _, colName := range pendingCols {
		colCh <- colName
	}
	close(colCh)

	var (
		mu          sync.Mutex
		resumedCols = make(map[string]bool)
		firstErr    error
		stopped     bool
		wg          sync.WaitGroup
	)
	const pageSize = int64(500)

	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
		cancelWork()
	}

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for colName := range colCh {
				if workCtx.Err() != nil {
					return
				}
				srcCol := srcDS.Collection(colName)

				mu.Lock()
				var lastID any
				if savedID, ok := cursorState.ColCursors[colName]; ok && savedID != "" {
					lastID = savedID
					resumedCols[colName] = true
				} else if cursorState.CurrentCol == colName && cursorState.LastID != "" {
					lastID = cursorState.LastID
					resumedCols[colName] = true
				}
				rec.Progress.CurrentItem = colName
				mu.Unlock()

				var (
					skip         int64
					useKeyset    = true
					srcDocHashes []string
				)
				// rtt-guard:bounded paginated collection scan with 500-doc batch upserts
				for {
					if sig, sigErr := e.checkControlSignal(workCtx, rec.JobID); sigErr != nil {
						setErr(sigErr)
						return
					} else if sig == StatusPaused || sig == StatusCancelled {
						mu.Lock()
						stopped = true
						mu.Unlock()
						cancelWork()
						return
					}
					if err := waitRate(workCtx, nil, iopsLimiter, 0); err != nil {
						setErr(err)
						return
					}
					if e.adaptiveBackoffIfHot(workCtx, rec.SourceStoreID, rttThresholdMs) {
						mu.Lock()
						rec.Progress.BackoffEvents++
						mu.Unlock()
					}

					var (
						docs []map[string]any
						err  error
					)
					if useKeyset && lastID != nil {
						docs, err = datastore.FindAll[map[string]any](workCtx, srcCol, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
					} else if useKeyset {
						docs, err = datastore.FindAll[map[string]any](workCtx, srcCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
					} else {
						docs, err = datastore.FindAll[map[string]any](workCtx, srcCol, datastore.All(), datastore.WithSkip(skip), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
					}
					if err != nil {
						setErr(fmt.Errorf("read collection %s: %w", colName, err))
						return
					}
					if len(docs) == 0 {
						break
					}
					batch := make([]any, 0, len(docs))
					var batchBytes int64
					for _, d := range docs {
						clean := d
						if redactPII {
							clean = redactDocumentPII(d)
						}
						if raw, mErr := json.Marshal(clean); mErr == nil {
							batchBytes += int64(len(raw))
						}
						srcDocHashes = append(srcDocHashes, canonicalHashDoc(clean))
						batch = append(batch, clean)
					}
					if upErr := datastore.UpsertBatch(workCtx, dstDS, colName, batch); upErr != nil {
						setErr(fmt.Errorf("upsert collection %s: %w", colName, upErr))
						return
					}

					skip += int64(len(docs))
					if idVal, hasID := docs[len(docs)-1]["_id"]; hasID && idVal != nil {
						lastID = idVal
					} else {
						useKeyset = false
					}

					mu.Lock()
					rec.Progress.ProcessedItems += int64(len(docs))
					rec.Progress.ProcessedBytes += batchBytes
					rec.Progress.CurrentItem = colName
					if lastID != nil {
						idStr := fmt.Sprint(lastID)
						cursorState.CurrentCol = colName
						cursorState.LastID = idStr
						cursorState.ColCursors[colName] = idStr
					}
					rec.Progress.LastCursor = encodeDatastoreCursor(cursorState)
					cpErr := e.checkpoint(workCtx, rec, jobCtx)
					mu.Unlock()
					if cpErr != nil {
						setErr(cpErr)
						return
					}
					if int64(len(docs)) < pageSize {
						break
					}
				}

				mu.Lock()
				if !resumedCols[colName] {
					rec.Progress.SourceHashes[colName] = combineCollectionHashes(srcDocHashes)
				}
				if !slices.Contains(cursorState.CompletedCols, colName) {
					cursorState.CompletedCols = append(cursorState.CompletedCols, colName)
				}
				delete(cursorState.ColCursors, colName)
				if cursorState.CurrentCol == colName {
					cursorState.CurrentCol = ""
					cursorState.LastID = ""
				}
				rec.Progress.LastCursor = encodeDatastoreCursor(cursorState)
				cpErr := e.checkpoint(workCtx, rec, jobCtx)
				mu.Unlock()
				if cpErr != nil {
					setErr(cpErr)
					return
				}
			}
		}()
	}
	wg.Wait()

	if stopped {
		return resumedCols, true, nil
	}
	if firstErr != nil {
		return resumedCols, false, firstErr
	}
	if ctx.Err() != nil {
		return resumedCols, false, ctx.Err()
	}
	return resumedCols, false, nil
}

func computeCollectionHash(ctx context.Context, col datastore.Collection, redactPII bool) (string, int64, error) {
	const pageSize = int64(500)
	var (
		skip      int64
		lastID    any
		useKeyset = true
		hashes    []string
		count     int64
	)
	// rtt-guard:bounded paginated verification scan
	for {
		var (
			docs []map[string]any
			err  error
		)
		if useKeyset && lastID != nil {
			docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
		} else if useKeyset {
			docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
		} else {
			docs, err = datastore.FindAll[map[string]any](ctx, col, datastore.All(), datastore.WithSkip(skip), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
		}
		if err != nil {
			return "", count, err
		}
		if len(docs) == 0 {
			break
		}
		for _, d := range docs {
			clean := d
			if redactPII {
				clean = redactDocumentPII(d)
			}
			hashes = append(hashes, canonicalHashDoc(clean))
		}
		count += int64(len(docs))
		skip += int64(len(docs))
		if idVal, hasID := docs[len(docs)-1]["_id"]; hasID && idVal != nil {
			lastID = idVal
		} else {
			useKeyset = false
		}
		if int64(len(docs)) < pageSize {
			break
		}
	}
	return combineCollectionHashes(hashes), count, nil
}

func (e *Engine) verifyCollections(ctx context.Context, rec *JobRecord, srcDS, dstDS datastore.Store, cols []string, redactPII bool, resumedCols map[string]bool, forceRehashSource bool) error {
	_, _, conc, _ := e.effectiveLimits(ctx, rec.Options)
	rec.Status = StatusVerifying
	rec.Progress.CurrentPhase = "verifying"
	rec.Progress.VerifiedItems = 0
	if rec.Progress.SourceHashes == nil {
		rec.Progress.SourceHashes = map[string]string{}
	}
	if rec.Progress.TargetHashes == nil {
		rec.Progress.TargetHashes = map[string]string{}
	}
	if err := e.saveJob(ctx, rec); err != nil {
		return err
	}

	var toVerify []string
	for _, colName := range cols {
		if colName == "" || colName == JobsCollection {
			continue
		}
		if redactPII && isPIISkippedCollection(colName) {
			continue
		}
		toVerify = append(toVerify, colName)
	}
	if len(toVerify) == 0 {
		return nil
	}

	workers := min(max(conc, 1), len(toVerify))
	vCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan string, len(toVerify))
	for _, c := range toVerify {
		ch <- c
	}
	close(ch)

	var (
		mu       sync.Mutex
		firstErr error
		wg       sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for colName := range ch {
				if vCtx.Err() != nil {
					return
				}
				mu.Lock()
				wantHash := rec.Progress.SourceHashes[colName]
				needSourceHash := forceRehashSource || wantHash == "" || (resumedCols != nil && resumedCols[colName])
				mu.Unlock()

				if needSourceHash {
					sh, _, err := computeCollectionHash(vCtx, srcDS.Collection(colName), redactPII)
					if err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("verify source collection %s: %w", colName, err)
						}
						mu.Unlock()
						cancel()
						return
					}
					wantHash = sh
				}

				dstHash, verifiedCount, err := computeCollectionHash(vCtx, dstDS.Collection(colName), false)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("verify collection %s: %w", colName, err)
					}
					mu.Unlock()
					cancel()
					return
				}

				mu.Lock()
				rec.Progress.SourceHashes[colName] = wantHash
				rec.Progress.TargetHashes[colName] = dstHash
				rec.Progress.VerifiedItems += verifiedCount
				if wantHash != dstHash && firstErr == nil {
					firstErr = fmt.Errorf("canonical verification hash mismatch on collection %s", colName)
					cancel()
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

func (e *Engine) drainAndApplyCapturedChanges(ctx context.Context, srcDS, dstDS datastore.Store, capSess storage.DatastoreCaptureSession, cols []string) error {
	if capSess == nil {
		return nil
	}
	flushBatch, _ := e.mobilityExtraSettings(ctx)
	allowedCols := make(map[string]bool, len(cols))
	for _, c := range cols {
		if c != "" && c != JobsCollection {
			allowedCols[c] = true
		}
	}

	const maxDrainPasses = 8
	for range maxDrainPasses {
		events := capSess.Drain()
		if len(events) == 0 {
			return nil
		}
		fullRescan := make(map[string]bool)
		type docKey struct {
			col string
			id  string
		}
		pending := make(map[docKey]any)

		for _, ev := range events {
			if ev.Collection == "" || ev.Collection == JobsCollection {
				continue
			}
			if len(allowedCols) > 0 && !allowedCols[ev.Collection] {
				continue
			}
			if ev.FullRescan || ev.DocID == nil {
				fullRescan[ev.Collection] = true
				continue
			}
			pending[docKey{col: ev.Collection, id: fmt.Sprint(ev.DocID)}] = ev.DocID
		}

		for colName := range fullRescan {
			if err := reconcileCollectionFull(ctx, srcDS, dstDS, colName); err != nil {
				return err
			}
		}

		applied := 0
		// rtt-guard:bounded catch-up replay of captured source mutations during bounded migration window
		for k, rawID := range pending {
			if fullRescan[k.col] {
				continue
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			srcCol := srcDS.Collection(k.col)
			dstCol := dstDS.Collection(k.col)
			var latest map[string]any
			// rtt-guard:bounded single-document catch-up read for captured mutation key
			found, err := srcCol.FindOne(ctx, datastore.Eq("_id", rawID), &latest, datastore.WithOnePrimaryRead())
			if err != nil {
				return fmt.Errorf("catchup read %s/%v: %w", k.col, rawID, err)
			}
			if found {
				// rtt-guard:bounded single-document catch-up upsert for captured mutation key
				if _, rErr := dstCol.Replace(ctx, datastore.Eq("_id", rawID), latest, datastore.WithUpsert(true)); rErr != nil {
					return fmt.Errorf("catchup upsert %s/%v: %w", k.col, rawID, rErr)
				}
			} else {
				// rtt-guard:bounded single-document catch-up delete for captured mutation key
				if _, dErr := dstCol.DeleteOne(ctx, datastore.Eq("_id", rawID)); dErr != nil {
					return fmt.Errorf("catchup delete %s/%v: %w", k.col, rawID, dErr)
				}
			}
			applied++
			if flushBatch > 0 && applied%flushBatch == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return nil
}

func reconcileCollectionFull(ctx context.Context, srcDS, dstDS datastore.Store, colName string) error {
	const pageSize = int64(500)
	srcCol := srcDS.Collection(colName)
	dstCol := dstDS.Collection(colName)

	srcIDs := make(map[string]struct{})
	var lastID any
	for {
		var (
			docs []map[string]any
			err  error
		)
		if lastID != nil {
			docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
		} else {
			docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
		}
		if err != nil {
			return fmt.Errorf("reconcile source %s: %w", colName, err)
		}
		if len(docs) == 0 {
			break
		}
		// rtt-guard:bounded paginated offline/fence reconciliation upsert page (<=250 docs/page)
		for _, m := range docs {
			if idVal, ok := m["_id"]; ok && idVal != nil {
				srcIDs[fmt.Sprint(idVal)] = struct{}{}
				if _, rErr := dstCol.Replace(ctx, datastore.Eq("_id", idVal), m, datastore.WithUpsert(true)); rErr != nil {
					return fmt.Errorf("reconcile upsert %s: %w", colName, rErr)
				}
				lastID = idVal
			}
		}
		if int64(len(docs)) < pageSize {
			break
		}
	}

	// Remove documents that exist in target but were deleted from source.
	var dstLastID any
	for {
		var (
			docs []map[string]any
			err  error
		)
		if dstLastID != nil {
			docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.Gt("_id", dstLastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithProjection("_id"), datastore.WithPrimaryRead())
		} else {
			docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithProjection("_id"), datastore.WithPrimaryRead())
		}
		if err != nil {
			return fmt.Errorf("reconcile target scan %s: %w", colName, err)
		}
		if len(docs) == 0 {
			break
		}
		// rtt-guard:bounded paginated offline/fence delete reconciliation page (<=250 docs/page)
		for _, m := range docs {
			if idVal, ok := m["_id"]; ok && idVal != nil {
				dstLastID = idVal
				if _, exists := srcIDs[fmt.Sprint(idVal)]; !exists {
					if _, dErr := dstCol.DeleteOne(ctx, datastore.Eq("_id", idVal)); dErr != nil {
						return fmt.Errorf("reconcile delete %s: %w", colName, dErr)
					}
				}
			}
		}
		if int64(len(docs)) < pageSize {
			break
		}
	}
	return nil
}

func (e *Engine) catchUpCollectionDelta(ctx context.Context, srcDS, dstDS datastore.Store, colName string, watermarkMs int64) error {
	srcCol := srcDS.Collection(colName)
	dstCol := dstDS.Collection(colName)
	deltaFilter := datastore.Or(
		datastore.Gte("updatedAt", watermarkMs),
		datastore.Gte("editDateTime", watermarkMs),
		datastore.Gte("createdAt", watermarkMs),
	)
	docs, err := datastore.FindAll[map[string]any](ctx, srcCol, deltaFilter, datastore.WithPrimaryRead())
	if err != nil {
		return fmt.Errorf("delta catchup query %s: %w", colName, err)
	}
	// rtt-guard:bounded delta upsert for documents changed during migration window
	for _, m := range docs {
		if idVal, ok := m["_id"]; ok {
			if _, rErr := dstCol.Replace(ctx, datastore.Eq("_id", idVal), m, datastore.WithUpsert(true)); rErr != nil {
				return rErr
			}
		}
	}
	return nil
}

func (e *Engine) performBindingCutover(ctx context.Context, rec *JobRecord) error {
	if e.coord == nil || e.manager == nil {
		return errors.New("topology manager unavailable for cutover")
	}
	rec.Status = StatusCuttingOver
	rec.Progress.CurrentPhase = "cutting_over"
	_ = e.saveJob(ctx, rec)

	doc := e.coord.TopologyDocumentCopy()
	nextRoles := doc.Roles
	nextBindings := doc.Clone().Bindings
	if nextBindings == nil {
		nextBindings = map[string]storage.DomainBinding{}
	}

	kind := rec.Kind.ExpectedStoreKind()
	if rec.Options.BindRole != "" {
		switch rec.Options.BindRole {
		case storage.RoleData:
			nextRoles.Data = rec.TargetStoreID
		case storage.RoleAudit:
			nextRoles.Audit = rec.TargetStoreID
		case storage.RoleJobs:
			nextRoles.Jobs = rec.TargetStoreID
		case storage.RoleCache:
			nextRoles.Cache = rec.TargetStoreID
		case storage.RoleBlob:
			nextRoles.Blob = rec.TargetStoreID
		case storage.RolePubSub:
			nextRoles.PubSub = rec.TargetStoreID
		}
	} else if len(rec.Options.Owners) > 0 {
		for _, owner := range rec.Options.Owners {
			b := nextBindings[owner]
			switch kind {
			case storage.KindDatastore:
				b.Datastore = rec.TargetStoreID
			case storage.KindCache:
				b.Cache = rec.TargetStoreID
			case storage.KindBlob:
				b.Blob = rec.TargetStoreID
			case storage.KindPubSub:
				b.PubSub = rec.TargetStoreID
			}
			nextBindings[owner] = b
		}
	} else {
		// Whole-role switch matching the source store ID.
		switch kind {
		case storage.KindDatastore:
			if nextRoles.Data == rec.SourceStoreID {
				nextRoles.Data = rec.TargetStoreID
			}
			if nextRoles.Audit == rec.SourceStoreID {
				nextRoles.Audit = rec.TargetStoreID
			}
			if nextRoles.Jobs == rec.SourceStoreID {
				nextRoles.Jobs = rec.TargetStoreID
			}
		case storage.KindCache:
			nextRoles.Cache = rec.TargetStoreID
		case storage.KindBlob:
			nextRoles.Blob = rec.TargetStoreID
		case storage.KindPubSub:
			nextRoles.PubSub = rec.TargetStoreID
		}
	}

	_, err := e.manager.ApplyBindings(ctx, nextRoles, nextBindings)
	return err
}

func (e *Engine) execDatastoreStandbySync(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if e.coord == nil {
		return errors.New("mobility coordinator unavailable")
	}
	doc := e.coord.TopologyDocumentCopy()
	descs, cols, _ := e.resolveDatastoreScope(doc, rec.SourceStoreID, rec.Options.Owners)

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
	if srcOpened.Datastore == nil || dstOpened.Datastore == nil {
		return errors.New("mobility: datastore handle unavailable on source or target")
	}

	if err := ensureTargetTablesOnly(ctx, descs, dstOpened.Datastore); err != nil {
		return err
	}

	rec.Status = StatusCopying
	rec.Progress.CurrentPhase = "standby_sync"
	rec.Progress.ProcessedItems = 0
	rec.Progress.ProcessedBytes = 0
	rec.Progress.VerifiedItems = 0
	rec.Progress.SourceHashes = map[string]string{}
	rec.Progress.TargetHashes = map[string]string{}
	if err := e.saveJob(ctx, rec); err != nil {
		return err
	}

	const pageSize = int64(500)
	// rtt-guard:bounded incremental warm standby sync across domain collections
	for _, colName := range cols {
		if colName == "" || colName == JobsCollection {
			continue
		}
		if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
			return sigErr
		} else if sig == StatusPaused || sig == StatusCancelled {
			return nil
		}

		srcCol := srcOpened.Datastore.Collection(colName)
		dstCol := dstOpened.Datastore.Collection(colName)
		srcIDs := make(map[string]struct{})
		var lastID any
		var colBytes int64
		var colDocs int64

		for {
			var (
				docs []map[string]any
				err  error
			)
			if lastID != nil {
				docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else {
				docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			}
			if err != nil {
				return fmt.Errorf("standby sync read %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			batch := make([]any, 0, len(docs))
			for _, d := range docs {
				if idVal, ok := d["_id"]; ok && idVal != nil {
					srcIDs[fmt.Sprint(idVal)] = struct{}{}
					lastID = idVal
				}
				if raw, mErr := json.Marshal(d); mErr == nil {
					colBytes += int64(len(raw))
				}
				batch = append(batch, d)
			}
			if err := datastore.UpsertBatch(ctx, dstOpened.Datastore, colName, batch); err != nil {
				return fmt.Errorf("standby sync upsert %s: %w", colName, err)
			}
			colDocs += int64(len(docs))
			if int64(len(docs)) < pageSize {
				break
			}
		}

		// Delete reconciliation: remove target documents deleted from source.
		var dstLastID any
		for {
			var (
				docs []map[string]any
				err  error
			)
			if dstLastID != nil {
				docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.Gt("_id", dstLastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithProjection("_id"), datastore.WithPrimaryRead())
			} else {
				docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithProjection("_id"), datastore.WithPrimaryRead())
			}
			if err != nil {
				return fmt.Errorf("standby sync target scan %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			for _, d := range docs {
				if idVal, ok := d["_id"]; ok && idVal != nil {
					dstLastID = idVal
					if _, exists := srcIDs[fmt.Sprint(idVal)]; !exists {
						if _, dErr := dstCol.DeleteOne(ctx, datastore.Eq("_id", idVal)); dErr != nil {
							return fmt.Errorf("standby sync delete %s/%v: %w", colName, idVal, dErr)
						}
					}
				}
			}
			if int64(len(docs)) < pageSize {
				break
			}
		}

		rec.Progress.ProcessedItems += colDocs
		rec.Progress.ProcessedBytes += colBytes
		rec.Progress.CurrentItem = colName
		if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
			return err
		}
	}

	if rec.Progress.ProcessedItems > rec.Progress.TotalItems {
		rec.Progress.TotalItems = rec.Progress.ProcessedItems
	}
	if err := ensureTargetIndexesOnly(ctx, descs, dstOpened.Datastore); err != nil {
		return err
	}
	return e.verifyCollections(ctx, rec, srcOpened.Datastore, dstOpened.Datastore, cols, false, nil, true)
}

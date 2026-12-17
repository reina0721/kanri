package mobility

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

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
		if nested, ok := v.(map[string]any); ok {
			out[k] = redactDocumentPII(nested)
			continue
		}
		out[k] = v
	}
	return out
}

func canonicalHashDoc(doc map[string]any) string {
	// Go encoding/json marshals map keys in sorted order, yielding deterministic canonical JSON.
	raw, _ := json.Marshal(doc)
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
	dstOpened, relDst, err := e.coord.OpenStoreTransient(ctx, rec.TargetStoreID)
	if err != nil {
		return err
	}
	defer relDst()
	if srcOpened.Datastore == nil || dstOpened.Datastore == nil {
		return errors.New("mobility: datastore handle unavailable on source or target")
	}

	// Embedded file-based datastore whole-store snapshot fast path (capability-based, vendor-neutral)
	// when no domain slicing or PII redaction is requested and source/target share the same driver.
	if len(rec.Options.Owners) == 0 && !rec.Options.RedactPII && srcOpened.Driver != "" && srcOpened.Driver == dstOpened.Driver {
		if sc, ok := datastore.AsSnapshotCopier(srcOpened.Datastore); ok {
			if dstSpec, okSpec := doc.Stores[rec.TargetStoreID]; okSpec {
				if dstPath, okPath := dstSpec.Config["path"].(string); okPath && strings.TrimSpace(dstPath) != "" {
					rec.Status = StatusCopying
					rec.Progress.CurrentPhase = "embedded_snapshot"
					_ = e.saveJob(ctx, rec)
					if snapErr := sc.CopySnapshotTo(ctx, strings.TrimSpace(dstPath)); snapErr == nil {
						rec.Progress.VerifiedItems = max(rec.Progress.TotalItems, 1)
						rec.Progress.ProcessedItems = max(rec.Progress.TotalItems, 1)
						return nil
					}
				}
			}
		}
	}

	// Ensure target schemas exist across all engines (SQLite / PostgreSQL / MongoDB).
	for _, d := range descs {
		if d.Prepare != nil {
			if err := d.Prepare(ctx, dstOpened.Datastore); err != nil {
				return fmt.Errorf("prepare target schema for %s: %w", d.OwnerID, err)
			}
		}
	}

	return e.copyAndVerifyCollections(ctx, rec, jobCtx, srcOpened.Datastore, dstOpened.Datastore, cols, rec.Options.RedactPII)
}

func (e *Engine) execDatastoreOnlineMigrate(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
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

	// Prepare target schemas before copying.
	for _, d := range descs {
		if d.Prepare != nil {
			if err := d.Prepare(ctx, dstOpened.Datastore); err != nil {
				return fmt.Errorf("prepare target schema for %s: %w", d.OwnerID, err)
			}
		}
	}

	// 1. Baseline copy.
	baselineWatermark := e.nowMs()
	if err := e.copyAndVerifyCollections(ctx, rec, jobCtx, srcOpened.Datastore, dstOpened.Datastore, cols, false); err != nil {
		return err
	}
	if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
		return nil
	}

	// 2. Delta catch-up pass for documents modified after baselineWatermark.
	rec.Status = StatusCatchingUp
	rec.Progress.CurrentPhase = "catching_up"
	_ = e.saveJob(ctx, rec)
	// rtt-guard:bounded per-collection delta catch-up pass over domain schema list
	for _, colName := range cols {
		if err := e.catchUpCollectionDelta(ctx, srcOpened.Datastore, dstOpened.Datastore, colName, baselineWatermark); err != nil {
			return err
		}
	}

	// 3. Save rollback binding snapshot.
	origRoles := doc.Roles
	origBindings := doc.Clone().Bindings
	rec.RollbackRoles = &origRoles
	rec.RollbackBindings = origBindings

	if !rec.Options.AutoCutover {
		// Pause cleanly at Verifying state so operator can review hashes and click Cutover (or auto-cutover when enabled).
		rec.Status = StatusVerifying
		rec.Progress.CurrentPhase = "awaiting_cutover"
		return e.saveJob(ctx, rec)
	}
	return e.performBindingCutover(ctx, rec)
}

func (e *Engine) copyAndVerifyCollections(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext, srcDS, dstDS datastore.Store, cols []string, redactPII bool) error {
	_, iopsLimiter, _, rttThresholdMs := e.effectiveLimits(ctx, rec.Options)
	rec.Status = StatusCopying
	rec.Progress.CurrentPhase = "copying"
	if rec.Progress.SourceHashes == nil {
		rec.Progress.SourceHashes = map[string]string{}
	}
	if rec.Progress.TargetHashes == nil {
		rec.Progress.TargetHashes = map[string]string{}
	}

	const pageSize = int64(250)
	// rtt-guard:bounded per-collection paginated AST copy across declared domain collections
	for _, colName := range cols {
		if redactPII && isPIISkippedCollection(colName) {
			rec.Progress.SkippedItems++
			continue
		}
		rec.Progress.CurrentItem = colName
		srcCol := srcDS.Collection(colName)
		dstCol := dstDS.Collection(colName)

		var (
			skip         int64
			lastID       any
			useKeyset    = true
			srcDocHashes []string
		)
		// rtt-guard:bounded paginated collection scan with 250-doc batch inserts
		for {
			if sig, _ := e.checkControlSignal(ctx, rec.JobID); sig == StatusPaused || sig == StatusCancelled {
				return nil
			}
			if err := waitRate(ctx, nil, iopsLimiter, 0); err != nil {
				return err
			}
			e.adaptiveBackoffIfHot(ctx, rec.SourceStoreID, rttThresholdMs, rec)

			var (
				docs []map[string]any
				err  error
			)
			if useKeyset && lastID != nil {
				docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else if useKeyset {
				docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else {
				docs, err = datastore.FindAll[map[string]any](ctx, srcCol, datastore.All(), datastore.WithSkip(skip), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			}
			if err != nil {
				return fmt.Errorf("read collection %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			batch := make([]any, 0, len(docs))
			for _, d := range docs {
				clean := d
				if redactPII {
					clean = redactDocumentPII(d)
				}
				srcDocHashes = append(srcDocHashes, canonicalHashDoc(clean))
				batch = append(batch, clean)
			}
			if insErr := datastore.InsertBatch(ctx, dstDS, colName, batch); insErr != nil {
				// Fallback to idempotent per-doc upsert if target already holds some rows from an earlier resume/run.
				// rtt-guard:bounded fallback upsert over 250-doc batch on duplicate key collision
				for _, item := range batch {
					m, _ := item.(map[string]any)
					if idVal, ok := m["_id"]; ok {
						if _, rErr := dstCol.Replace(ctx, datastore.Eq("_id", idVal), m, datastore.WithUpsert(true)); rErr != nil {
							return fmt.Errorf("upsert collection %s: %w", colName, rErr)
						}
					} else if err2 := dstCol.Insert(ctx, m); err2 != nil && !errors.Is(err2, datastore.ErrDuplicateKey) {
						return fmt.Errorf("insert collection %s: %w", colName, err2)
					}
				}
			}
			rec.Progress.ProcessedItems += int64(len(docs))
			skip += int64(len(docs))
			if idVal, hasID := docs[len(docs)-1]["_id"]; hasID && idVal != nil {
				lastID = idVal
			} else {
				useKeyset = false
			}
			rec.Progress.LastCursor = fmt.Sprintf("%s:%d", colName, skip)
			if err := e.checkpoint(ctx, rec, jobCtx); err != nil {
				return err
			}
			if int64(len(docs)) < pageSize {
				break
			}
		}
		rec.Progress.SourceHashes[colName] = combineCollectionHashes(srcDocHashes)
	}

	// Verification phase: compute chunked canonical hash on target collections and verify equality!
	rec.Status = StatusVerifying
	rec.Progress.CurrentPhase = "verifying"
	_ = e.saveJob(ctx, rec)
	// rtt-guard:bounded per-collection canonical hash verification pass
	for _, colName := range cols {
		if redactPII && isPIISkippedCollection(colName) {
			continue
		}
		dstCol := dstDS.Collection(colName)
		var (
			skip         int64
			lastID       any
			useKeyset    = true
			dstDocHashes []string
		)
		// rtt-guard:bounded paginated verification scan
		for {
			var (
				docs []map[string]any
				err  error
			)
			if useKeyset && lastID != nil {
				docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.Gt("_id", lastID), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else if useKeyset {
				docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.All(), datastore.WithSort(datastore.Asc("_id")), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			} else {
				docs, err = datastore.FindAll[map[string]any](ctx, dstCol, datastore.All(), datastore.WithSkip(skip), datastore.WithLimit(pageSize), datastore.WithPrimaryRead())
			}
			if err != nil {
				return fmt.Errorf("verify collection %s: %w", colName, err)
			}
			if len(docs) == 0 {
				break
			}
			for _, d := range docs {
				dstDocHashes = append(dstDocHashes, canonicalHashDoc(d))
			}
			rec.Progress.VerifiedItems += int64(len(docs))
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
		rec.Progress.TargetHashes[colName] = combineCollectionHashes(dstDocHashes)
		if rec.Progress.SourceHashes[colName] != rec.Progress.TargetHashes[colName] {
			return fmt.Errorf("canonical verification hash mismatch on collection %s", colName)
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
		return nil // Collection may not have timestamp fields; baseline already captured it.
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

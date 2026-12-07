package embedded

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.etcd.io/bbolt"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (e *Engine) handleCommand(cmdDoc bson.D, sequences map[string][]bson.D) bson.D {
	if len(cmdDoc) == 0 {
		return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "empty command document"})
	}
	cmdName := cmdDoc[0].Key
	cmdArg := cmdDoc[0].Value
	dbName := "admin"
	if dbVal, ok := docLookup(cmdDoc, "$db"); ok {
		if s, ok := asString(dbVal); ok && s != "" {
			dbName = s
		}
	}
	now := bson.NewDateTimeFromTime(time.Now().UTC())

	// Fast-path non-locking handshake / admin ping commands.
	switch strings.ToLower(cmdName) {
	case "hello", "ismaster":
		reply := bson.D{
			{Key: "isWritablePrimary", Value: true},
			{Key: "ismaster", Value: true},
			{Key: "maxBsonObjectSize", Value: int32(16 * 1024 * 1024)},
			{Key: "maxMessageSizeBytes", Value: int32(48 * 1024 * 1024)},
			{Key: "maxWriteBatchSize", Value: int32(100000)},
			{Key: "localTime", Value: now},
			{Key: "logicalSessionTimeoutMinutes", Value: int32(30)},
			{Key: "minWireVersion", Value: int32(0)},
			{Key: "maxWireVersion", Value: int32(21)},
			{Key: "readOnly", Value: false},
			{Key: "setName", Value: "kanri-embedded"},
			{Key: "setVersion", Value: int32(1)},
			{Key: "hosts", Value: bson.A{"kanri-embedded.internal:27017"}},
			{Key: "me", Value: "kanri-embedded.internal:27017"},
			{Key: "primary", Value: "kanri-embedded.internal:27017"},
			{Key: "ok", Value: float64(1)},
		}
		if hok, ok := docLookup(cmdDoc, "helloOk"); ok && isTruthy(hok) {
			reply = append(reply, bson.E{Key: "helloOk", Value: true})
		}
		return reply
	case "ping":
		return bson.D{{Key: "ok", Value: float64(1)}}
	case "buildinfo":
		return bson.D{
			{Key: "version", Value: "8.0.0-kanri-embedded"},
			{Key: "versionArray", Value: bson.A{int32(8), int32(0), int32(0), int32(0)}},
			{Key: "ok", Value: float64(1)},
		}
	case "endsessions":
		return bson.D{{Key: "ok", Value: float64(1)}}
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return errReply(&mongoErr{Code: 11600, CodeName: "InterruptedAtShutdown", Message: "embedded database engine closed"})
	}

	// Resolve optional transaction context.
	tx, hasTx, txKeyVal, txErr := e.resolveTxLocked(cmdDoc)
	if txErr != nil {
		return errReply(txErr)
	}

	switch cmdName {
	case "commitTransaction":
		if !hasTx {
			return bson.D{{Key: "ok", Value: float64(1)}}
		}
		if err := e.commitTransactionLocked(txKeyVal, now); err != nil {
			return errReply(err)
		}
		return bson.D{{Key: "ok", Value: float64(1)}}

	case "abortTransaction":
		if hasTx {
			delete(e.txs, txKeyVal)
		}
		return bson.D{{Key: "ok", Value: float64(1)}}

	case "insert":
		coll, _ := asString(cmdArg)
		return e.cmdInsertLocked(dbName, coll, cmdDoc, sequences, tx, now)

	case "find":
		coll, _ := asString(cmdArg)
		return e.cmdFindLocked(dbName, coll, cmdDoc, tx, now)

	case "getMore":
		return e.cmdGetMoreLocked(cmdArg, cmdDoc)

	case "killCursors":
		return e.cmdKillCursorsLocked(cmdDoc)

	case "update":
		coll, _ := asString(cmdArg)
		return e.cmdUpdateLocked(dbName, coll, cmdDoc, sequences, tx, now)

	case "delete":
		coll, _ := asString(cmdArg)
		return e.cmdDeleteLocked(dbName, coll, cmdDoc, sequences, tx, now)

	case "findAndModify", "findandmodify":
		coll, _ := asString(cmdArg)
		return e.cmdFindAndModifyLocked(dbName, coll, cmdDoc, tx, now)

	case "count":
		coll, _ := asString(cmdArg)
		return e.cmdCountLocked(dbName, coll, cmdDoc, tx, now)

	case "aggregate":
		coll, _ := asString(cmdArg)
		return e.cmdAggregateLocked(dbName, coll, cmdDoc, tx, now)

	case "createIndexes":
		coll, _ := asString(cmdArg)
		return e.cmdCreateIndexesLocked(dbName, coll, cmdDoc, now)

	case "listIndexes":
		coll, _ := asString(cmdArg)
		return e.cmdListIndexesLocked(dbName, coll)

	case "dropIndexes":
		coll, _ := asString(cmdArg)
		return e.cmdDropIndexesLocked(dbName, coll, cmdDoc)

	case "listCollections":
		return e.cmdListCollectionsLocked(dbName, cmdDoc, now)

	case "drop":
		coll, _ := asString(cmdArg)
		return e.cmdDropLocked(dbName, coll)

	case "dropDatabase":
		return e.cmdDropDatabaseLocked(dbName)

	case "create":
		coll, _ := asString(cmdArg)
		return e.cmdCreateCollectionLocked(dbName, coll)

	default:
		return errReply(&mongoErr{
			Code:     59,
			CodeName: "CommandNotFound",
			Message:  fmt.Sprintf("unsupported embedded command %q", cmdName),
		})
	}
}

func (e *Engine) resolveTxLocked(cmdDoc bson.D) (*txState, bool, txKey, error) {
	acRaw, hasAC := docLookup(cmdDoc, "autocommit")
	if !hasAC || isTruthy(acRaw) {
		return nil, false, txKey{}, nil
	}
	lsidRaw, hasLsid := docLookup(cmdDoc, "lsid")
	txnNumRaw, hasTxn := docLookup(cmdDoc, "txnNumber")
	if !hasLsid || !hasTxn {
		return nil, false, txKey{}, nil
	}
	lsidDoc, ok := asDoc(lsidRaw)
	if !ok {
		return nil, false, txKey{}, &mongoErr{Code: 2, CodeName: "BadValue", Message: "invalid lsid"}
	}
	idVal, _ := docLookup(lsidDoc, "id")
	var sid string
	switch x := idVal.(type) {
	case bson.Binary:
		sid = hex.EncodeToString(x.Data)
	case []byte:
		sid = hex.EncodeToString(x)
	default:
		sid = fmt.Sprint(idVal)
	}
	txnNum, _ := asInt64(txnNumRaw)
	key := txKey{sessionID: sid, txnNumber: txnNum}

	if startRaw, hasStart := docLookup(cmdDoc, "startTransaction"); hasStart && isTruthy(startRaw) {
		tx := newTxState(e.commitVersion)
		e.txs[key] = tx
		return tx, true, key, nil
	}
	tx, ok := e.txs[key]
	if !ok {
		// commitTransaction/abortTransaction on an empty/no-op transaction is valid.
		if cmdDoc[0].Key == "commitTransaction" || cmdDoc[0].Key == "abortTransaction" {
			return nil, true, key, nil
		}
		tx = newTxState(e.commitVersion)
		e.txs[key] = tx
	}
	return tx, true, key, nil
}

func extractDocsParam(cmdDoc bson.D, sequences map[string][]bson.D, key string) []bson.D {
	if seq, ok := sequences[key]; ok {
		return seq
	}
	raw, ok := docLookup(cmdDoc, key)
	if !ok {
		return nil
	}
	arr, ok := asArray(raw)
	if !ok {
		return nil
	}
	out := make([]bson.D, 0, len(arr))
	for _, item := range arr {
		if d, ok := asDoc(item); ok {
			out = append(out, d)
		}
	}
	return out
}

func (e *Engine) cmdInsertLocked(dbName, coll string, cmdDoc bson.D, sequences map[string][]bson.D, tx *txState, now bson.DateTime) bson.D {
	docs := extractDocsParam(cmdDoc, sequences, "documents")
	ordered := true
	if o, ok := docLookup(cmdDoc, "ordered"); ok {
		ordered = isTruthy(o)
	}
	ck := collKey{db: dbName, coll: coll}
	ns := fmt.Sprintf("%s.%s", dbName, coll)

	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	indexes, err := e.readIndexesLocked(dbName, coll)
	if err != nil {
		return errReply(err)
	}

	mutations := make(map[string]bson.D)
	var inserted int32
	var writeErrors bson.A

	for i, raw := range docs {
		doc := cloneDoc(raw)
		if _, hasID := docLookup(doc, "_id"); !hasID {
			doc = append(bson.D{{Key: "_id", Value: bson.NewObjectID()}}, doc...)
		}
		idVal, _ := docLookup(doc, "_id")
		idKeyBytes, err := canonicalIDKey(idVal)
		if err != nil {
			return errReply(err)
		}
		idKey := string(idKeyBytes)

		if _, dup := existing[idKey]; dup {
			writeErrors = append(writeErrors, bson.D{
				{Key: "index", Value: int32(i)},
				{Key: "code", Value: int32(11000)},
				{Key: "errmsg", Value: fmt.Sprintf("E11000 duplicate key error collection: %s index: _id_", ns)},
			})
			if ordered {
				break
			}
			continue
		}
		if err := checkUniqueConstraints(ns, indexes, existing, doc, "", now); err != nil {
			code := int32(11000)
			if me, ok := err.(*mongoErr); ok {
				code = me.Code
			}
			writeErrors = append(writeErrors, bson.D{
				{Key: "index", Value: int32(i)},
				{Key: "code", Value: code},
				{Key: "errmsg", Value: err.Error()},
			})
			if ordered {
				break
			}
			continue
		}
		existing[idKey] = doc
		mutations[idKey] = doc
		inserted++
	}

	if tx != nil {
		for k, d := range mutations {
			tx.stageWrite(ck, k, d)
		}
	} else if err := e.persistMutationsLocked(ck, mutations); err != nil {
		return errReply(err)
	}

	reply := bson.D{
		{Key: "n", Value: inserted},
		{Key: "ok", Value: float64(1)},
	}
	if len(writeErrors) > 0 {
		reply = append(reply, bson.E{Key: "writeErrors", Value: writeErrors})
	}
	return reply
}

func (e *Engine) cmdFindLocked(dbName, coll string, cmdDoc bson.D, tx *txState, now bson.DateTime) bson.D {
	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	var filter bson.D
	if f, ok := docLookup(cmdDoc, "filter"); ok {
		filter, _ = asDoc(f)
	}
	matched := make([]bson.D, 0, len(existing))
	// Iterate in deterministic key order before sorting.
	keys := make([]string, 0, len(existing))
	for k := range existing {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		d := existing[k]
		ok, err := matchFilter(d, filter, now)
		if err != nil {
			return errReply(err)
		}
		if ok {
			matched = append(matched, cloneDoc(d))
		}
	}

	if s, ok := docLookup(cmdDoc, "sort"); ok {
		if sortSpec, ok := asDoc(s); ok {
			sortDocs(matched, sortSpec)
		}
	}
	if sk, ok := docLookup(cmdDoc, "skip"); ok {
		if n, ok := asInt64(sk); ok && n > 0 {
			if int(n) >= len(matched) {
				matched = nil
			} else {
				matched = matched[n:]
			}
		}
	}
	if lim, ok := docLookup(cmdDoc, "limit"); ok {
		if n, ok := asInt64(lim); ok && n > 0 && int(n) < len(matched) {
			matched = matched[:n]
		}
	}
	if pr, ok := docLookup(cmdDoc, "projection"); ok {
		if proj, ok := asDoc(pr); ok && len(proj) > 0 {
			for i := range matched {
				matched[i] = applyProjection(matched[i], proj)
			}
		}
	}
	batchSize := 0
	if bs, ok := docLookup(cmdDoc, "batchSize"); ok {
		if n, ok := asInt64(bs); ok && n > 0 {
			batchSize = int(n)
		}
	}
	singleBatch := false
	if sb, ok := docLookup(cmdDoc, "singleBatch"); ok {
		singleBatch = isTruthy(sb)
	}
	return e.makeCursorReplyLocked(fmt.Sprintf("%s.%s", dbName, coll), matched, batchSize, singleBatch)
}

func (e *Engine) makeCursorReplyLocked(ns string, docs []bson.D, batchSize int, singleBatch bool) bson.D {
	limit := len(docs)
	if !singleBatch && batchSize > 0 && batchSize < limit {
		limit = batchSize
	}
	first := make(bson.A, limit)
	for i := 0; i < limit; i++ {
		first[i] = docs[i]
	}
	var cursorID int64
	if limit < len(docs) {
		e.nextCursorID++
		cursorID = e.nextCursorID
		e.cursors[cursorID] = &cursorState{ns: ns, remaining: docs[limit:]}
	}
	return bson.D{
		{Key: "cursor", Value: bson.D{
			{Key: "firstBatch", Value: first},
			{Key: "id", Value: cursorID},
			{Key: "ns", Value: ns},
		}},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdGetMoreLocked(cmdArg any, cmdDoc bson.D) bson.D {
	cid, _ := asInt64(cmdArg)
	cs, ok := e.cursors[cid]
	if !ok {
		return errReply(&mongoErr{Code: 43, CodeName: "CursorNotFound", Message: fmt.Sprintf("cursor id %d not found", cid)})
	}
	batchSize := len(cs.remaining)
	if bs, ok := docLookup(cmdDoc, "batchSize"); ok {
		if n, ok := asInt64(bs); ok && n > 0 && int(n) < batchSize {
			batchSize = int(n)
		}
	}
	next := make(bson.A, batchSize)
	for i := 0; i < batchSize; i++ {
		next[i] = cs.remaining[i]
	}
	cs.remaining = cs.remaining[batchSize:]
	outID := cid
	if len(cs.remaining) == 0 {
		delete(e.cursors, cid)
		outID = 0
	}
	return bson.D{
		{Key: "cursor", Value: bson.D{
			{Key: "nextBatch", Value: next},
			{Key: "id", Value: outID},
			{Key: "ns", Value: cs.ns},
		}},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdKillCursorsLocked(cmdDoc bson.D) bson.D {
	var killed bson.A
	if raw, ok := docLookup(cmdDoc, "cursors"); ok {
		if arr, ok := asArray(raw); ok {
			for _, item := range arr {
				if cid, ok := asInt64(item); ok {
					if _, exists := e.cursors[cid]; exists {
						delete(e.cursors, cid)
						killed = append(killed, cid)
					}
				}
			}
		}
	}
	return bson.D{
		{Key: "cursorsKilled", Value: killed},
		{Key: "cursorsNotFound", Value: bson.A{}},
		{Key: "cursorsAlive", Value: bson.A{}},
		{Key: "cursorsUnknown", Value: bson.A{}},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdUpdateLocked(dbName, coll string, cmdDoc bson.D, sequences map[string][]bson.D, tx *txState, now bson.DateTime) bson.D {
	updates := extractDocsParam(cmdDoc, sequences, "updates")
	ordered := true
	if o, ok := docLookup(cmdDoc, "ordered"); ok {
		ordered = isTruthy(o)
	}
	ck := collKey{db: dbName, coll: coll}
	ns := fmt.Sprintf("%s.%s", dbName, coll)

	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	indexes, err := e.readIndexesLocked(dbName, coll)
	if err != nil {
		return errReply(err)
	}

	mutations := make(map[string]bson.D)
	var totalMatched int32
	var totalModified int32
	var upserted bson.A
	var writeErrors bson.A

	for i, spec := range updates {
		var filter bson.D
		if q, ok := docLookup(spec, "q"); ok {
			filter, _ = asDoc(q)
		}
		uSpec, _ := docLookup(spec, "u")
		multi := false
		if m, ok := docLookup(spec, "multi"); ok {
			multi = isTruthy(m)
		}
		upsert := false
		if up, ok := docLookup(spec, "upsert"); ok {
			upsert = isTruthy(up)
		}

		keys := make([]string, 0, len(existing))
		for k := range existing {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		matchedKeys := make([]string, 0)
		var matchErr error
		for _, k := range keys {
			m, err := matchFilter(existing[k], filter, now)
			if err != nil {
				matchErr = err
				break
			}
			if m {
				matchedKeys = append(matchedKeys, k)
				if !multi {
					break
				}
			}
		}
		if matchErr != nil {
			writeErrors = append(writeErrors, bson.D{
				{Key: "index", Value: int32(i)},
				{Key: "code", Value: int32(2)},
				{Key: "errmsg", Value: matchErr.Error()},
			})
			if ordered {
				break
			}
			continue
		}

		if len(matchedKeys) == 0 {
			if !upsert {
				continue
			}
			base := seedUpsertDoc(filter)
			updated, err := applyUpdate(base, uSpec, true, now)
			if err != nil {
				writeErrors = append(writeErrors, bson.D{
					{Key: "index", Value: int32(i)},
					{Key: "code", Value: int32(2)},
					{Key: "errmsg", Value: err.Error()},
				})
				if ordered {
					break
				}
				continue
			}
			idVal, _ := docLookup(updated, "_id")
			idKeyBytes, err := canonicalIDKey(idVal)
			if err != nil {
				return errReply(err)
			}
			idKey := string(idKeyBytes)
			if err := checkUniqueConstraints(ns, indexes, existing, updated, "", now); err != nil {
				writeErrors = append(writeErrors, bson.D{
					{Key: "index", Value: int32(i)},
					{Key: "code", Value: int32(11000)},
					{Key: "errmsg", Value: err.Error()},
				})
				if ordered {
					break
				}
				continue
			}
			existing[idKey] = updated
			mutations[idKey] = updated
			totalMatched++
			upserted = append(upserted, bson.D{
				{Key: "index", Value: int32(i)},
				{Key: "_id", Value: idVal},
			})
			continue
		}

		failed := false
		for _, k := range matchedKeys {
			orig := existing[k]
			updated, err := applyUpdate(orig, uSpec, false, now)
			if err != nil {
				writeErrors = append(writeErrors, bson.D{
					{Key: "index", Value: int32(i)},
					{Key: "code", Value: int32(2)},
					{Key: "errmsg", Value: err.Error()},
				})
				failed = true
				break
			}
			if err := checkUniqueConstraints(ns, indexes, existing, updated, k, now); err != nil {
				writeErrors = append(writeErrors, bson.D{
					{Key: "index", Value: int32(i)},
					{Key: "code", Value: int32(11000)},
					{Key: "errmsg", Value: err.Error()},
				})
				failed = true
				break
			}
			totalMatched++
			origBytes, _ := bson.Marshal(orig)
			updBytes, _ := bson.Marshal(updated)
			if !bytes.Equal(origBytes, updBytes) {
				totalModified++
			}
			existing[k] = updated
			mutations[k] = updated
		}
		if failed && ordered {
			break
		}
	}

	if tx != nil {
		for k, d := range mutations {
			tx.stageWrite(ck, k, d)
		}
	} else if err := e.persistMutationsLocked(ck, mutations); err != nil {
		return errReply(err)
	}

	reply := bson.D{
		{Key: "n", Value: totalMatched},
		{Key: "nModified", Value: totalModified},
		{Key: "ok", Value: float64(1)},
	}
	if len(upserted) > 0 {
		reply = append(reply, bson.E{Key: "upserted", Value: upserted})
	}
	if len(writeErrors) > 0 {
		reply = append(reply, bson.E{Key: "writeErrors", Value: writeErrors})
	}
	return reply
}

func (e *Engine) cmdDeleteLocked(dbName, coll string, cmdDoc bson.D, sequences map[string][]bson.D, tx *txState, now bson.DateTime) bson.D {
	deletes := extractDocsParam(cmdDoc, sequences, "deletes")
	ck := collKey{db: dbName, coll: coll}

	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}

	mutations := make(map[string]bson.D)
	var deleted int32
	for _, spec := range deletes {
		var filter bson.D
		if q, ok := docLookup(spec, "q"); ok {
			filter, _ = asDoc(q)
		}
		limit := int64(0)
		if l, ok := docLookup(spec, "limit"); ok {
			limit, _ = asInt64(l)
		}
		keys := make([]string, 0, len(existing))
		for k := range existing {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var count int64
		for _, k := range keys {
			m, err := matchFilter(existing[k], filter, now)
			if err != nil {
				return errReply(err)
			}
			if !m {
				continue
			}
			delete(existing, k)
			mutations[k] = nil
			deleted++
			count++
			if limit > 0 && count >= limit {
				break
			}
		}
	}

	if tx != nil {
		for k := range mutations {
			tx.stageDelete(ck, k)
		}
	} else if err := e.persistMutationsLocked(ck, mutations); err != nil {
		return errReply(err)
	}

	return bson.D{
		{Key: "n", Value: deleted},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdFindAndModifyLocked(dbName, coll string, cmdDoc bson.D, tx *txState, now bson.DateTime) bson.D {
	ck := collKey{db: dbName, coll: coll}
	ns := fmt.Sprintf("%s.%s", dbName, coll)

	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	indexes, err := e.readIndexesLocked(dbName, coll)
	if err != nil {
		return errReply(err)
	}

	var filter bson.D
	if q, ok := docLookup(cmdDoc, "query"); ok {
		filter, _ = asDoc(q)
	}
	var sortSpec bson.D
	if s, ok := docLookup(cmdDoc, "sort"); ok {
		sortSpec, _ = asDoc(s)
	}
	var proj bson.D
	if p, ok := docLookup(cmdDoc, "fields"); ok {
		proj, _ = asDoc(p)
	}
	remove := false
	if r, ok := docLookup(cmdDoc, "remove"); ok {
		remove = isTruthy(r)
	}
	returnNew := false
	if n, ok := docLookup(cmdDoc, "new"); ok {
		returnNew = isTruthy(n)
	}
	upsert := false
	if u, ok := docLookup(cmdDoc, "upsert"); ok {
		upsert = isTruthy(u)
	}
	updateSpec, hasUpdate := docLookup(cmdDoc, "update")

	type entry struct {
		key string
		doc bson.D
	}
	keys := make([]string, 0, len(existing))
	for k := range existing {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var candidates []entry
	for _, k := range keys {
		m, err := matchFilter(existing[k], filter, now)
		if err != nil {
			return errReply(err)
		}
		if m {
			candidates = append(candidates, entry{key: k, doc: cloneDoc(existing[k])})
		}
	}

	if len(candidates) > 1 && len(sortSpec) > 0 {
		slices.SortStableFunc(candidates, func(a, b entry) int {
			for _, spec := range sortSpec {
				dir := int64(1)
				if n, ok := asInt64(spec.Value); ok && n < 0 {
					dir = -1
				}
				va, _ := extractSingleField(a.doc, spec.Key)
				vb, _ := extractSingleField(b.doc, spec.Key)
				va = sortComparable(va, dir)
				vb = sortComparable(vb, dir)
				if c := compareBSONValues(va, vb); c != 0 {
					if dir < 0 {
						return -c
					}
					return c
				}
			}
			return 0
		})
	}

	if len(candidates) == 0 {
		if remove || !upsert || !hasUpdate {
			return bson.D{
				{Key: "lastErrorObject", Value: bson.D{
					{Key: "n", Value: int32(0)},
					{Key: "updatedExisting", Value: false},
				}},
				{Key: "value", Value: nil},
				{Key: "ok", Value: float64(1)},
			}
		}
		base := seedUpsertDoc(filter)
		updated, err := applyUpdate(base, updateSpec, true, now)
		if err != nil {
			return errReply(err)
		}
		idVal, _ := docLookup(updated, "_id")
		idKeyBytes, err := canonicalIDKey(idVal)
		if err != nil {
			return errReply(err)
		}
		idKey := string(idKeyBytes)
		if err := checkUniqueConstraints(ns, indexes, existing, updated, "", now); err != nil {
			return errReply(err)
		}
		if tx != nil {
			tx.stageWrite(ck, idKey, updated)
		} else if err := e.persistMutationsLocked(ck, map[string]bson.D{idKey: updated}); err != nil {
			return errReply(err)
		}
		var retVal any
		if returnNew {
			retVal = applyProjection(updated, proj)
		}
		return bson.D{
			{Key: "lastErrorObject", Value: bson.D{
				{Key: "n", Value: int32(1)},
				{Key: "updatedExisting", Value: false},
				{Key: "upserted", Value: idVal},
			}},
			{Key: "value", Value: retVal},
			{Key: "ok", Value: float64(1)},
		}
	}

	target := candidates[0]
	if remove {
		if tx != nil {
			tx.stageDelete(ck, target.key)
		} else if err := e.persistMutationsLocked(ck, map[string]bson.D{target.key: nil}); err != nil {
			return errReply(err)
		}
		return bson.D{
			{Key: "lastErrorObject", Value: bson.D{{Key: "n", Value: int32(1)}}},
			{Key: "value", Value: applyProjection(target.doc, proj)},
			{Key: "ok", Value: float64(1)},
		}
	}

	updated, err := applyUpdate(target.doc, updateSpec, false, now)
	if err != nil {
		return errReply(err)
	}
	if err := checkUniqueConstraints(ns, indexes, existing, updated, target.key, now); err != nil {
		return errReply(err)
	}
	if tx != nil {
		tx.stageWrite(ck, target.key, updated)
	} else if err := e.persistMutationsLocked(ck, map[string]bson.D{target.key: updated}); err != nil {
		return errReply(err)
	}

	retDoc := target.doc
	if returnNew {
		retDoc = updated
	}
	return bson.D{
		{Key: "lastErrorObject", Value: bson.D{
			{Key: "n", Value: int32(1)},
			{Key: "updatedExisting", Value: true},
		}},
		{Key: "value", Value: applyProjection(retDoc, proj)},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdCountLocked(dbName, coll string, cmdDoc bson.D, tx *txState, now bson.DateTime) bson.D {
	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	var filter bson.D
	if q, ok := docLookup(cmdDoc, "query"); ok {
		filter, _ = asDoc(q)
	}
	var count int32
	for _, doc := range existing {
		m, err := matchFilter(doc, filter, now)
		if err != nil {
			return errReply(err)
		}
		if m {
			count++
		}
	}
	return bson.D{
		{Key: "n", Value: count},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdAggregateLocked(dbName, coll string, cmdDoc bson.D, tx *txState, now bson.DateTime) bson.D {
	pipeRaw, ok := docLookup(cmdDoc, "pipeline")
	if !ok {
		return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "missing pipeline"})
	}
	pipeline, ok := asArray(pipeRaw)
	if !ok {
		return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "pipeline must be an array"})
	}
	existing, err := e.readCollectionLocked(dbName, coll, tx)
	if err != nil {
		return errReply(err)
	}
	keys := make([]string, 0, len(existing))
	for k := range existing {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	docs := make([]bson.D, 0, len(keys))
	for _, k := range keys {
		docs = append(docs, existing[k])
	}
	lookupFn := func(foreignColl string) ([]bson.D, error) {
		m, err := e.readCollectionLocked(dbName, foreignColl, tx)
		if err != nil {
			return nil, err
		}
		fk := make([]string, 0, len(m))
		for k := range m {
			fk = append(fk, k)
		}
		slices.Sort(fk)
		out := make([]bson.D, 0, len(fk))
		for _, k := range fk {
			out = append(out, m[k])
		}
		return out, nil
	}
	result, err := runAggregate(docs, pipeline, lookupFn, now)
	if err != nil {
		return errReply(err)
	}
	batchSize := 0
	if curSpec, ok := docLookup(cmdDoc, "cursor"); ok {
		if cd, ok := asDoc(curSpec); ok {
			if bs, ok := docLookup(cd, "batchSize"); ok {
				if n, ok := asInt64(bs); ok && n > 0 {
					batchSize = int(n)
				}
			}
		}
	}
	return e.makeCursorReplyLocked(fmt.Sprintf("%s.%s", dbName, coll), result, batchSize, false)
}

func (e *Engine) cmdCreateIndexesLocked(dbName, coll string, cmdDoc bson.D, now bson.DateTime) bson.D {
	rawIdx, ok := docLookup(cmdDoc, "indexes")
	if !ok {
		return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "missing indexes"})
	}
	arr, ok := asArray(rawIdx)
	if !ok {
		return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "indexes must be an array"})
	}
	current, err := e.readIndexesLocked(dbName, coll)
	if err != nil {
		return errReply(err)
	}
	before := int32(len(current))
	existingDocs, err := e.readCollectionLocked(dbName, coll, nil)
	if err != nil {
		return errReply(err)
	}

	var toStore []indexDef
	for _, item := range arr {
		spec, ok := asDoc(item)
		if !ok {
			continue
		}
		keyRaw, _ := docLookup(spec, "key")
		keyDoc, ok := asDoc(keyRaw)
		if !ok || len(keyDoc) == 0 {
			return errReply(&mongoErr{Code: 2, CodeName: "BadValue", Message: "index missing key"})
		}
		name := defaultIndexName(keyDoc)
		if nRaw, ok := docLookup(spec, "name"); ok {
			if s, ok := asString(nRaw); ok && s != "" {
				name = s
			}
		}
		var def indexDef
		def.Name = name
		def.Key = keyDoc
		if u, ok := docLookup(spec, "unique"); ok {
			def.Unique = isTruthy(u)
		}
		if sp, ok := docLookup(spec, "sparse"); ok {
			def.Sparse = isTruthy(sp)
		}
		if exp, ok := docLookup(spec, "expireAfterSeconds"); ok {
			if n, ok := asInt64(exp); ok {
				v := int32(n)
				def.ExpireAfterSeconds = &v
			}
		}
		if pfe, ok := docLookup(spec, "partialFilterExpression"); ok {
			def.PartialFilterExpression, _ = asDoc(pfe)
		}

		// Idempotent if identical key/name already exists.
		exists := false
		for _, prev := range current {
			if prev.Name == def.Name || indexKeysMatch(prev.Key, def.Key) {
				exists = true
				break
			}
		}
		if exists {
			continue
		}

		// Verify existing documents satisfy unique index before persisting.
		if def.Unique && def.Name != "_id_" {
			ns := fmt.Sprintf("%s.%s", dbName, coll)
			seen := make(map[string]bson.D, len(existingDocs))
			for idKey, d := range existingDocs {
				if err := checkUniqueConstraints(ns, []indexDef{def}, seen, d, "", now); err != nil {
					return errReply(err)
				}
				seen[idKey] = d
			}
		}

		current = append(current, def)
		toStore = append(toStore, def)
	}

	if err := e.db.Update(func(btx *bbolt.Tx) error {
		// Ensure collection bucket exists too.
		docRoot, err := btx.CreateBucketIfNotExists(bucketDocs)
		if err != nil {
			return err
		}
		docDB, err := docRoot.CreateBucketIfNotExists([]byte(dbName))
		if err != nil {
			return err
		}
		if _, err := docDB.CreateBucketIfNotExists([]byte(coll)); err != nil {
			return err
		}

		idxRoot, err := btx.CreateBucketIfNotExists(bucketIndexes)
		if err != nil {
			return err
		}
		idxDB, err := idxRoot.CreateBucketIfNotExists([]byte(dbName))
		if err != nil {
			return err
		}
		idxColl, err := idxDB.CreateBucketIfNotExists([]byte(coll))
		if err != nil {
			return err
		}
		for _, def := range toStore {
			raw, err := bson.Marshal(def)
			if err != nil {
				return err
			}
			if err := idxColl.Put([]byte(def.Name), raw); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return errReply(err)
	}

	return bson.D{
		{Key: "createdCollectionAutomatically", Value: false},
		{Key: "numIndexesBefore", Value: before},
		{Key: "numIndexesAfter", Value: int32(len(current))},
		{Key: "ok", Value: float64(1)},
	}
}

func (e *Engine) cmdListIndexesLocked(dbName, coll string) bson.D {
	indexes, err := e.readIndexesLocked(dbName, coll)
	if err != nil {
		return errReply(err)
	}
	docs := make([]bson.D, len(indexes))
	for i, idx := range indexes {
		docs[i] = idx.toBSON()
	}
	return e.makeCursorReplyLocked(fmt.Sprintf("%s.$cmd.listIndexes.%s", dbName, coll), docs, 0, true)
}

func (e *Engine) cmdDropIndexesLocked(dbName, coll string, cmdDoc bson.D) bson.D {
	target, _ := docLookup(cmdDoc, "index")
	name, _ := asString(target)
	err := e.db.Update(func(btx *bbolt.Tx) error {
		root := btx.Bucket(bucketIndexes)
		if root == nil {
			return nil
		}
		dbB := root.Bucket([]byte(dbName))
		if dbB == nil {
			return nil
		}
		cB := dbB.Bucket([]byte(coll))
		if cB == nil {
			return nil
		}
		if name == "*" {
			var names [][]byte
			_ = cB.ForEach(func(k, _ []byte) error {
				names = append(names, append([]byte(nil), k...))
				return nil
			})
			for _, k := range names {
				if err := cB.Delete(k); err != nil {
					return err
				}
			}
			return nil
		}
		return cB.Delete([]byte(name))
	})
	if err != nil {
		return errReply(err)
	}
	return bson.D{{Key: "ok", Value: float64(1)}}
}

func (e *Engine) cmdListCollectionsLocked(dbName string, cmdDoc bson.D, now bson.DateTime) bson.D {
	var filter bson.D
	if f, ok := docLookup(cmdDoc, "filter"); ok {
		filter, _ = asDoc(f)
	}
	var names []string
	_ = e.db.View(func(btx *bbolt.Tx) error {
		root := btx.Bucket(bucketDocs)
		if root == nil {
			return nil
		}
		dbB := root.Bucket([]byte(dbName))
		if dbB == nil {
			return nil
		}
		return dbB.ForEach(func(k, v []byte) error {
			if v == nil { // nested bucket
				names = append(names, string(k))
			}
			return nil
		})
	})
	slices.Sort(names)
	var docs []bson.D
	for _, name := range names {
		entry := bson.D{
			{Key: "name", Value: name},
			{Key: "type", Value: "collection"},
		}
		ok, err := matchFilter(entry, filter, now)
		if err != nil {
			return errReply(err)
		}
		if ok {
			docs = append(docs, entry)
		}
	}
	return e.makeCursorReplyLocked(fmt.Sprintf("%s.$cmd.listCollections", dbName), docs, 0, true)
}

func (e *Engine) cmdCreateCollectionLocked(dbName, coll string) bson.D {
	if err := e.db.Update(func(btx *bbolt.Tx) error {
		root, err := btx.CreateBucketIfNotExists(bucketDocs)
		if err != nil {
			return err
		}
		dbB, err := root.CreateBucketIfNotExists([]byte(dbName))
		if err != nil {
			return err
		}
		_, err = dbB.CreateBucketIfNotExists([]byte(coll))
		return err
	}); err != nil {
		return errReply(err)
	}
	return bson.D{{Key: "ok", Value: float64(1)}}
}

func (e *Engine) cmdDropLocked(dbName, coll string) bson.D {
	err := e.db.Update(func(btx *bbolt.Tx) error {
		for _, rootName := range [][]byte{bucketDocs, bucketIndexes} {
			root := btx.Bucket(rootName)
			if root == nil {
				continue
			}
			dbB := root.Bucket([]byte(dbName))
			if dbB == nil {
				continue
			}
			if dbB.Bucket([]byte(coll)) != nil {
				if err := dbB.DeleteBucket([]byte(coll)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return errReply(err)
	}
	ck := collKey{db: dbName, coll: coll}
	e.commitVersion++
	e.collVersions[ck] = e.commitVersion
	return bson.D{{Key: "ns", Value: fmt.Sprintf("%s.%s", dbName, coll)}, {Key: "ok", Value: float64(1)}}
}

func (e *Engine) cmdDropDatabaseLocked(dbName string) bson.D {
	err := e.db.Update(func(btx *bbolt.Tx) error {
		for _, rootName := range [][]byte{bucketDocs, bucketIndexes} {
			root := btx.Bucket(rootName)
			if root == nil {
				continue
			}
			if root.Bucket([]byte(dbName)) != nil {
				if err := root.DeleteBucket([]byte(dbName)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return errReply(err)
	}
	e.commitVersion++
	return bson.D{{Key: "dropped", Value: dbName}, {Key: "ok", Value: float64(1)}}
}

func errReply(err error) bson.D {
	if me, ok := err.(*mongoErr); ok {
		d := bson.D{
			{Key: "ok", Value: float64(0)},
			{Key: "errmsg", Value: me.Message},
			{Key: "code", Value: me.Code},
			{Key: "codeName", Value: me.CodeName},
		}
		if len(me.ErrorLabels) > 0 {
			labels := make(bson.A, len(me.ErrorLabels))
			for i, l := range me.ErrorLabels {
				labels[i] = l
			}
			d = append(d, bson.E{Key: "errorLabels", Value: labels})
		}
		return d
	}
	return bson.D{
		{Key: "ok", Value: float64(0)},
		{Key: "errmsg", Value: err.Error()},
		{Key: "code", Value: int32(1)},
		{Key: "codeName", Value: "InternalError"},
	}
}

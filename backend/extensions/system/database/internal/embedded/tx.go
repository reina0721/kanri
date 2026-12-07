package embedded

import (
	"fmt"

	"go.etcd.io/bbolt"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	bucketDocs    = []byte("_docs")
	bucketIndexes = []byte("_indexes")
)

type mongoErr struct {
	Code        int32
	CodeName    string
	Message     string
	ErrorLabels []string
}

func (e *mongoErr) Error() string { return e.Message }

type txKey struct {
	sessionID string
	txnNumber int64
}

type collKey struct {
	db   string
	coll string
}

type txState struct {
	baseVersion uint64
	readColls   map[collKey]bool
	// writes[collKey][idKey] == nil means deleted; non-nil means upserted/updated doc.
	writes map[collKey]map[string]bson.D
}

func newTxState(baseVersion uint64) *txState {
	return &txState{
		baseVersion: baseVersion,
		readColls:   make(map[collKey]bool),
		writes:      make(map[collKey]map[string]bson.D),
	}
}

func (t *txState) stageWrite(ck collKey, idKey string, doc bson.D) {
	m := t.writes[ck]
	if m == nil {
		m = make(map[string]bson.D)
		t.writes[ck] = m
	}
	m[idKey] = cloneDoc(doc)
}

func (t *txState) stageDelete(ck collKey, idKey string) {
	m := t.writes[ck]
	if m == nil {
		m = make(map[string]bson.D)
		t.writes[ck] = m
	}
	m[idKey] = nil
}

func (e *Engine) readCollectionLocked(dbName, collName string, tx *txState) (map[string]bson.D, error) {
	ck := collKey{db: dbName, coll: collName}
	if tx != nil {
		tx.readColls[ck] = true
	}
	docs := make(map[string]bson.D)
	err := e.db.View(func(btx *bbolt.Tx) error {
		root := btx.Bucket(bucketDocs)
		if root == nil {
			return nil
		}
		dbBucket := root.Bucket([]byte(dbName))
		if dbBucket == nil {
			return nil
		}
		cBucket := dbBucket.Bucket([]byte(collName))
		if cBucket == nil {
			return nil
		}
		return cBucket.ForEach(func(k, v []byte) error {
			var doc bson.D
			if err := bson.Unmarshal(v, &doc); err != nil {
				return err
			}
			docs[string(k)] = doc
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if tx != nil {
		if overlay, ok := tx.writes[ck]; ok {
			for idKey, doc := range overlay {
				if doc == nil {
					delete(docs, idKey)
				} else {
					docs[idKey] = cloneDoc(doc)
				}
			}
		}
	}
	return docs, nil
}

func (e *Engine) readIndexesLocked(dbName, collName string) ([]indexDef, error) {
	out := []indexDef{defaultIDIndex()}
	err := e.db.View(func(btx *bbolt.Tx) error {
		root := btx.Bucket(bucketIndexes)
		if root == nil {
			return nil
		}
		dbBucket := root.Bucket([]byte(dbName))
		if dbBucket == nil {
			return nil
		}
		cBucket := dbBucket.Bucket([]byte(collName))
		if cBucket == nil {
			return nil
		}
		return cBucket.ForEach(func(k, v []byte) error {
			var idx indexDef
			if err := bson.Unmarshal(v, &idx); err != nil {
				return err
			}
			if idx.Name != "_id_" {
				out = append(out, idx)
			}
			return nil
		})
	})
	return out, err
}

func (e *Engine) persistMutationsLocked(ck collKey, mutations map[string]bson.D) error {
	if len(mutations) == 0 {
		return nil
	}
	err := e.db.Update(func(btx *bbolt.Tx) error {
		root, err := btx.CreateBucketIfNotExists(bucketDocs)
		if err != nil {
			return err
		}
		dbBucket, err := root.CreateBucketIfNotExists([]byte(ck.db))
		if err != nil {
			return err
		}
		cBucket, err := dbBucket.CreateBucketIfNotExists([]byte(ck.coll))
		if err != nil {
			return err
		}
		for idKey, doc := range mutations {
			if doc == nil {
				if err := cBucket.Delete([]byte(idKey)); err != nil {
					return err
				}
				continue
			}
			raw, err := bson.Marshal(doc)
			if err != nil {
				return err
			}
			if err := cBucket.Put([]byte(idKey), raw); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		e.commitVersion++
		e.collVersions[ck] = e.commitVersion
	}
	return err
}

func (e *Engine) commitTransactionLocked(key txKey, now bson.DateTime) error {
	tx, ok := e.txs[key]
	if !ok {
		return nil
	}
	delete(e.txs, key)
	if len(tx.writes) == 0 {
		return nil
	}

	// Optimistic conflict detection: if any collection touched (read or written)
	// changed since baseVersion, return WriteConflict with TransientTransactionError
	// so mongo-driver's WithTransaction automatically retries.
	for ck := range tx.readColls {
		if e.collVersions[ck] > tx.baseVersion {
			return &mongoErr{
				Code:        112,
				CodeName:    "WriteConflict",
				Message:     "WriteConflict during transaction commit",
				ErrorLabels: []string{"TransientTransactionError"},
			}
		}
	}
	for ck := range tx.writes {
		if e.collVersions[ck] > tx.baseVersion {
			return &mongoErr{
				Code:        112,
				CodeName:    "WriteConflict",
				Message:     "WriteConflict during transaction commit",
				ErrorLabels: []string{"TransientTransactionError"},
			}
		}
	}

	// Re-validate unique constraints on the merged final state before atomic commit.
	for ck, muts := range tx.writes {
		indexes, err := e.readIndexesLocked(ck.db, ck.coll)
		if err != nil {
			return err
		}
		current, err := e.readCollectionLocked(ck.db, ck.coll, nil)
		if err != nil {
			return err
		}
		for idKey, doc := range muts {
			if doc == nil {
				delete(current, idKey)
			} else {
				current[idKey] = doc
			}
		}
		ns := fmt.Sprintf("%s.%s", ck.db, ck.coll)
		for idKey, doc := range muts {
			if doc == nil {
				continue
			}
			if err := checkUniqueConstraints(ns, indexes, current, doc, idKey, now); err != nil {
				return err
			}
		}
	}

	// Single atomic bbolt write transaction across all touched collections.
	err := e.db.Update(func(btx *bbolt.Tx) error {
		root, err := btx.CreateBucketIfNotExists(bucketDocs)
		if err != nil {
			return err
		}
		for ck, muts := range tx.writes {
			dbBucket, err := root.CreateBucketIfNotExists([]byte(ck.db))
			if err != nil {
				return err
			}
			cBucket, err := dbBucket.CreateBucketIfNotExists([]byte(ck.coll))
			if err != nil {
				return err
			}
			for idKey, doc := range muts {
				if doc == nil {
					if err := cBucket.Delete([]byte(idKey)); err != nil {
						return err
					}
					continue
				}
				raw, err := bson.Marshal(doc)
				if err != nil {
					return err
				}
				if err := cBucket.Put([]byte(idKey), raw); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	e.commitVersion++
	for ck := range tx.writes {
		e.collVersions[ck] = e.commitVersion
	}
	return nil
}

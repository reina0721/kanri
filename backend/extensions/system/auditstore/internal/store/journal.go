package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

const pendingName = "pending"

var errFull = errors.New("audit journal capacity reached")
var errJournal = errors.New("audit journal unavailable")

type journal struct {
	db       *bolt.DB
	capacity int
}

func openJournal(cfg Settings) (*journal, error) {
	dir := filepath.Dir(cfg.Journal)
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil || canonical != dir {
		return nil, errJournal
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !privateFile(dir, info) {
		return nil, errJournal
	}
	info, err = os.Lstat(cfg.Journal)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errJournal
	}
	if err == nil && (!info.Mode().IsRegular() || !privateFile(cfg.Journal, info)) {
		return nil, errJournal
	}
	db, err := bolt.Open(cfg.Journal, 0600, &bolt.Options{Timeout: time.Second, MaxSize: (16 << 20) + 1024*cfg.Capacity})
	if err != nil {
		return nil, errJournal
	}
	info, err = os.Lstat(cfg.Journal)
	if err != nil || !info.Mode().IsRegular() || !privateFile(cfg.Journal, info) {
		_ = db.Close()
		return nil, errJournal
	}
	err = db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte(pendingName))
		if err != nil {
			return err
		}
		meta, err := tx.CreateBucketIfNotExists([]byte("destination"))
		if err != nil {
			return err
		}
		name := []byte("database")
		if stored := meta.Get(name); stored != nil && string(stored) != cfg.Database {
			return errJournal
		}
		if b.Sequence() > uint64(cfg.Capacity) {
			return errFull
		}
		return meta.Put(name, []byte(cfg.Database))
	})
	if err != nil {
		_ = db.Close()
		return nil, errJournal
	}
	if err := syncDirectory(dir); err != nil {
		_ = db.Close()
		return nil, errJournal
	}
	return &journal{db, cfg.Capacity}, nil
}

func (j *journal) add(f audit.Fact) error {
	data, err := json.Marshal(f)
	if err != nil {
		return errJournal
	}
	key := []byte(f.ID)
	err = j.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(pendingName))
		if old := b.Get(key); old != nil {
			var existing audit.Fact
			if json.Unmarshal(old, &existing) != nil || !existing.Valid() || !entry(existing, 0, existing.OccurredAt).same(entry(f, 0, f.OccurredAt)) {
				return errConflict
			}
			return nil
		}
		if b.Sequence() >= uint64(j.capacity) {
			return errFull
		}
		if err := b.Put(key, data); err != nil {
			return err
		}
		return b.SetSequence(b.Sequence() + 1)
	})
	switch {
	case errors.Is(err, berrors.ErrMaxSizeReached):
		return errFull
	case err != nil && err != errFull && err != errConflict:
		return errJournal
	default:
		return err
	}
}

type pending struct {
	id    string
	fact  audit.Fact
	valid bool
}

func (j *journal) batch(after string, limit int) ([]pending, error) {
	var result []pending
	err := j.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(pendingName))
		cursor := b.Cursor()
		key, value := cursor.Seek([]byte(after))
		if key != nil && bytes.Equal(key, []byte(after)) {
			key, value = cursor.Next()
		}
		for ; key != nil && len(result) < limit; key, value = cursor.Next() {
			var f audit.Fact
			ok := json.Unmarshal(value, &f) == nil && f.Valid() && f.ID == string(key)
			result = append(result, pending{string(key), f, ok})
		}
		return nil
	})
	return result, err
}
func (j *journal) confirm(id string) error {
	return j.confirmBatch([]string{id})
}

func (j *journal) confirmBatch(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return j.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(pendingName))
		for _, id := range ids {
			key := []byte(id)
			if b.Get(key) == nil {
				continue
			}
			if b.Sequence() == 0 {
				return errJournal
			}
			if err := b.Delete(key); err != nil {
				return err
			}
			if err := b.SetSequence(b.Sequence() - 1); err != nil {
				return err
			}
		}
		return nil
	})
}

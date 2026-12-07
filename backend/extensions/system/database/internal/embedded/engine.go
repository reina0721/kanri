// Package embedded provides a pure-Go, zero-CGO, single-file ACID embedded
// MongoDB-wire document engine backed by bbolt and in-process net.Pipe IPC.
package embedded

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.etcd.io/bbolt"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// VirtualHost is the synthetic host identifier passed to mongo-driver/v2
	// when dialing an in-process embedded Engine via options.Client().SetDialer.
	VirtualHost = "kanri-embedded.internal:27017"
	// VirtualURI is the canonical connection string for embedded mode.
	VirtualURI = "mongodb://kanri-embedded.internal:27017/?replicaSet=kanri-embedded&directConnection=true"
)

type cursorState struct {
	ns        string
	remaining []bson.D
}

type Engine struct {
	path string
	db   *bbolt.DB

	mu            sync.Mutex
	closed        bool
	commitVersion uint64
	collVersions  map[collKey]uint64
	txs           map[txKey]*txState
	cursors       map[int64]*cursorState
	nextCursorID  int64

	connsMu sync.Mutex
	conns   map[net.Conn]struct{}

	stopCh chan struct{}
	wg     sync.WaitGroup
}

// Open opens or creates a single-file bbolt embedded database at path and starts
// background TTL sweeping. The file is opened with 0600 permissions and an
// exclusive OS flock so two Kanri processes cannot corrupt the same store.
func Open(path string) (*Engine, error) {
	if path == "" {
		return nil, errors.New("embedded database path is required")
	}
	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create embedded database directory: %w", err)
	}
	db, err := bbolt.Open(clean, 0o600, &bbolt.Options{Timeout: 3 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("open embedded database: %w", err)
	}
	if err := db.Update(func(tx *bbolt.Tx) error {
		if _, err := tx.CreateBucketIfNotExists(bucketDocs); err != nil {
			return err
		}
		_, err := tx.CreateBucketIfNotExists(bucketIndexes)
		return err
	}); err != nil {
		_ = db.Close() // primary bucket initialization error is already returned
		return nil, fmt.Errorf("initialize embedded database buckets: %w", err)
	}

	e := &Engine{
		path:         clean,
		db:           db,
		collVersions: make(map[collKey]uint64),
		txs:          make(map[txKey]*txState),
		cursors:      make(map[int64]*cursorState),
		conns:        make(map[net.Conn]struct{}),
		stopCh:       make(chan struct{}),
	}
	e.wg.Add(1)
	go e.ttlSweeper()
	return e, nil
}

// CheckPath validates that path's parent directory is writable and that no other
// process currently holds an exclusive lock on path.
func CheckPath(path string) error {
	if path == "" {
		return errors.New("embedded database path is required")
	}
	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("embedded database directory unavailable: %w", err)
	}
	if _, err := os.Stat(clean); err == nil {
		db, err := bbolt.Open(clean, 0o600, &bbolt.Options{Timeout: 1 * time.Second})
		if err != nil {
			return fmt.Errorf("embedded database file locked or invalid: %w", err)
		}
		return db.Close()
	}
	probe, err := os.CreateTemp(dir, ".kanri-embedded-probe-*")
	if err != nil {
		return fmt.Errorf("embedded database directory not writable: %w", err)
	}
	probeName := probe.Name()
	_ = probe.Close()      // best-effort cleanup of ephemeral writability probe file
	_ = os.Remove(probeName) // best-effort removal of ephemeral writability probe file
	return nil
}

// Dialer returns an options.ContextDialer backed by in-process net.Pipe IPC.
func (e *Engine) Dialer() options.ContextDialer {
	return pipeDialer{engine: e}
}

type pipeDialer struct {
	engine *Engine
}

func (d pipeDialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.engine.mu.Lock()
	closed := d.engine.closed
	d.engine.mu.Unlock()
	if closed {
		return nil, errors.New("embedded database engine is closed")
	}
	clientConn, serverConn := net.Pipe()
	d.engine.trackConn(serverConn)
	d.engine.wg.Add(1)
	go d.engine.serveConn(serverConn)
	return clientConn, nil
}

func (e *Engine) trackConn(c net.Conn) {
	e.connsMu.Lock()
	e.conns[c] = struct{}{}
	e.connsMu.Unlock()
}

func (e *Engine) untrackConn(c net.Conn) {
	e.connsMu.Lock()
	delete(e.conns, c)
	e.connsMu.Unlock()
}

// Close shuts down the TTL sweeper, closes all in-process pipes, and closes bbolt.
func (e *Engine) Close(ctx context.Context) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	close(e.stopCh)
	e.mu.Unlock()

	e.connsMu.Lock()
	for c := range e.conns {
		_ = c.Close() // force in-process pipe goroutines to exit during engine shutdown
	}
	e.connsMu.Unlock()

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return e.db.Close()
}

func (e *Engine) ttlSweeper() {
	defer e.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.SweepTTL(time.Now().UTC())
		}
	}
}

// SweepTTL removes documents expired by any configured ExpireAfterSeconds index.
func (e *Engine) SweepTTL(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}

	type ttlSpec struct {
		db      string
		coll    string
		field   string
		seconds int32
	}
	var specs []ttlSpec
	_ = e.db.View(func(btx *bbolt.Tx) error {
		root := btx.Bucket(bucketIndexes)
		if root == nil {
			return nil
		}
		return root.ForEach(func(dbK, dbV []byte) error {
			if dbV != nil {
				return nil
			}
			dbB := root.Bucket(dbK)
			if dbB == nil {
				return nil
			}
			return dbB.ForEach(func(cK, cV []byte) error {
				if cV != nil {
					return nil
				}
				cB := dbB.Bucket(cK)
				if cB == nil {
					return nil
				}
				return cB.ForEach(func(_, raw []byte) error {
					var idx indexDef
					if err := bson.Unmarshal(raw, &idx); err != nil {
						return nil
					}
					if idx.ExpireAfterSeconds != nil && len(idx.Key) == 1 {
						specs = append(specs, ttlSpec{
							db:      string(dbK),
							coll:    string(cK),
							field:   idx.Key[0].Key,
							seconds: *idx.ExpireAfterSeconds,
						})
					}
					return nil
				})
			})
		})
	})

	for _, sp := range specs {
		docs, err := e.readCollectionLocked(sp.db, sp.coll, nil)
		if err != nil || len(docs) == 0 {
			continue
		}
		cutoff := bson.NewDateTimeFromTime(now.Add(-time.Duration(sp.seconds) * time.Second))
		toDelete := make(map[string]bson.D)
		for idKey, d := range docs {
			val, exists := extractSingleField(d, sp.field)
			if !exists {
				continue
			}
			if dt, ok := asDateTime(val); ok && dt <= cutoff {
				toDelete[idKey] = nil
			}
		}
		if len(toDelete) > 0 {
			_ = e.persistMutationsLocked(collKey{db: sp.db, coll: sp.coll}, toDelete)
		}
	}
}

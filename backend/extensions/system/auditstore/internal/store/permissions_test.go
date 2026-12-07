package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestIsolatedMongoReaderJournalAndTTL(t *testing.T) {
	rs := mongotest.StartAuthReplica(t)
	ctx, admin := rs.Context, rs.Admin
	t.Run("independent journal recovery", func(t *testing.T) { testJournalRecovery(t, ctx, admin.Database("retry_fixture")) })
	t.Run("transaction rollback and retry", func(t *testing.T) { testTransactionReplay(t, ctx, admin.Database("transaction_fixture")) })
	t.Run("paginated query descending", func(t *testing.T) { testQueryPaginationAndOrder(t, ctx, admin.Database("query_fixture")) })
	const name = "audit_fixture"
	db := admin.Database(name)
	facts := db.Collection(factsCollection)
	access := rs.AuditAccess(t, "business_fixture", name)
	grant := func(collection string, actions ...string) bson.M {
		return bson.M{"resource": bson.M{"db": name, "collection": collection}, "actions": actions}
	}
	role := func(op, roleName string, privileges bson.A, parents bson.A) {
		run(t, ctx, db, bson.D{{Key: op, Value: roleName}, {Key: "privileges", Value: privileges}, {Key: "roles", Value: parents}})
	}
	user := func(name, roleName string) *mongo.Client {
		pw := rand.Text()
		run(t, ctx, db, bson.D{{Key: "createUser", Value: name}, {Key: "pwd", Value: pw}, {Key: "roles", Value: bson.A{roleName}}})
		return rs.Client(t, db.Name(), name, pw)
	}
	look := grant("", "viewUser", "viewRole")
	writerRole := func(op string, canInsert bool) {
		actions := []string{"find", "createIndex"}
		if canInsert {
			actions = append(actions, "insert")
		}
		role(op, "auditEmitter", bson.A{grant(factsCollection, actions...), look}, bson.A{})
	}
	role("createRole", "unrelated", bson.A{grant("other", "find")}, bson.A{})
	writer, reader := access.Writer, access.Reader
	other := user("other", "unrelated")
	read := reader.Database(name).Collection(factsCollection)
	cfg := Settings{Database: name, Reader: "reader", Role: "auditReader", Journal: filepath.Join(mongotest.PrivateDir(t), "retry.db"), Days: 30, Capacity: 1}
	var log bytes.Buffer
	open := func() *Store {
		t.Helper()
		s := New(cfg, slog.New(slog.NewJSONHandler(&log, nil)), nil)
		if err := s.Open(ctx, dbconn.New(func() *mongo.Database { return writer.Database("business_fixture") })); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		startWriter(t, s)
		return s
	}
	s := open()
	first := fact(1)
	if err := s.Store(ctx, first); err != nil {
		t.Fatal(err)
	}
	var result document
	if err := read.FindOne(ctx, bson.M{"_id": first.ID}).Decode(&result); err != nil || result.Action != first.Action || result.Actor != first.Actor {
		t.Fatal("dedicated reader could not retrieve fact")
	}
	page, err := s.Query(ctx, audit.QueryFilter{Action: first.Action, Actor: first.Actor, Page: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatalf("Store.Query under restricted emitter role = (%+v, %v), want 1 item matching %s", page, err, first.ID)
	}
	idxSpecs, err := facts.Indexes().ListSpecifications(ctx)
	if err != nil {
		t.Fatalf("list audit-facts indexes: %v", err)
	}
	idxNames := map[string]bool{}
	for _, spec := range idxSpecs {
		idxNames[spec.Name] = true
	}
	for _, want := range []string{
		"audit_confirmed_expiry",
		"audit_facts_occurred_desc",
		"audit_facts_action_occurred_desc",
		"audit_facts_actor_occurred_desc",
		"audit_facts_object_occurred_desc",
	} {
		if !idxNames[want] {
			t.Errorf("missing audit-facts index %q (got %v)", want, idxNames)
		}
	}
	deny := func(err error) {
		t.Helper()
		var cmd mongo.CommandError
		var write mongo.WriteException
		if errors.As(err, &cmd) && cmd.Code == 13 || errors.As(err, &write) && write.HasErrorCode(13) {
			return
		}
		t.Fatal("access was not denied by MongoDB")
	}
	_, err = read.UpdateOne(ctx, bson.M{"_id": "missing"}, bson.M{"$set": bson.M{"action": "none"}})
	deny(err)
	deny(reader.Database(name).Collection("other").FindOne(ctx, bson.M{"_id": "missing"}).Err())
	deny(other.Database(name).Collection(factsCollection).FindOne(ctx, bson.M{"_id": first.ID}).Err())
	_, err = writer.Database(name).Collection(factsCollection).DeleteOne(ctx, bson.M{"_id": "missing"})
	deny(err)
	if err := checkReader(ctx, admin.Database(name), cfg.Reader, cfg.Role); err == nil {
		t.Fatal("broad application writer passed the permission boundary")
	}
	// Drop only the isolated writer's insert privilege. Local disk must be
	// sufficient to acknowledge, survive a restart and retry with the same ID.
	role("updateRole", "auditEmitter", bson.A{grant(factsCollection, "find", "insert", "createIndex", "update"), look}, bson.A{})
	if err := checkReader(ctx, writer.Database(name), cfg.Reader, cfg.Role); err == nil {
		t.Fatal("application writer could alter confirmed facts")
	}
	writerRole("updateRole", false)
	pending := fact(2)
	if err := s.Store(ctx, pending); err != nil {
		t.Fatal("independent queue failed")
	}
	if err := s.Store(ctx, fact(3)); !errors.Is(err, audit.ErrUnconfirmed) {
		t.Fatal("unconfirmed write did not report exhausted capacity")
	}
	if err := read.FindOne(ctx, bson.M{"_id": pending.ID}).Err(); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatal("failed write appeared in primary ledger")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	if _, err := s.replay(ctx, ""); err == nil {
		t.Fatal("unconfirmed replay removed its entry")
	}
	writerRole("updateRole", true)
	worker, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- s.Run(worker) }()
	defer func() { stop(); <-done }()
	for {
		batch, err := s.journal.batch("", 1)
		if err != nil {
			t.Fatal("could not inspect pending acknowledgement")
		}
		if len(batch) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("restored primary could not replay")
		case <-time.After(25 * time.Millisecond):
		}
	}
	if n, err := read.CountDocuments(ctx, bson.M{"_id": pending.ID}); err != nil || n != 1 {
		t.Fatal("primary did not receive exactly one fact")
	}
	if !strings.Contains(log.String(), "audit journal full") || strings.Contains(log.String(), pending.ID) {
		t.Fatal("missing bounded capacity signal")
	}
	// A real TTL monitor shall remove only the dated expired record.
	if _, err := facts.InsertMany(ctx, []bson.M{{"_id": "expired", "expiresAt": time.Now().Add(-time.Hour)}, {"_id": "undated"}}); err != nil {
		t.Fatal("TTL fixture setup failed")
	}
	wait, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for {
		err := read.FindOne(wait, bson.M{"_id": "expired"}).Err()
		if errors.Is(err, mongo.ErrNoDocuments) {
			break
		}
		if err != nil {
			t.Fatal("expired fact survived the TTL monitor")
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-wait.Done():
			t.Fatal("TTL monitor did not expire confirmed fixture")
		}
	}
	if err := read.FindOne(ctx, bson.M{"_id": "undated"}).Err(); err != nil {
		t.Fatal("TTL removed an undated fact")
	}
	run(t, ctx, db, bson.D{{Key: "grantRolesToUser", Value: "reader"}, {Key: "roles", Value: bson.A{"unrelated"}}})
	if err := checkReader(ctx, writer.Database(name), cfg.Reader, cfg.Role); err == nil {
		t.Fatal("reader with additional grants was accepted")
	}
	run(t, ctx, db, bson.D{{Key: "revokeRolesFromUser", Value: "reader"}, {Key: "roles", Value: bson.A{"unrelated"}}})
	role("updateRole", "auditReader", bson.A{grant(factsCollection, "find")}, bson.A{"read"})
	if err := checkReader(ctx, writer.Database(name), cfg.Reader, cfg.Role); err == nil {
		t.Fatal("inherited wildcard was accepted")
	}
}

func run(t *testing.T, ctx context.Context, db *mongo.Database, cmd bson.D) {
	t.Helper()
	if err := db.RunCommand(ctx, cmd).Err(); err != nil {
		t.Fatalf("isolated setup command %s failed", cmd[0].Key)
	}
}

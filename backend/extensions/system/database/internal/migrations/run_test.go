package migrations

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func singletonPlan() dbconn.SequencePlan {
	return dbconn.SequencePlan{ID: "accounts.uid", Version: 1, Sources: []dbconn.SequenceSource{{Collection: "user-auths", Value: "uid"}}, Namespace: "user", Maximum: math.MaxInt64, Counter: func(context.Context, int64) string { return "user" }}
}
func floorPlan() dbconn.SequencePlan {
	return dbconn.SequencePlan{ID: "comments.floor", Version: 1, Sources: []dbconn.SequenceSource{{Collection: "video-comments", Value: "commentIndex", Group: "videoId"}, {Collection: "removed-video-comments", Value: "commentIndex", Group: "videoId"}}, Namespace: "KVID-", Maximum: 1<<53 - 1, Counter: func(_ context.Context, id int64) string { return "KVID-" + strconv.FormatInt(id, 10) }}
}
func boundRepair(t *testing.T, db *mongo.Database, definition dbconn.SequencePlan) maintenance.Repair {
	t.Helper()
	r, err := dbconn.NewSequenceBuilder(mongoadapters.ForDatabase(db).Connection()).SequenceRepair(definition)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func dispatch(t *testing.T, ctx context.Context, db *mongo.Database, mode string, r maintenance.Repair) maintenance.RepairResult {
	t.Helper()
	out, e := Run(ctx, db, mongoadapters.ForDatabase(db), mode, []maintenance.Repair{r})
	if e != nil || len(out) != 1 {
		t.Fatalf("mode %s failed: %v", mode, e)
	}
	return out[0]
}
func seed(t *testing.T, ctx context.Context, db *mongo.Database, coll string, rows ...bson.M) {
	t.Helper()
	if _, e := db.Collection(coll).InsertMany(ctx, rows); e != nil {
		t.Fatal("seed failed")
	}
}
func value(t *testing.T, ctx context.Context, db *mongo.Database, key string) bson.RawValue {
	t.Helper()
	var d bson.Raw
	err := db.Collection("sequence-values").FindOne(ctx, bson.M{"_id": key}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return bson.RawValue{}
	}
	if err != nil {
		t.Fatal("counter read failed")
	}
	return d.Lookup("sequenceValue")
}

func TestLegacySourcesReadOnlyPlanAndMonotonicRepairs(t *testing.T) {
	type watching struct{}
	var writes int
	ctx, db := mongotest.MongoDatabaseWithMonitor(t, 30*time.Second, &event.CommandMonitor{Started: func(ctx context.Context, e *event.CommandStartedEvent) {
		if ctx.Value(watching{}) != nil {
			switch e.CommandName {
			case "insert", "update", "delete", "create", "createIndexes", "findAndModify":
				writes++
			}
		}
	}})
	dry := context.WithValue(ctx, watching{}, true)
	f := boundRepair(t, db, floorPlan())
	u := boundRepair(t, db, singletonPlan())
	if got := dispatch(t, dry, db, "plan", u); got.State != "clean" {
		t.Fatal("empty account collection needs native upsert only")
	}
	// Above the JS safe range, a native int64 UID must not be rounded to a double.
	const large = int64(1<<53 + 3)
	seed(t, ctx, db, "user-auths", bson.M{"uid": large})
	seed(t, ctx, db, "video-comments", bson.M{"videoId": int32(12), "commentIndex": 3.0}, bson.M{"videoId": 20.0, "commentIndex": int64(4)})
	seed(t, ctx, db, "removed-video-comments", bson.M{"videoId": int64(12), "commentIndex": int64(18)}, bson.M{"videoId": int64(33), "commentIndex": int32(6)})
	seed(t, ctx, db, "sequence-values", bson.M{"_id": "KVID-20", "sequenceValue": float64(77)}, bson.M{"_id": "KVID-12", "sequenceValue": int32(2)}, bson.M{"_id": "unrelated", "sequenceValue": "private"})
	for _, mode := range []string{"plan", "verify"} {
		got := dispatch(t, dry, db, mode, f)
		if got.State != "pending" || got.Pending != 2 || got.Checked != 3 || got.Changed != 0 {
			t.Fatalf("%s %+v", mode, got)
		}
	}
	names, e := db.ListCollectionNames(ctx, bson.M{"name": ledgerName})
	if e != nil || len(names) != 0 || writes != 0 {
		t.Fatal("read-only command created maintenance state")
	}
	if out := dispatch(t, ctx, db, "apply", f); out.State != "applied" || out.Changed != 2 {
		t.Fatal(out)
	}
	if out := dispatch(t, ctx, db, "apply", u); out.Changed != 1 || value(t, ctx, db, "user").Int64() != large {
		t.Fatal("large native UID lost precision")
	}
	if value(t, ctx, db, "KVID-12").Int64() != 18 || value(t, ctx, db, "KVID-33").Int64() != 6 || value(t, ctx, db, "KVID-20").Double() != 77 {
		t.Fatal("archive max or leading legacy type changed")
	}
	if got := dispatch(t, dry, db, "apply", f); got.State != "clean" || got.Changed != 0 || writes != 0 {
		t.Fatal("unchanged completed repair wrote again", got, writes)
	}
	if got := dispatch(t, dry, db, "verify", f); got.State != "clean" || writes != 0 {
		t.Fatal("verification mutated restored data")
	}
	// A newly restored legacy row invalidates old completion even at the same version.
	seed(t, ctx, db, "removed-video-comments", bson.M{"videoId": int32(12), "commentIndex": float64(50)})
	if got := dispatch(t, ctx, db, "apply", f); got.Changed != 1 || value(t, ctx, db, "KVID-12").Int64() != 50 {
		t.Fatal("fresh drift was hidden by checkpoint")
	}
}

func TestInvalidLegacyTypesAreReportedWithoutRepairOrSensitiveValues(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 30*time.Second)
	f := boundRepair(t, db, floorPlan())
	private := "secret-marker-token"
	seed(t, ctx, db, "video-comments", bson.M{"videoId": 1, "commentIndex": 5}, bson.M{"videoId": 1, "commentIndex": private}, bson.M{"videoId": 1.25, "commentIndex": 4}, bson.M{"videoId": 2, "commentIndex": math.NaN()}, bson.M{"videoId": 3})
	seed(t, ctx, db, "sequence-values", bson.M{"_id": "KVID-2", "sequenceValue": private}, bson.M{"_id": "KVID-01", "sequenceValue": 3}, bson.M{"_id": "KVID-" + private, "sequenceValue": 3}, bson.M{"_id": "KVID-9007199254740992", "sequenceValue": 3}, bson.M{"_id": "KVID-17", "sequenceValue": bson.M{"nested": private}})
	for _, m := range []string{"plan", "apply", "verify"} {
		res := dispatch(t, ctx, db, m, f)
		raw, _ := json.Marshal(res)
		if res.State != "invalid" || res.Invalid != 9 || res.Changed != 0 || strings.Contains(string(raw), private) || value(t, ctx, db, "KVID-1").Type != 0 {
			t.Fatalf("%s invalid numerical data count=%d state=%s", m, res.Invalid, res.State)
		}
	}
}

func TestFencesRejectLateWritesAndResumeNumericCursor(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 30*time.Second)
	a := mongoadapters.ForDatabase(db)
	r := boundRepair(t, db, floorPlan())
	seed(t, ctx, db, "video-comments", bson.M{"videoId": 1, "commentIndex": 8}, bson.M{"videoId": 2, "commentIndex": 9})
	var wg sync.WaitGroup
	wg.Add(2)
	start := make(chan struct{})
	claims := make(chan checkpoint, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() { defer wg.Done(); <-start; c, err := claim(ctx, db, a, r); claims <- c; errs <- err }()
	}
	close(start)
	wg.Wait()
	close(claims)
	close(errs)
	var old checkpoint
	var winners, busy int
	for c := range claims {
		if c.Owner != "" {
			old = c
			winners++
		}
	}
	for e := range errs {
		if errors.Is(e, ErrBusy) {
			busy++
		} else if e != nil {
			t.Fatal("unexpected claim failure", e)
		}
	}
	if winners != 1 || busy != 1 {
		t.Fatalf("winners=%d busy=%d", winners, busy)
	}
	for old.Progress.Cursor == 0 {
		end, err := advance(ctx, db, a, r, &old)
		if err != nil || end {
			t.Fatal("first group", err)
		}
	}
	if old.Progress.Cursor != 1 || old.Progress.Changed != 1 {
		t.Fatal("first checkpoint not committed alongside counter")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := advance(canceled, db, a, r, &old); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation was lost")
	}
	// Expire the DB's lease as if the worker died, then let a different worker claim it.
	if _, err := ledger(db).UpdateOne(ctx, ownership(old), bson.M{"$set": bson.M{"leaseUntil": time.UnixMilli(1)}}); err != nil {
		t.Fatal(err)
	}
	now, err := claim(ctx, db, a, r)
	if err != nil || now.Fence <= old.Fence || !reflect.DeepEqual(now.Progress, old.Progress) {
		t.Fatal("new owner did not resume", err)
	}
	// The stale callback attempts a real counter insertion. The checkpoint fence
	// rejects it in the same transaction; no stale write reaches the sequence.
	if _, err := advance(ctx, db, a, r, &old); !errors.Is(err, ErrLost) || value(t, ctx, db, "KVID-2").Type != 0 {
		t.Fatal("old worker escaped fence", err)
	}
	release(ctx, db, old)
	for {
		end, err := advance(ctx, db, a, r, &now)
		if err != nil {
			t.Fatal(err)
		}
		if end {
			break
		}
	}
	if now.Progress.Changed != 2 || value(t, ctx, db, "KVID-2").Int64() != 9 {
		t.Fatal("replay changed final receipt")
	}
	updated := floorPlan()
	updated.Maximum--
	changed := boundRepair(t, db, updated)
	if _, err := Run(ctx, db, a, "apply", []maintenance.Repair{changed}); !errors.Is(err, errDefinition) {
		t.Fatal("same-version declaration drift accepted")
	}
	updated.Version++
	changed = boundRepair(t, db, updated)
	if out := dispatch(t, ctx, db, "apply", changed); out.State != "clean" {
		t.Fatal("new version failed to revalidate")
	}
	if _, err := Run(ctx, db, a, "apply", []maintenance.Repair{r}); !errors.Is(err, errDefinition) {
		t.Fatal("older worker can downgrade finished generation")
	}
}

func TestRepairReaderNeedsOnlyReadPrivileges(t *testing.T) {
	rs := mongotest.StartAuthReplica(t)
	ctx := rs.Context
	const name = "repair_access"
	admin := rs.Admin.Database(name)
	seed(t, ctx, admin, "removed-video-comments", bson.M{"videoId": 7, "commentIndex": 9})
	pwd := rand.Text()
	err := admin.RunCommand(ctx, bson.D{{Key: "createUser", Value: "reader"}, {Key: "pwd", Value: pwd}, {Key: "roles", Value: bson.A{bson.M{"role": "read", "db": name}}}}).Err()
	if err != nil {
		t.Fatal("could not create read-only fixture")
	}
	db := rs.Client(t, name, "reader", pwd).Database(name)
	for _, m := range []string{"plan", "verify"} {
		if got := dispatch(t, ctx, db, m, boundRepair(t, db, floorPlan())); got.State != "pending" || got.Changed != 0 {
			t.Fatal("read-only assessment failed")
		}
	}
	if _, err := Run(ctx, db, mongoadapters.ForDatabase(db), "apply", []maintenance.Repair{boundRepair(t, db, floorPlan())}); !errors.Is(err, errRun) {
		t.Fatal("read-only apply should fail safely")
	}
	n, e := ledger(admin).CountDocuments(ctx, bson.D{})
	if e != nil || n != 0 || value(t, ctx, admin, "KVID-7").Type != 0 {
		t.Fatal("read-only run mutated state")
	}
	privileges := bson.A{}
	for _, collection := range []string{"video-comments", "removed-video-comments", "maintenance-checkpoints", "sequence-values"} {
		actions := bson.A{"find"}
		if collection == "maintenance-checkpoints" || collection == "sequence-values" {
			actions = append(actions, "insert", "update")
		}
		privileges = append(privileges, bson.M{"resource": bson.M{"db": name, "collection": collection}, "actions": actions})
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "createRole", Value: "floorRepair"}, {Key: "privileges", Value: privileges}, {Key: "roles", Value: bson.A{}}}).Err(); err != nil {
		t.Fatal(err)
	}
	writerPassword := rand.Text()
	if err := admin.RunCommand(ctx, bson.D{{Key: "createUser", Value: "writer"}, {Key: "pwd", Value: writerPassword}, {Key: "roles", Value: bson.A{"floorRepair"}}}).Err(); err != nil {
		t.Fatal(err)
	}
	writer := rs.Client(t, name, "writer", writerPassword).Database(name)
	wrote := dispatch(t, ctx, writer, "apply", boundRepair(t, writer, floorPlan()))
	if wrote.Changed != 1 || value(t, ctx, admin, "KVID-7").Int64() != 9 {
		t.Fatal("narrow role failed to repair sequence", wrote)
	}
	if _, err := writer.Collection("removed-video-comments").UpdateOne(ctx, bson.M{"videoId": 7}, bson.M{"$set": bson.M{"commentIndex": 1}}); err == nil {
		t.Fatal("repair role could alter archived source")
	}
	if _, err := writer.Collection("maintenance-checkpoints").DeleteOne(ctx, bson.M{"_id": "comments.floor"}); err == nil {
		t.Fatal("repair role could erase its fence")
	}
}

func TestValidationResumesWithinMixedBSONPrimaryKeys(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 30*time.Second)
	r := boundRepair(t, db, singletonPlan())
	a := mongoadapters.ForDatabase(db)
	rows := make([]bson.M, 0, maintenance.MaxRepairBatch+4)
	for i := 0; i < maintenance.MaxRepairBatch-2; i++ {
		rows = append(rows, bson.M{"_id": int64(i), "uid": int64(i + 1)})
	}
	rows = append(rows, bson.M{"_id": "first", "uid": 4}, bson.M{"_id": "second", "uid": 5}, bson.M{"_id": bson.D{{Key: "some", Value: 1}}, "uid": "private-bad-value"}, bson.M{"_id": bson.NewObjectID(), "uid": 7})
	seed(t, ctx, db, "user-auths", rows...)
	lock, e := claim(ctx, db, a, r)
	if e != nil {
		t.Fatal(e)
	}
	end, e := advance(ctx, db, a, r, &lock)
	if end || e != nil || lock.Progress.Stage != 0 || len(lock.Progress.PageAfter) == 0 || lock.Progress.Invalid != 0 {
		t.Fatal("no checkpoint at end of first validation page")
	}
	release(ctx, db, lock)
	got := dispatch(t, ctx, db, "apply", r)
	if got.State != "invalid" || got.Invalid != 1 || got.Changed != 0 || value(t, ctx, db, "user").Type != 0 {
		t.Fatal("resumed traversal skipped higher BSON types or repaired invalid input", got)
	}
	after, e := current(ctx, db, r)
	if e != nil || after.Status != "complete" || len(after.Progress.PageAfter) != 0 || after.Fence != lock.Fence+1 {
		t.Fatal("completion retained stale cursor")
	}
}

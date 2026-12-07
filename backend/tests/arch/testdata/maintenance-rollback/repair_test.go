package maintenancerollback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type report struct {
	Failure string
	Repairs []struct {
		ID, State                                   string
		Version, Checked, Pending, Changed, Invalid int
	}
}

func command(ctx context.Context, exe, dir, database, mode string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe)
	cmd.Dir = dir
	cmd.Env = append(testcheckout.RuntimeEnv(), "MONGODB_URI="+os.Getenv("KANRI_TEST_MONGODB_URI"), "MONGODB_NAME="+database,
		"MAINTENANCE_MODE="+mode, "MAINTENANCE_REPAIR=comments.floor")
	return cmd
}

func run(t *testing.T, ctx context.Context, exe, dir, db, mode string, wantOK bool) report {
	t.Helper()
	cmd := command(ctx, exe, dir, db, mode)
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	err := cmd.Run()
	var r report
	if (err == nil) != wantOK || json.Unmarshal(out.Bytes(), &r) != nil {
		t.Fatalf("mode %s exit %v, stdout %q, stderr %q", mode, err, out.String(), diag.String())
	}
	return r
}

type receipt struct {
	Owner, Digest, Status           string
	LeaseUntil                      time.Time `bson:"leaseUntil"`
	Fence, Cursor, Changed, Checked int64
}

func TestKilledRepairResumesAcrossReleases(t *testing.T) {
	old, next := os.Getenv("MAINTENANCE_ROLLBACK_OLD"), os.Getenv("MAINTENANCE_ROLLBACK_NEW")
	if old == "" || next == "" {
		t.Fatal("set MAINTENANCE_ROLLBACK_OLD and MAINTENANCE_ROLLBACK_NEW to the two command artifacts")
	}
	for _, direction := range []struct{ name, first, second string }{{"forward", old, next}, {"rollback", next, old}} {
		t.Run(direction.name, func(t *testing.T) {
			t.Parallel()
			ctx, db := mongotest.MongoDatabase(t, 3*time.Minute)
			t.Logf("isolated database %s", db.Name())
			// An abruptly lost session may still hold a DB lock after the last
			// receipt is readable. Wait for that session before ordinary teardown.
			t.Cleanup(func() {
				drop, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				if err := db.Drop(drop); err != nil {
					t.Error("release interrupted session database:", err)
				}
			})
			dir := t.TempDir()
			const groups = 90
			for i := int64(1); i <= groups; i++ {
				coll := "video-comments"
				if i%2 == 0 {
					coll = "removed-video-comments"
				}
				if _, err := db.Collection(coll).InsertOne(ctx, bson.M{"videoId": i, "commentIndex": i + 3}); err != nil {
					t.Fatal(err)
				}
			}
			check := func(exe string) report { return run(t, ctx, exe, dir, db.Name(), "plan", true) }
			for _, exe := range []string{direction.first, direction.second} {
				r := check(exe)
				if len(r.Repairs) != 1 || r.Repairs[0].State != "pending" || r.Repairs[0].Pending != groups || r.Repairs[0].Changed != 0 {
					t.Fatalf("pre-write plan %+v", r)
				}
			}
			counters := db.Collection("sequence-values")
			ledger := db.Collection("maintenance-checkpoints")
			key := bson.M{"_id": "comments.floor"}
			cmd := command(ctx, direction.first, dir, db.Name(), "apply")
			var diag bytes.Buffer
			cmd.Stderr = &diag
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			reaped := false
			defer func() {
				if !reaped {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			var interrupted receipt
			for {
				err := ledger.FindOne(ctx, key).Decode(&interrupted)
				if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
					t.Fatal(err)
				}
				if interrupted.Status == "running" && interrupted.Cursor > 0 && interrupted.Cursor < groups {
					break
				}
				if interrupted.Status == "complete" || ctx.Err() != nil {
					t.Fatalf("did not interrupt an active writer: %+v", interrupted)
				}
				time.Sleep(2 * time.Millisecond)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			reaped = true
			if err == nil {
				t.Fatal("killed process exited as success")
			}
			if err := ledger.FindOne(ctx, key).Decode(&interrupted); err != nil {
				t.Fatal(err)
			}
			if interrupted.Status != "running" || interrupted.Cursor < 1 || interrupted.Cursor >= groups || interrupted.Changed != interrupted.Cursor || interrupted.Fence != 1 {
				t.Fatalf("unexpected persisted interruption %+v", interrupted)
			}
			if n, err := counters.CountDocuments(ctx, bson.M{}); err != nil || n != interrupted.Changed {
				t.Fatalf("committed counters %d, checkpoint %d, err %v", n, interrupted.Changed, err)
			}
			busy := run(t, ctx, direction.second, dir, db.Name(), "apply", false)
			if busy.Failure != "lease_busy" {
				t.Fatalf("live lease result %+v", busy)
			}
			// Wait for the actual database server's lease clock. No checkpoint is edited by the harness.
			for {
				n, err := ledger.CountDocuments(ctx, bson.M{"_id": "comments.floor", "$expr": bson.M{"$lte": bson.A{"$leaseUntil", "$$NOW"}}})
				if err != nil {
					t.Fatal(err)
				}
				if n == 1 {
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			r := run(t, ctx, direction.second, dir, db.Name(), "apply", true)
			if len(r.Repairs) != 1 || r.Repairs[0].ID != "comments.floor" || r.Repairs[0].Version != 1 || r.Repairs[0].State != "applied" || r.Repairs[0].Changed != groups || r.Repairs[0].Checked != groups || r.Repairs[0].Invalid != 0 {
				t.Fatalf("resumed result %+v", r)
			}
			var final receipt
			if err := ledger.FindOne(ctx, key).Decode(&final); err != nil {
				t.Fatal(err)
			}
			if final.Status != "complete" || final.Digest != interrupted.Digest || final.Fence <= interrupted.Fence || final.Owner == interrupted.Owner || final.Changed != groups {
				t.Fatalf("unfenced replacement %+v", final)
			}
			for i := int64(1); i <= groups; i++ {
				raw, err := counters.FindOne(ctx, bson.M{"_id": fmt.Sprintf("KVID-%d", i)}).Raw()
				if err != nil || raw.Lookup("sequenceValue").Type != bson.TypeInt64 || raw.Lookup("sequenceValue").Int64() != i+3 {
					t.Fatalf("missing or changed counter %d", i)
				}
			}
			for _, exe := range []string{direction.first, direction.second} {
				verified := run(t, ctx, exe, dir, db.Name(), "verify", true)
				if len(verified.Repairs) != 1 || verified.Repairs[0].State != "clean" || verified.Repairs[0].Changed != 0 || verified.Repairs[0].Checked != groups {
					t.Fatalf("legacy readback %+v", verified)
				}
			}
			t.Logf("killed at %d/%d acknowledged counters, owner fenced %d -> %d, both binaries verified all %d stored int64 values", interrupted.Cursor, groups, interrupted.Fence, final.Fence, groups)
		})
	}
}

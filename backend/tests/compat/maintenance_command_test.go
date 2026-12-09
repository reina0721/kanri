package compat_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestDataMaintenanceCommandUsesOnlySelectedDatabaseWork(t *testing.T) {
	work := mongotest.PrivateDir(t)
	name := "data-maintenance"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(work, name)
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", binary, "./cmd/data-maintenance")
	build.Dir = filepath.Join("..", "..")
	build.Env = testcheckout.BuildEnv()
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build maintenance command: %v\n%s", err, output)
	}

	replica := mongotest.StartAuthReplica(t)
	const dbName = "maintenance_cmd_fixture"
	db := replica.Admin.Database(dbName)
	readerKey, writerKey, session := rand.Text(), rand.Text(), rand.Text()
	for _, u := range []struct{ name, role, key string }{{"reader", "read", readerKey}, {"writer", "readWrite", writerKey}} {
		err := db.RunCommand(replica.Context, bson.D{{Key: "createUser", Value: u.name}, {Key: "pwd", Value: u.key}, {Key: "roles", Value: bson.A{u.role}}}).Err()
		if err != nil {
			t.Fatal("could not provision isolated service identity")
		}
	}
	if _, err := db.Collection("user-auths").InsertOne(replica.Context, bson.M{"UUID": "fixture-private-owner", "uid": 41, "token": session}); err != nil {
		t.Fatal("could not seed restore row")
	}
	names := func() []string {
		got, err := db.ListCollectionNames(replica.Context, bson.M{})
		if err != nil {
			t.Fatal("cannot inspect collections")
		}
		slices.Sort(got)
		return got
	}
	initial := names()
	type reply struct {
		Mode        string
		Inspections []maintenance.Finding
		Repairs     []maintenance.RepairResult
	}
	call := func(mode, target, actor, secret string, wantOK bool) reply {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary)
		cmd.Dir = work
		dataDir := mongotest.PrivateDir(t)
		fixtures.WriteMongoTopology(t, dataDir, dbName, replica.CredentialURI(dbName, actor, secret))
		cmd.Env = append(testcheckout.RuntimeEnv(), "KANRI_DATA_DIR="+dataDir)
		if mode != "" {
			cmd.Env = append(cmd.Env, "MAINTENANCE_MODE="+mode)
		}
		if target != "" {
			cmd.Env = append(cmd.Env, "MAINTENANCE_REPAIR="+target)
		}
		var out, diagnostics bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostics
		err := cmd.Run()
		for _, value := range []string{session, readerKey, writerKey, "fixture-private-owner", "mongodb://"} {
			if bytes.Contains(out.Bytes(), []byte(value)) || bytes.Contains(diagnostics.Bytes(), []byte(value)) {
				t.Fatal("command disclosed a fixture secret")
			}
		}
		if (err == nil) != wantOK || ctx.Err() != nil {
			t.Fatalf("unexpected process exit for %q (stdout=%d bytes, stderr=%d bytes)", mode, out.Len(), diagnostics.Len())
		}
		var result reply
		if out.Len() > 0 && json.Unmarshal(out.Bytes(), &result) != nil {
			t.Fatal("invalid operator report")
		}
		return result
	}
	diagnosis := call("", "", "reader", readerKey, true)
	if diagnosis.Mode != "inspect" || len(diagnosis.Inspections) == 0 {
		t.Fatal("default read-only inspection absent")
	}
	plan := call("plan", "accounts.uid", "reader", readerKey, true)
	if len(plan.Repairs) != 1 || plan.Repairs[0].State != "pending" {
		t.Fatal("missing account counter was not planned")
	}
	call("verify", "accounts.uid", "reader", readerKey, false)
	call("apply", "accounts.uid", "reader", readerKey, false)
	call("plan", "unselected", "reader", readerKey, false)
	if !slices.Equal(initial, names()) {
		t.Fatal("dry-run or restricted command created a collection")
	}
	applied := call("apply", "accounts.uid", "writer", writerKey, true)
	if len(applied.Repairs) != 1 || applied.Repairs[0].Changed < 1 {
		t.Fatal("repair was not applied")
	}
	verified := call("verify", "accounts.uid", "reader", readerKey, true)
	if len(verified.Repairs) != 1 || verified.Repairs[0].State != "clean" {
		t.Fatal("read-only verification did not confirm recovery")
	}
	var counter struct {
		Value int64 `bson:"sequenceValue"`
	}
	if err := db.Collection("sequence-values").FindOne(replica.Context, bson.M{"_id": "user"}).Decode(&counter); err != nil || counter.Value != 41 {
		t.Fatal("wrong account high-water mark")
	}
	replayed := call("apply", "accounts.uid", "writer", writerKey, true)
	if len(replayed.Repairs) != 1 || replayed.Repairs[0].Changed != 0 {
		t.Fatal("replay made an unnecessary write")
	}
}

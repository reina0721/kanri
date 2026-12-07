//go:build recoverydrill

package recoverydrill

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type finding struct{ ID, Class string }
type result struct{ ID, State string }
type report struct {
	Mode        string
	Repairs     []result
	Inspections []finding
}

func maintain(t testing.TB, ctx context.Context, bin, dir, uri, mode, repair string, wantExit int) report {
	t.Helper()
	cmd := child(ctx, bin, dir)
	cmd.Env = append(cmd.Env, "DATABASE_URI="+uri, "DATABASE_NAME="+dbName, "MAINTENANCE_MODE="+mode)
	if repair != "" {
		cmd.Env = append(cmd.Env, "MAINTENANCE_REPAIR="+repair)
	}
	var out limitBuffer
	cmd.Stdout = &out
	err := cmd.Run()
	code := 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	} else {
		require(t, err, "launch maintenance "+mode)
	}
	var r report
	if code != wantExit || json.Unmarshal(out.Bytes(), &r) != nil || r.Mode != mode {
		t.Fatalf("isolated maintenance %s %s returned code %d, expected %d with a typed result", mode, repair, code, wantExit)
	}
	return r
}

func repairPrincipal(t testing.TB, rs mongotest.AuthReplica) string {
	t.Helper()
	privileges := bson.A{bson.M{"resource": bson.M{"db": dbName, "collection": ""}, "actions": bson.A{"find", "listCollections", "listIndexes"}}}
	for _, coll := range []string{"sequence-values", "maintenance-checkpoints"} {
		privileges = append(privileges, bson.M{"resource": bson.M{"db": dbName, "collection": coll}, "actions": bson.A{"insert", "update"}})
	}
	cmd := bson.D{{Key: "createRole", Value: "drill-repair-scope"}, {Key: "privileges", Value: privileges}, {Key: "roles", Value: bson.A{}}}
	require(t, rs.Admin.Database(dbName).RunCommand(t.Context(), cmd).Err(), "declare limited repair privileges")
	return principal(t, rs, "drill-repair", "drill-repair-scope", dbName)
}

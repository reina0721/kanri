//go:build recoverydrill

package recoverydrill

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var configPath = flag.String("drill-config", "", "explicit isolated exercise configuration")
var toolDir = flag.String("drill-tools", "", "directory of verified MongoDB Database Tools")
var maintenanceExe = flag.String("drill-maintenance", "", "built data-maintenance executable")

func executable(t testing.TB, path string) string {
	t.Helper()
	if path == "" {
		t.Fatal("missing required drill executable")
	}
	absolute, err := filepath.Abs(path)
	require(t, err, "resolve executable")
	info, err := os.Stat(absolute)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("required drill executable unavailable", filepath.Base(path))
	}
	return absolute
}

func waitUntil(ctx context.Context, t time.Time) error {
	timer := time.NewTimer(time.Until(t))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func failSource(t testing.TB, source mongotest.AuthReplica) time.Time {
	t.Helper()
	u, err := url.Parse(source.URI)
	require(t, err, "parse owned source")
	if u.Hostname() != "127.0.0.1" {
		t.Fatal("source is not an owned loopback replica")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	fault := time.Now() // The outage interval includes dispatch and proof of lost connectivity.
	_ = source.Admin.Database("admin").RunCommand(ctx, bson.D{{Key: "shutdown", Value: 1}, {Key: "force", Value: true}, {Key: "timeoutSecs", Value: 0}}).Err()
	for ctx.Err() == nil {
		conn, err := net.DialTimeout("tcp", u.Host, 100*time.Millisecond)
		if err != nil {
			return fault
		}
		conn.Close()
		require(t, waitUntil(ctx, time.Now().Add(25*time.Millisecond)), "confirm source offline")
	}
	t.Fatal("owned source is still reachable after fault injection")
	return time.Time{}
}

func TestIsolatedRecovery(t *testing.T) {
	if *configPath == "" || *toolDir == "" || *maintenanceExe == "" {
		t.Fatal("drill-config, drill-tools and drill-maintenance are required")
	}
	config, err := os.Open(*configPath)
	require(t, err, "open explicit isolated policy")
	p, err := readPolicy(config)
	config.Close()
	if err != nil {
		t.Fatal(err)
	}
	mongod := os.Getenv("KANRI_TEST_MONGOD_EXE")
	if mongod == "" {
		mongod, err = exec.LookPath("mongod")
		require(t, err, "find isolated mongod")
	}
	executable(t, mongod)
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	dump := executable(t, filepath.Join(*toolDir, "mongodump"+suffix))
	restoreBin := executable(t, filepath.Join(*toolDir, "mongorestore"+suffix))
	maintenance := executable(t, *maintenanceExe)
	evidence := map[string]any{"scope": drillScope, "rpoTarget": p.RPO.String(), "rtoTarget": p.RTO.String(), "backupInterval": p.BackupInterval.String(), "passed": false}
	defer func() { v, _ := json.Marshal(evidence); t.Logf("RECOVERY_EVIDENCE %s", v) }()
	ctx := t.Context()
	private := mongotest.PrivateDir(t)
	key := newMediaKey(t)
	source := mongotest.StartAuthReplica(t)
	sourceID := replicaID(t, source)
	db := source.Admin.Database(dbName)
	sourceApp := principal(t, source, "drill-service", "readWrite", dbName)
	backupURI := principal(t, source, "drill-backup", "read", dbName)
	sourceRepair := repairPrincipal(t, source)
	token, searchSecret := rand.Text(), rand.Text()
	es, integration := localSearch(t, searchSecret)
	seed(t, db, token)
	service, stop := fixtures.OpenWithURI(t, "dev", db, sourceApp, integration)
	func() { defer stop(); verifyService(t, service, token) }()
	sourceApply := maintain(t, ctx, maintenance, private, sourceRepair, "apply", "accounts.uid", 0)
	if len(sourceApply.Repairs) != 1 {
		t.Fatal("source repair did not run")
	}
	// A restored checkpoint must survive; a separate unfinished video sequence
	// must still be detectable before normal server startup repairs it.
	require(t, db.Collection("maintenance-checkpoints").FindOne(ctx, bson.M{"_id": "accounts.uid", "status": "complete"}).Err(), "confirmed source checkpoint")
	_, err = db.Collection("sequence-values").UpdateOne(ctx, bson.M{"_id": "video"}, bson.M{"$set": bson.M{"sequenceValue": int64(1)}})
	require(t, err, "prepare known sequence gap")
	firstStart := time.Now()
	mark(t, ctx, db, 1)
	firstMedia := snapshot(t, ctx, dump, private, backupURI, key, "first")
	firstComplete := time.Now()
	require(t, waitUntil(ctx, firstStart.Add(p.BackupInterval)), "wait for configured backup cadence")
	secondStart := time.Now()
	durable := mark(t, ctx, db, 2)
	want := inventory(t, db)
	selected := snapshot(t, ctx, dump, private, backupURI, key, "second")
	evidence["actualBackupStartSpacing"] = secondStart.Sub(firstStart).String()
	evidence["secondBackupDueUTC"] = firstStart.Add(p.BackupInterval).UTC()
	evidence["backupDispatchLag"] = secondStart.Sub(firstStart.Add(p.BackupInterval)).String()
	evidence["bothBackupsFitCadence"] = firstComplete.Before(firstStart.Add(p.BackupInterval)) && time.Now().Before(secondStart.Add(p.BackupInterval))
	evidence["configuredIntervalWithinRPO"] = p.BackupInterval <= p.RPO
	evidence["backupStartsUTC"] = []time.Time{firstStart.UTC(), secondStart.UTC()}
	evidence["lastBackupCompletedUTC"] = time.Now().UTC()
	evidence["durableWatermarkUTC"] = durable
	evidence["archiveSHA256"] = selected.digest
	evidence["archiveBytes"] = selected.size
	if firstMedia.digest == selected.digest {
		t.Fatal("independent backup generations unexpectedly identical")
	}
	// Exercise an outage late in the next backup window, not at dump completion.
	require(t, waitUntil(ctx, secondStart.Add(p.BackupInterval-p.BackupInterval/4)), "advance to the configured fault window")
	postBackup := mark(t, ctx, db, 3)
	evidence["acknowledgedAfterBackupUTC"] = postBackup
	fault := failSource(t, source)
	evidence["outageStartedUTC"] = fault.UTC()
	evidence["sourceOfflineConfirmedUTC"] = time.Now().UTC()
	defer func() {
		if _, ok := evidence["usableAndReconciledUTC"]; !ok {
			evidence["elapsedWithoutRecovery"] = time.Since(fault).String()
			evidence["rtoMet"] = false
		}
	}()
	// Target allocation, new operational users and service startup are inside RTO.
	target := mongotest.StartAuthReplica(t)
	if sourceID == replicaID(t, target) {
		t.Fatal("source and target endpoints unexpectedly coincide")
	}
	dst := target.Admin.Database(dbName)
	targetApp := principal(t, target, "drill-service", "readWrite", dbName)
	restoreURI := principal(t, target, "drill-restore", "restore", "admin")
	reader := principal(t, target, "drill-inspect", "read", dbName)
	repair := repairPrincipal(t, target)
	ns, err := dst.ListCollectionNames(ctx, bson.M{})
	require(t, err, "confirm fresh target")
	if len(ns) != 0 {
		t.Fatal("target is not empty")
	}
	restore(t, ctx, restoreBin, private, restoreURI, key, selected)
	evidence["archiveRestoredUTC"] = time.Now().UTC()
	actual := inventory(t, dst)
	if !maps.Equal(want, actual) {
		for name, spec := range want {
			if found := actual[name]; found != spec {
				t.Log("inventory mismatch", name, spec.Rows, found.Rows, spec.Indexes, found.Indexes)
			}
		}
		t.Fatal("restored BSON or index inventory differs")
	}
	evidence["collections"] = len(actual)
	rows, indexes := 0, 0
	for _, v := range actual {
		rows += v.Rows
		indexes += v.Indexes
	}
	evidence["rowsMatched"], evidence["indexesMatched"] = rows, indexes
	var water struct{ At time.Time }
	require(t, dst.Collection("drill-watermarks").FindOne(ctx, bson.M{"_id": 2}).Decode(&water), "recover water mark")
	if !water.At.Equal(durable) {
		t.Fatal("durable marker timestamp changed")
	}
	n, err := dst.Collection("drill-watermarks").CountDocuments(ctx, bson.M{"_id": 3})
	if err != nil || n != 0 {
		t.Fatal("post-snapshot committed marker crossed the restore point")
	}
	evidence["lostAcknowledgedMarkers"] = 1
	rpo := fault.Sub(water.At)
	evidence["actualRPO"] = rpo.String()
	evidence["rpoMet"] = rpo >= 0 && rpo <= p.RPO
	// Exercise a restored host with a missing nonunique index and a legacy counter.
	err = dst.Collection("videos").Indexes().DropOne(ctx, "pendingReview_1")
	require(t, err, "remove isolated nonunique read index")
	findings := maintain(t, ctx, maintenance, private, reader, "inspect", "", 0)
	missing := false
	for _, f := range findings.Inspections {
		if f.ID == "videos.pending" && f.Class == "index.missing-definition" {
			missing = true
		}
	}
	if !missing {
		t.Fatal("index inspection missed the isolated missing read index")
	}
	if counter(t, dst, "video") != 1 {
		t.Fatal("read-only inspection changed sequence")
	}
	gap := maintain(t, ctx, maintenance, private, reader, "plan", "videos.id", 0)
	if len(gap.Repairs) != 1 || gap.Repairs[0].State == "clean" {
		t.Fatal("read-only plan did not identify the gap")
	}
	maintain(t, ctx, maintenance, private, reader, "verify", "videos.id", 1)
	for range 2 {
		maintain(t, ctx, maintenance, private, repair, "apply", "videos.id", 0)
		if counter(t, dst, "video") != 88 {
			t.Fatal("archive high water was not preserved")
		}
	}
	maintain(t, ctx, maintenance, private, reader, "verify", "videos.id", 0)
	require(t, dst.Collection("maintenance-checkpoints").FindOne(ctx, bson.M{"_id": "accounts.uid", "status": "complete"}).Err(), "restore earlier migration checkpoint")
	srv, stopTarget := fixtures.OpenWithURI(t, "dev", dst, targetApp, integration)
	defer stopTarget()
	verifyService(t, srv, token) // Mongo checks visibility even when the peer still offers stale IDs.
	rebuildSearch(t, dst, srv, es, token)
	verifyService(t, srv, token)
	pending, err := dst.Collection("verification-delivery-statements").CountDocuments(ctx, bson.M{"outcome": "reserved", "open": true, "restoration": "pending", "revision": int64(1)})
	require(t, err, "verify restored unconfirmed receipt")
	if pending != 1 {
		t.Fatal("restored mail receipt was consumed without evidence")
	}
	// Require the repaired index and the custom historical index after startup.
	after := inventory(t, dst)
	if after["videos"].IndexDigest != want["videos"].IndexDigest || after["browsing-histories"].IndexDigest != want["browsing-histories"].IndexDigest {
		t.Fatal("index rebuild changed the restored contract")
	}
	end := time.Now()
	rto := end.Sub(fault)
	evidence["usableAndReconciledUTC"] = end.UTC()
	evidence["actualRTO"] = rto.String()
	lossOK, serviceOK := p.meets(rpo, rto)
	evidence["rpoMet"], evidence["rtoMet"] = lossOK, serviceOK
	evidence["passed"] = lossOK && serviceOK
	if evidence["passed"] != true {
		t.Fatal("isolated recovery objective exceeded")
	}
}

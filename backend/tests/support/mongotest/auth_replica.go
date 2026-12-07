package mongotest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// StartAuthReplica never accepts an external server URI.
// The fresh child must log its own successful bind in our empty directory
// before the localhost bootstrap exception is used.
func StartAuthReplica(t testing.TB) AuthReplica {
	t.Helper()
	binary := os.Getenv("KANRI_TEST_MONGOD_EXE")
	if binary == "" {
		found, err := exec.LookPath("mongod")
		if err != nil {
			t.Skip("isolated authorization test requires mongod or KANRI_TEST_MONGOD_EXE")
		}
		binary = found
	}
	dir := PrivateDir(t)
	dbPath := filepath.Join(dir, "data")
	if err := os.Mkdir(dbPath, 0700); err != nil {
		t.Fatal(err)
	}
	sock, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := sock.Addr().(*net.TCPAddr)
	if err := sock.Close(); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 48)
	if _, err := rand.Read(key); err != nil {
		t.Fatal("could not generate fixture key")
	}
	keyPath := filepath.Join(dir, "replica.key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0600); err != nil {
		t.Fatal("could not write fixture key")
	}
	logPath := filepath.Join(dir, "mongod.log")
	cmd := exec.Command(binary, "--auth", "--keyFile", keyPath, "--replSet", "audit-fixture", "--bind_ip", "127.0.0.1", "--port", strconv.Itoa(addr.Port), "--dbpath", dbPath, "--logpath", logPath, "--wiredTigerCacheSizeGB", "0.25", "--setParameter", "ttlMonitorSleepSecs=1")
	cmd.Dir = dir
	cmd.Env = []string{"TMP=" + dir, "TEMP=" + dir, "TMPDIR=" + dir}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	if err := cmd.Start(); err != nil {
		t.Fatal("could not start isolated MongoDB")
	}
	exit := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exit) }()
	t.Cleanup(func() {
		select {
		case <-exit:
			return
		default:
			_ = cmd.Process.Kill()
			<-exit
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	t.Cleanup(cancel)
	timer := time.NewTicker(100 * time.Millisecond)
	defer timer.Stop()
	for {
		log, err := os.ReadFile(logPath)
		if err == nil && bytes.Contains(log, []byte("Waiting for connections")) {
			break
		}
		select {
		case <-exit:
			t.Fatal("isolated mongod exited before binding")
		case <-ctx.Done():
			t.Fatal("isolated mongod did not bind")
		case <-timer.C:
		}
	}
	uri := "mongodb://" + addr.String() + "/?directConnection=true"
	local := connect(t, uri, "", "", "")
	member := "localhost:" + strconv.Itoa(addr.Port)
	run(t, ctx, local.Database("admin"), bson.D{{Key: "replSetInitiate", Value: bson.M{"_id": "audit-fixture", "members": bson.A{bson.M{"_id": 0, "host": member}}}}})
	for {
		var state struct {
			Primary bool   `bson:"isWritablePrimary"`
			Set     string `bson:"setName"`
		}
		err := local.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&state)
		if err == nil && state.Primary && state.Set == "audit-fixture" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("fixture replica did not elect its primary")
		case <-exit:
			t.Fatal("fixture replica exited")
		case <-timer.C:
		}
	}
	password := rand.Text()
	run(t, ctx, local.Database("admin"), bson.D{{Key: "createUser", Value: "fixture-admin"}, {Key: "pwd", Value: password}, {Key: "roles", Value: bson.A{bson.M{"role": "root", "db": "admin"}}}})
	base := "mongodb://" + addr.String() + "/?replicaSet=audit-fixture"
	admin := connect(t, base, "admin", "fixture-admin", password)
	return AuthReplica{Context: ctx, URI: base, Admin: admin, ownedAdmin: admin}
}

func connect(t testing.TB, uri, db, user, password string) *mongo.Client {
	t.Helper()
	opts := options.Client().ApplyURI(uri).SetServerSelectionTimeout(3 * time.Second)
	if user != "" {
		opts.SetAuth(options.Credential{AuthSource: db, Username: user, Password: password})
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		t.Fatal("could not open isolated client")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = client.Disconnect(ctx)
	})
	return client
}
func run(t testing.TB, ctx context.Context, db *mongo.Database, cmd bson.D) {
	t.Helper()
	if err := db.RunCommand(ctx, cmd).Err(); err != nil {
		// Never format the command or its error: test commands include fresh credentials.
		t.Fatalf("isolated setup command %s failed", cmd[0].Key)
	}
}

type AuthReplica struct {
	Context    context.Context
	URI        string
	Admin      *mongo.Client
	ownedAdmin *mongo.Client
}

// Client authenticates only against this fixture's private replica set.
func (r AuthReplica) Client(t testing.TB, db, user, password string) *mongo.Client {
	return connect(t, r.URI, db, user, password)
}

// CredentialURI returns a connection string for code which accepts only a URI.
// This value contains fixture credentials and must never be logged.
func (r AuthReplica) CredentialURI(db, user, password string) string {
	u, _ := url.Parse(r.URI)
	u.User = url.UserPassword(user, password)
	q := u.Query()
	q.Set("authSource", db)
	u.RawQuery = q.Encode()
	return u.String()
}

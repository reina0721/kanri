//go:build recoverydrill

package recoverydrill

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const dbName = "recovery_drill"

func require(t testing.TB, err error, operation string) {
	t.Helper()
	if err != nil {
		t.Fatalf("isolated recovery failed at %s", operation)
	}
}

// The child cannot inherit an operational URI, cloud credentials, a proxy, or a
// .env directory. The command line contains file paths and nonsecret switches.
func child(ctx context.Context, bin, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = []string{"TMP=" + dir, "TEMP=" + dir, "TMPDIR=" + dir, "HOME=" + dir, "AWS_EC2_METADATA_DISABLED=true"}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	return cmd
}

type limitBuffer struct{ bytes.Buffer }

func (b *limitBuffer) Write(p []byte) (int, error) {
	if len(p) > 16<<20-b.Len() {
		return 0, errors.New("fixture output exceeds limit")
	}
	return b.Buffer.Write(p)
}

// Prevent io.Copy from promoting bytes.Buffer.ReadFrom past the fixture limit.
func (b *limitBuffer) ReadFrom(r io.Reader) (int64, error) { return io.Copy(struct{ io.Writer }{b}, r) }

type media struct {
	path, digest string
	size         int
}

func privateConfig(t testing.TB, dir, uri string) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "mongo-*.yaml")
	require(t, err, "private tools configuration")
	// JSON is a YAML subset. No URI or password is ever interpolated into a shell.
	err = json.NewEncoder(f).Encode(map[string]string{"uri": uri})
	closeErr := f.Close()
	require(t, err, "encode private tools configuration")
	require(t, closeErr, "close private tools configuration")
	return f.Name()
}

func snapshot(t testing.TB, ctx context.Context, dump, dir, uri string, aead cipher.AEAD, name string) media {
	t.Helper()
	cfg := privateConfig(t, dir, uri)
	defer os.Remove(cfg)
	cmd := child(ctx, dump, dir, "--config", cfg, "--db", dbName, "--archive", "--gzip", "--quiet")
	var out limitBuffer
	defer func() { clear(out.Bytes()) }()
	cmd.Stdout = &out
	require(t, cmd.Run(), "mongodump")
	if out.Len() == 0 {
		t.Fatal("mongodump produced no archive")
	}
	// GCMWithRandomNonce writes the generated nonce into the ciphertext.
	ciphertext := aead.Seal(nil, nil, out.Bytes(), []byte(dbName))
	path := filepath.Join(dir, name+".gcm")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require(t, err, "new backup medium")
	_, err = file.Write(ciphertext)
	syncErr := file.Sync()
	closeErr := file.Close()
	require(t, err, "write encrypted medium")
	require(t, syncErr, "flush encrypted medium")
	require(t, closeErr, "close encrypted medium")
	sum := sha256.Sum256(ciphertext)
	return media{path, hex.EncodeToString(sum[:]), len(ciphertext)}
}

func restore(t testing.TB, ctx context.Context, restoreBin, dir, uri string, aead cipher.AEAD, m media) {
	t.Helper()
	ciphertext, err := os.ReadFile(m.path)
	require(t, err, "read backup medium")
	sum := sha256.Sum256(ciphertext)
	if hex.EncodeToString(sum[:]) != m.digest {
		t.Fatal("backup medium digest mismatch")
	}
	archive, err := aead.Open(nil, nil, ciphertext, []byte(dbName))
	require(t, err, "authenticate backup medium")
	defer clear(archive)
	cfg := privateConfig(t, dir, uri)
	defer os.Remove(cfg)
	cmd := child(ctx, restoreBin, dir, "--config", cfg, "--archive", "--gzip", "--nsInclude", dbName+".*", "--stopOnError", "--quiet")
	cmd.Stdin = bytes.NewReader(archive)
	require(t, cmd.Run(), "mongorestore into empty target")
}

func newMediaKey(t testing.TB) cipher.AEAD {
	t.Helper()
	var key [32]byte
	_, err := rand.Read(key[:])
	require(t, err, "backup key")
	block, err := aes.NewCipher(key[:])
	clear(key[:])
	require(t, err, "prepare backup cipher")
	a, err := cipher.NewGCMWithRandomNonce(block)
	require(t, err, "prepare authenticated encryption")
	return a
}

func principal(t testing.TB, rs mongotest.AuthReplica, name, role, authDB string) string {
	t.Helper()
	password := rand.Text()
	cmd := bson.D{{Key: "createUser", Value: name}, {Key: "pwd", Value: password}, {Key: "roles", Value: bson.A{bson.M{"role": role, "db": authDB}}}}
	require(t, rs.Admin.Database(dbName).RunCommand(t.Context(), cmd).Err(), "provision "+name)
	var grant struct {
		Users []struct{ Roles []struct{ Role, DB string } }
	}
	require(t, rs.Admin.Database(dbName).RunCommand(t.Context(), bson.D{{Key: "usersInfo", Value: name}, {Key: "showCredentials", Value: false}}).Decode(&grant), "inventory "+name)
	if len(grant.Users) != 1 || len(grant.Users[0].Roles) != 1 || grant.Users[0].Roles[0].Role != role || grant.Users[0].Roles[0].DB != authDB {
		t.Fatal("unexpected isolated principal grants", name)
	}
	return rs.CredentialURI(dbName, name, password)
}

func replicaID(t testing.TB, rs mongotest.AuthReplica) bson.ObjectID {
	t.Helper()
	var doc struct {
		Config struct {
			Settings struct {
				ID bson.ObjectID `bson:"replicaSetId"`
			}
		}
	}
	require(t, rs.Admin.Database("admin").RunCommand(t.Context(), bson.D{{Key: "replSetGetConfig", Value: 1}}).Decode(&doc), "verify private replica identity")
	if doc.Config.Settings.ID.IsZero() {
		t.Fatal("missing private replica identity")
	}
	return doc.Config.Settings.ID
}

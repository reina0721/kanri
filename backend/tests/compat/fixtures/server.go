// Package fixtures starts the generated full release against test-owned resources.
package fixtures

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/kernel/host"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Server struct {
	URL    string
	client *http.Client
}

func (s *Server) Client() *http.Client { return s.client }

func certificate(t testing.TB) (string, string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	priv := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pub) {
		t.Fatal("invalid fixture certificate")
	}
	return string(pub), string(priv), roots
}

// Start uses the caller's disposable database. Cleanup drains the listener before
// the caller's database cleanup runs.
func Start(t *testing.T, environment string, db *mongo.Database) *Server {
	t.Helper()
	return StartWithConfig(t, environment, db, nil)
}

// StartWithConfig binds integration settings for caller-owned test providers.
func StartWithConfig(t testing.TB, environment string, db *mongo.Database, integration map[string]string) *Server {
	t.Helper()
	server, stop := Open(t, environment, db, integration)
	t.Cleanup(stop)
	return server
}

// Open starts a full release. The caller must stop it before releasing its database.
func Open(t testing.TB, environment string, db *mongo.Database, integration map[string]string) (*Server, func()) {
	t.Helper()
	return OpenWithURI(t, environment, db, os.Getenv("KANRI_TEST_MONGODB_URI"), integration)
}

// StartEmbedded starts the generated full release backed by the pure-Go embedded
// single-file database engine (no external MongoDB required).
func StartEmbedded(t testing.TB, environment string, embeddedPath string, integration map[string]string) *Server {
	t.Helper()
	server, stop := OpenEmbedded(t, environment, embeddedPath, integration)
	t.Cleanup(stop)
	return server
}

// OpenEmbedded starts the full release against an embedded single-file database.
func OpenEmbedded(t testing.TB, environment string, embeddedPath string, integration map[string]string) (*Server, func()) {
	t.Helper()
	if embeddedPath == "" {
		t.Fatal("missing embedded database path")
	}
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := socket.Addr().(*net.TCPAddr)
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Dir(embeddedPath)
	t.Setenv("KANRI_DATA_DIR", dataDir)
	cert, key, roots := certificate(t)
	inputs := map[string]string{
		"SERVER_ENV":      environment,
		"SERVER_HOST":     address.IP.String(),
		"SERVER_PORT":     strconv.Itoa(address.Port),
		"SERVER_TLS_MODE": "direct",
		"SSL_CERT":        cert,
		"SSL_KEY":         key,
		"KANRI_DATA_DIR":  dataDir,
	}
	for k, value := range integration {
		if _, local := inputs[k]; local {
			t.Fatalf("integration setting conflicts with fixture setting %s", k)
		}
		inputs[k] = value
	}
	if _, specified := inputs["LOG_LEVEL"]; !specified {
		inputs["LOG_LEVEL"] = "error"
	}
	catalog := serverfull.Catalog()
	plan, err := assemble.Build(t.Context(), catalog, func(_ context.Context, keys []string) (map[string]string, error) {
		out := make(map[string]string, len(keys))
		for _, k := range keys {
			if v, ok := inputs[k]; ok {
				out[k] = v
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
	stop := func() {
		client.CloseIdleConnections()
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}
	return &Server{URL: "https://" + address.String(), client: client}, stop
}

// OpenWithURI binds the same generated profile to a caller-owned, privately
// authenticated replica without placing its credentials in the process environment.
func OpenWithURI(t testing.TB, environment string, db *mongo.Database, uri string, integration map[string]string) (*Server, func()) {
	t.Helper()
	if uri == "" {
		t.Fatal("missing replica fixture")
	}
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := socket.Addr().(*net.TCPAddr)
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	WriteMongoTopology(t, dataDir, db.Name(), uri)
	t.Setenv("KANRI_DATA_DIR", dataDir)
	cert, key, roots := certificate(t)
	inputs := map[string]string{"SERVER_ENV": environment, "SERVER_HOST": address.IP.String(), "SERVER_PORT": strconv.Itoa(address.Port), "SERVER_TLS_MODE": "direct", "SSL_CERT": cert, "SSL_KEY": key, "KANRI_DATA_DIR": dataDir}
	for key, value := range integration {
		if _, local := inputs[key]; local {
			t.Fatalf("integration setting conflicts with fixture setting %s", key)
		}
		inputs[key] = value
	}
	if _, specified := inputs["LOG_LEVEL"]; !specified {
		inputs["LOG_LEVEL"] = "error"
	}
	catalog := serverfull.Catalog()
	plan, err := assemble.Build(t.Context(), catalog, func(_ context.Context, keys []string) (map[string]string, error) {
		out := make(map[string]string, len(keys))
		for _, k := range keys {
			if v, ok := inputs[k]; ok {
				out[k] = v
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
	stop := func() {
		client.CloseIdleConnections()
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}
	return &Server{URL: "https://" + address.String(), client: client}, stop
}

// WriteMongoTopology binds all document roles to the caller-owned test database.
func WriteMongoTopology(t testing.TB, dataDir, database, uri string) {
	t.Helper()
	topo := storage.TopologyDocument{
		Version: storage.TopologyVersion,
		Stores: map[string]storage.StoreSpec{
			"primary-doc": {
				Kind:   storage.KindDatastore,
				Driver: "mongodb",
				Config: map[string]any{"uri": uri, "database": database},
			},
			"mem-cache":   {Kind: storage.KindCache, Driver: "memory"},
			"local-blobs": {Kind: storage.KindBlob, Driver: "local", Config: map[string]any{"root": filepath.Join(dataDir, "blobs")}},
			"mem-pubsub":  {Kind: storage.KindPubSub, Driver: "memory"},
		},
		Roles: storage.RoleBindings{
			Config: "primary-doc",
			Data:   "primary-doc",
			Audit:  "primary-doc",
			Jobs:   "primary-doc",
			Cache:  "mem-cache",
			Blob:   "local-blobs",
			PubSub: "mem-pubsub",
		},
		Bindings: map[string]storage.DomainBinding{},
	}
	rawTopo, err := json.Marshal(topo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "topology.json"), rawTopo, 0o600); err != nil {
		t.Fatal(err)
	}
}

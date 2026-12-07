package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/embedded"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/connstring"
)

// Tester validates embedded or external MongoDB connectivity during Setup Mode.
type Tester struct{}

func New() Tester { return Tester{} }

func (Tester) TestDatabase(ctx context.Context, cfg setup.DatabaseConfig) setup.ProbeResult {
	start := time.Now()
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = setup.DBModeEmbedded
	}

	switch mode {
	case setup.DBModeEmbedded:
		path := strings.TrimSpace(cfg.EmbeddedPath)
		if path == "" {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.invalid_path",
				Message:   "Embedded database file path is required.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		if strings.ContainsRune(path, '\x00') {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.invalid_path",
				Message:   "Embedded database path contains invalid characters.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		if err := embedded.CheckPath(path); err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.embedded_unavailable",
				Message:   err.Error(),
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		return setup.ProbeResult{
			OK:        true,
			Code:      "setup.database.embedded_ok",
			Message:   "Embedded standalone database path is ready and writable.",
			LatencyMs: time.Since(start).Milliseconds(),
			Details: map[string]any{
				"mode":       setup.DBModeEmbedded,
				"replicaSet": "kanri-embedded",
			},
		}

	case setup.DBModeExternal, "mongodb":
		uri := strings.TrimSpace(cfg.URI)
		if uri == "" {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.invalid_uri",
				Message:   "MongoDB connection URI is required.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		if !strings.HasPrefix(uri, connstring.SchemeMongoDBSRV+"://") {
			if _, err := connstring.ParseAndValidate(uri); err != nil {
				return setup.ProbeResult{
					OK:        false,
					Code:      "setup.database.invalid_uri",
					Message:   "MongoDB URI format is invalid.",
					LatencyMs: time.Since(start).Milliseconds(),
				}
			}
		}
		if (strings.TrimSpace(cfg.Username) == "") != (cfg.Password == "") {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.invalid_credentials",
				Message:   "Both username and password must be supplied together.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		tlsCfg, err := buildTLS(cfg.TLSCABase64, cfg.TLSCertBase64, cfg.TLSKeyBase64)
		if err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.invalid_tls",
				Message:   err.Error(),
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}

		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		opts := options.Client().
			ApplyURI(uri).
			SetAppName("Kanri-Setup-Probe").
			SetConnectTimeout(5 * time.Second).
			SetServerSelectionTimeout(5 * time.Second).
			SetTimeout(5 * time.Second).
			SetMaxPoolSize(2)
		if strings.TrimSpace(cfg.Username) != "" {
			opts.SetAuth(options.Credential{
				AuthSource: "admin",
				Username:   strings.TrimSpace(cfg.Username),
				Password:   cfg.Password,
			})
		}
		if tlsCfg != nil {
			opts.SetTLSConfig(tlsCfg)
		}

		client, err := mongo.Connect(opts)
		if err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.connect_failed",
				Message:   "Unable to initialize MongoDB client.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		defer func() {
			discCtx, discCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer discCancel()
			_ = client.Disconnect(discCtx) // best-effort cleanup of ephemeral probe client
		}()

		if err := client.Ping(probeCtx, readpref.Primary()); err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.unreachable",
				Message:   "MongoDB primary is unreachable or authentication failed.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}

		var hello struct {
			SetName string `bson:"setName"`
			Msg     string `bson:"msg"`
		}
		if err := client.Database("admin").RunCommand(probeCtx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.hello_failed",
				Message:   "Unable to inspect MongoDB topology.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		if hello.SetName == "" && hello.Msg != "isdbgrid" {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.database.replica_set_required",
				Message:   "External MongoDB must run as a replica set (or mongos) to support transactions. Enable replSet or use Embedded Standalone mode.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		details := map[string]any{"mode": "mongodb"}
		if hello.SetName != "" {
			details["replicaSet"] = hello.SetName
		} else {
			details["topology"] = "sharded"
		}
		return setup.ProbeResult{
			OK:        true,
			Code:      "setup.database.mongodb_ok",
			Message:   "MongoDB primary connected and replica set verified.",
			LatencyMs: time.Since(start).Milliseconds(),
			Details:   details,
		}

	default:
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.database.invalid_mode",
			Message:   fmt.Sprintf("Unsupported database mode %q.", cfg.Mode),
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
}

func buildTLS(ca, cert, key string) (*tls.Config, error) {
	if strings.TrimSpace(ca) == "" && strings.TrimSpace(cert) == "" && strings.TrimSpace(key) == "" {
		return nil, nil
	}
	caPEM, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ca))
	if err != nil || len(caPEM) == 0 {
		return nil, fmt.Errorf("invalid base64 CA certificate")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("invalid PEM CA certificate")
	}
	certPEM, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cert))
	if err != nil || len(certPEM) == 0 {
		return nil, fmt.Errorf("invalid base64 client certificate")
	}
	keyPEM, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(keyPEM) == 0 {
		return nil, fmt.Errorf("invalid base64 client private key")
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		if blk, _ := pem.Decode(certPEM); blk == nil {
			return nil, fmt.Errorf("invalid PEM client certificate")
		}
		return nil, fmt.Errorf("client certificate and private key do not match")
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, Certificates: []tls.Certificate{pair}}, nil
}

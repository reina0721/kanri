package pool

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"maps"
	"math"
	"math/big"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

type sectionMap map[string]string

func (s sectionMap) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestDatabaseSettings(t *testing.T) {
	values := sectionMap{"DATABASE_URI": "mongodb://node1:27017,node2:27017/", "DATABASE_NAME": "media", "DATABASE_USERNAME": "reader@example", "DATABASE_PASSWORD": "a:/?%"}
	c, err := Parse(t.Context(), values)
	if err != nil {
		t.Fatal(err)
	}
	if c.URI != "mongodb://node1:27017,node2:27017/" || c.Name != "media" || c.Username != "reader@example" || c.Password != "a:/?%" || c.Timeout != 8*time.Second || c.MaxPoolSize != 100 || c.AppName != "Kanri" {
		t.Fatal("incorrect database settings")
	}
	for _, kv := range [][2]string{{"DATABASE_TLS_CA_BASE64", "ignored"}, {"DATABASE_TIMEOUT", "0s"}} {
		values[kv[0]] = kv[1]
		if _, err := Parse(t.Context(), values); err == nil {
			t.Error("should reject", kv[0])
		}
		delete(values, kv[0])
	}
}

func TestDatabaseConfigErrorsIdentifyOnlyDeclaredField(t *testing.T) {
	base := sectionMap{"DATABASE_NAME": "media", "DATABASE_URI": "mongodb://example.test/", "DATABASE_USERNAME": "reader", "DATABASE_PASSWORD": "private-fixture"}
	top := time.Duration(math.MaxInt64 / 3)
	for _, tc := range []struct{ key, value string }{
		{"DATABASE_URI", ""}, {"DATABASE_URI", "not-mongo://private-fixture"}, {"DATABASE_URI", "mongodb://reader:private-fixture@localhost/?maxPoolSize=bogus"},
		{"DATABASE_NAME", ""}, {"DATABASE_USERNAME", ""}, {"DATABASE_PASSWORD", ""},
		{"DATABASE_TIMEOUT", "private-fixture"}, {"DATABASE_TIMEOUT", "0s"},
		{"DATABASE_TIMEOUT", (top + 1).String()}, {"DATABASE_TIMEOUT", "9223372036854775808ns"},
		{"DATABASE_MAX_POOL_SIZE", "private-fixture"}, {"DATABASE_MAX_POOL_SIZE", "0"}, {"DATABASE_MAX_POOL_SIZE", "4294967296"}, {"DATABASE_MAX_POOL_SIZE", "18446744073709551616"},
	} {
		values := maps.Clone(base)
		values[tc.key] = tc.value
		_, err := Parse(t.Context(), values)
		f, ok := errors.AsType[*configport.FieldError](err)
		if !ok || f.Field != tc.key || err.Error() != "invalid configuration field "+tc.key {
			t.Fatalf("expected a field-only failure for %s, got %v", tc.key, err)
		}
	}
	base["DATABASE_MAX_POOL_SIZE"] = "4294967295"
	base["DATABASE_TIMEOUT"] = top.String()
	c, err := Parse(t.Context(), base)
	if err != nil || c.Timeout != top || c.MaxPoolSize != math.MaxUint32 {
		t.Fatal("valid largest pool size or init budget changed", err)
	}
}

func TestTLSMaterialFields(t *testing.T) {
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, pub, private)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(kind string, data []byte) string {
		return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}))
	}
	const ca, cert, key = "DATABASE_TLS_CA_BASE64", "DATABASE_TLS_CERT_BASE64", "DATABASE_TLS_KEY_BASE64"
	base := sectionMap{"DATABASE_NAME": "media", "DATABASE_URI": "mongodb://example.test/", ca: encode("CERTIFICATE", der), cert: encode("CERTIFICATE", der), key: encode("PRIVATE KEY", keyDER)}
	c, err := Parse(t.Context(), base)
	if err != nil || c.TLS == nil || c.TLS.RootCAs == nil || len(c.TLS.Certificates) != 1 {
		t.Fatal("valid TLS set rejected", err)
	}
	for _, field := range []string{ca, cert, key} {
		for _, value := range []string{"", "private fixture!", "cHJpdmF0ZS1maXh0dXJl"} {
			values := maps.Clone(base)
			values[field] = value
			_, err := Parse(t.Context(), values)
			if f, ok := errors.AsType[*configport.FieldError](err); !ok || f.Field != field || err.Error() != "invalid configuration field "+field {
				t.Fatalf("invalid TLS material did not identify %s safely", field)
			}
		}
	}
}

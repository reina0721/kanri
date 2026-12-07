package secretreader

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/tests/support/credentialtest"
)

const secretAuthority = "secretsmanager.us-east-1.amazonaws.com"

// Validate the actual SigV4 request at the local TLS receiver. Re-sign the
// signed header subset with the independently held matching deployment secret.
func validSecretSignature(r *http.Request, body []byte, id, key string) bool {
	auth := r.Header.Get("Authorization")
	_, tail, ok := strings.Cut(auth, "SignedHeaders=")
	if !ok {
		return false
	}
	fields, _, ok := strings.Cut(tail, ",")
	if !ok {
		return false
	}
	signed := r.Clone(r.Context())
	signed.Header = make(http.Header)
	signed.URL.Scheme = "https"
	signed.URL.Host = secretAuthority
	for name := range strings.SplitSeq(fields, ";") {
		if name != "host" {
			for _, v := range r.Header.Values(name) {
				signed.Header.Add(name, v)
			}
		}
	}
	timestamp, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil {
		return false
	}
	digest := sha256.Sum256(body)
	err = v4.NewSigner().SignHTTP(r.Context(), aws.Credentials{AccessKeyID: id, SecretAccessKey: key}, signed, hex.EncodeToString(digest[:]), "secretsmanager", "us-east-1", timestamp)
	return err == nil && hmac.Equal([]byte(auth), []byte(signed.Header.Get("Authorization")))
}

func TestRotatedAWSKeysSignOnlyAuthorizedSecretReads(t *testing.T) {
	window := credentialtest.New()
	ids := map[string]string{"old-fixture": window.Old, "new-fixture": window.New}
	var attempts, reads atomic.Int32
	const value = "fixture-only-return"
	local := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		data, err := io.ReadAll(r.Body)
		var in struct{ SecretId string }
		if err != nil || json.Unmarshal(data, &in) != nil || r.Method != "POST" || r.Host != secretAuthority || r.URL.Path != "/" || r.Header.Get("X-Amz-Target") != "secretsmanager.GetSecretValue" {
			t.Error("unexpected AWS protocol operation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw := r.Header.Get("Authorization")
		_, rest, _ := strings.Cut(raw, "Credential=")
		id, _, _ := strings.Cut(rest, "/")
		key := ids[id]
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		if key == "" || !window.Accept(key) || in.SecretId != "allowed-fixture" || !validSecretSignature(r, data, id, key) {
			w.Header().Set("X-Amzn-Errortype", "AccessDeniedException")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"__type":"AccessDeniedException","message":"denied"}`)
			return
		}
		reads.Add(1)
		_, _ = io.WriteString(w, `{"SecretString":"`+value+`"}`)
	}))
	defer local.Close()
	dst, err := url.Parse(local.URL)
	if err != nil {
		t.Fatal(err)
	}
	localTransport := local.Client().Transport
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != secretAuthority {
			return nil, errors.New("unexpected SDK destination")
		}
		// Preserve the SDK-signed logical Host; only the TLS socket is local.
		clone := r.Clone(r.Context())
		clone.Host = r.URL.Host
		clone.URL.Host = dst.Host
		return localTransport.RoundTrip(clone)
	})}
	bind := func(id, key, name string) func() error {
		c, err := Bind(Inputs{Settings: Config{Region: "us-east-1", KeyID: id, KeySecret: key, Resources: map[string]string{"app.fixture": name}}, Client: client})
		if err != nil {
			t.Fatal("synthetic client unavailable")
		}
		return func() error {
			response, err := c.ReadResource(t.Context(), "app.fixture")
			v, present := response.Value, response.State == secrets.Present
			if err != nil {
				if v != "" || present {
					t.Fatal("denied read returned secret material")
				}
				return err
			}
			if !present || v != value {
				t.Fatal("authorized read returned no fixture")
			}
			return nil
		}
	}
	window.Exercise(t, bind("old-fixture", window.Old, "allowed-fixture"), bind("new-fixture", window.New, "allowed-fixture"))
	if err := bind("new-fixture", window.New, "outside-scope")(); err == nil {
		t.Fatal("current key read another secret")
	}
	if err := bind("new-fixture", window.Old, "allowed-fixture")(); err == nil {
		t.Fatal("wrong signing secret accepted")
	}
	if attempts.Load() != 8 || reads.Load() != 4 {
		t.Fatalf("signed attempts=%d reads=%d", attempts.Load(), reads.Load())
	}
}

package fixtures

import (
	"crypto/tls"
	"crypto/x509"
	"testing"
)

func TestTLSFixtureTrustsOnlyIssuedLoopbackCertificate(t *testing.T) {
	cert, key, roots := certificate(t)
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "other.example"}); err == nil {
		t.Fatal("fixture certificate accepted an unrelated origin")
	}
	_, _, other := certificate(t)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: other, DNSName: "127.0.0.1"}); err == nil {
		t.Fatal("independent fixtures share trust")
	}
}

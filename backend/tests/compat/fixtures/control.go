package fixtures

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/http"
	"testing"
	"time"
)

// LogControlTLS issues a client identity for one test-owned control listener.
// Both clients validate the server against its newly generated certificate.
func LogControlTLS(t testing.TB, settings map[string]string) (authenticated, anonymous *http.Client, operatorDER []byte) {
	t.Helper()
	cert, key, roots := certificate(t)
	makeKey := func() *ecdsa.PrivateKey {
		t.Helper()
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	now := time.Now()
	caKey, clientKey := makeKey(), makeKey()
	ca := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	authorityDER, err := x509.CreateCertificate(rand.Reader, &ca, &ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	clientCert := x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	operatorDER, err = x509.CreateCertificate(rand.Reader, &clientCert, &ca, &clientKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	settings["LOG_CONTROL_LISTEN"] = "127.0.0.1:0"
	settings["LOG_CONTROL_SERVER_CERT"] = cert
	settings["LOG_CONTROL_SERVER_KEY"] = key
	settings["LOG_CONTROL_CLIENT_CA"] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authorityDER}))
	client := func(certs ...tls.Certificate) *http.Client {
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13, Certificates: certs}}
		t.Cleanup(tr.CloseIdleConnections)
		return &http.Client{Transport: tr, Timeout: 3 * time.Second}
	}
	return client(tls.Certificate{Certificate: [][]byte{operatorDER}, PrivateKey: clientKey}), client(), operatorDER
}

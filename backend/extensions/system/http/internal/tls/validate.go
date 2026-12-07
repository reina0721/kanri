package tls

import (
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
)

func Validate(cert *tls.Certificate) error {
	if len(cert.Certificate) == 0 {
		return errors.New("empty HTTP TLS certificate chain")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return fmt.Errorf("parse HTTP TLS certificate: %w", err)
	}
	key, ok := cert.PrivateKey.(crypto.Signer)
	public, comparable := leaf.PublicKey.(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !comparable || !public.Equal(key.Public()) {
		return errors.New("HTTP TLS private key does not match the certificate")
	}
	return nil
}

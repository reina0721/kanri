package saml

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	dsig "github.com/russellhaering/goxmldsig"
)

func generateTestIdPCert(t *testing.T) (*rsa.PrivateKey, *x509.Certificate, string) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-idp.example"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return priv, cert, string(pemBytes)
}

func buildTestSAMLResponseXML(assertionID, issuer, spEntity, acsURL, audience, email string, now time.Time) string {
	issueInstant := now.UTC().Format(time.RFC3339)
	notBefore := now.Add(-time.Minute).UTC().Format(time.RFC3339)
	notOnOrAfter := now.Add(5 * time.Minute).UTC().Format(time.RFC3339)
	return fmt.Sprintf(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_resp1" Version="2.0" IssueInstant="%s" Destination="%s">
  <saml:Issuer>%s</saml:Issuer>
  <samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></samlp:Status>
  <saml:Assertion ID="%s" Version="2.0" IssueInstant="%s">
    <saml:Issuer>%s</saml:Issuer>
    <saml:Subject>
      <saml:NameID>%s</saml:NameID>
      <saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">
        <saml:SubjectConfirmationData NotOnOrAfter="%s" Recipient="%s"/>
      </saml:SubjectConfirmation>
    </saml:Subject>
    <saml:Conditions NotBefore="%s" NotOnOrAfter="%s">
      <saml:AudienceRestriction><saml:Audience>%s</saml:Audience></saml:AudienceRestriction>
    </saml:Conditions>
    <saml:AuthnStatement AuthnInstant="%s" SessionNotOnOrAfter="%s">
      <saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport</saml:AuthnContextClassRef></saml:AuthnContext>
    </saml:AuthnStatement>
    <saml:AttributeStatement>
      <saml:Attribute Name="email"><saml:AttributeValue>%s</saml:AttributeValue></saml:Attribute>
    </saml:AttributeStatement>
  </saml:Assertion>
</samlp:Response>`, issueInstant, acsURL, issuer, assertionID, issueInstant, issuer, email, notOnOrAfter, acsURL, notBefore, notOnOrAfter, audience, issueInstant, notOnOrAfter, email)
}

type testKeyStore struct {
	priv *rsa.PrivateKey
	cert []byte
}

func (k testKeyStore) GetKeyPair() (*rsa.PrivateKey, []byte, error) {
	return k.priv, k.cert, nil
}

func signSAMLResponse(t *testing.T, rawXML string, priv *rsa.PrivateKey, cert *x509.Certificate) string {
	t.Helper()
	doc := etree.NewDocument()
	if err := doc.ReadFromString(rawXML); err != nil {
		t.Fatalf("ReadFromString: %v", err)
	}
	ks := testKeyStore{priv: priv, cert: cert.Raw}
	ctx := dsig.NewDefaultSigningContext(ks)
	signed, err := ctx.SignEnveloped(doc.Root())
	if err != nil {
		t.Fatalf("SignEnveloped: %v", err)
	}
	outDoc := etree.NewDocument()
	outDoc.SetRoot(signed)
	b, err := outDoc.WriteToBytes()
	if err != nil {
		t.Fatalf("WriteToBytes: %v", err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestSAMLBuildSPFailsClosedWithoutIdPCert(t *testing.T) {
	p := api.Provider{
		ProviderID:     "saml-1",
		Kind:           api.KindSAML,
		SAMLSSOURL:     "https://idp.example.test/sso",
		SAMLIdPCertPEM: "",
	}
	if _, err := BuildSP(p, "https://sp.example.test/meta", "https://sp.example.test/acs"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when SAMLIdPCertPEM is missing, got %v", err)
	}
}

func TestSAMLVerifyResponseRejectsUnsignedAndWrongAudienceAndAcceptsSigned(t *testing.T) {
	priv, cert, certPEM := generateTestIdPCert(t)
	spEntity := "https://sp.example.test/api/v1/auth/sso/saml-1/metadata"
	acsURL := "https://sp.example.test/api/v1/auth/sso/saml-1/callback"
	idpIssuer := "https://idp.example.test"
	p := api.Provider{
		ProviderID:     "saml-1",
		Kind:           api.KindSAML,
		SAMLSSOURL:     "https://idp.example.test/sso",
		SAMLEntityID:   idpIssuer,
		SAMLIdPCertPEM: certPEM,
	}
	now := time.Now().UTC()

	// 1) Unsigned SAML response MUST be rejected.
	unsignedXML := buildTestSAMLResponseXML("_assert-unsigned", idpIssuer, spEntity, acsURL, spEntity, "alice@example.test", now)
	unsignedB64 := base64.StdEncoding.EncodeToString([]byte(unsignedXML))
	if _, err := VerifyResponse(p, spEntity, acsURL, unsignedB64); err == nil {
		t.Fatal("expected unsigned SAML assertion to be rejected")
	}

	// 2) Signed SAML response with wrong Audience MUST be rejected.
	wrongAudXML := buildTestSAMLResponseXML("_assert-wrong-aud", idpIssuer, spEntity, acsURL, "https://other-sp.example.test", "alice@example.test", now)
	wrongAudB64 := signSAMLResponse(t, wrongAudXML, priv, cert)
	if _, err := VerifyResponse(p, spEntity, acsURL, wrongAudB64); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for wrong audience, got %v", err)
	}

	// 3) Valid signed SAML response succeeds and exposes AssertionID + NotOnOrAfter.
	validXML := buildTestSAMLResponseXML("_assert-valid-42", idpIssuer, spEntity, acsURL, spEntity, "alice@example.test", now)
	validB64 := signSAMLResponse(t, validXML, priv, cert)
	claims, err := VerifyResponse(p, spEntity, acsURL, validB64)
	if err != nil {
		t.Fatalf("expected valid signed SAML response to succeed, got %v", err)
	}
	if claims.AssertionID != "_assert-valid-42" || claims.Email != "alice@example.test" || claims.NotOnOrAfter.IsZero() {
		t.Fatalf("unexpected SAML claims: %+v", claims)
	}
}

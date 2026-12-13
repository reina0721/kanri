// Package saml implements SAML 2.0 Service Provider metadata generation,
// AuthnRequest redirect URL construction, and ACS assertion verification using gosaml2.
package saml

import (
	"crypto/x509"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	saml2 "github.com/russellhaering/gosaml2"
	dsig "github.com/russellhaering/goxmldsig"
)

type AssertionClaims struct {
	NameID     string
	Email      string
	Name       string
	Groups     []string
	Department string
}

func BuildSP(p api.Provider, spEntityID, acsURL string) (*saml2.SAMLServiceProvider, error) {
	if strings.TrimSpace(p.SAMLSSOURL) == "" {
		return nil, fmt.Errorf("%w: samlSsoUrl is required", api.ErrInvalidInput)
	}
	certStore := dsig.MemoryX509CertificateStore{}
	if pemText := strings.TrimSpace(p.SAMLIdPCertPEM); pemText != "" {
		rest := []byte(pemText)
		for {
			block, next := pem.Decode(rest)
			if block == nil {
				break
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid IdP X.509 certificate: %v", api.ErrInvalidInput, err)
			}
			certStore.Roots = append(certStore.Roots, cert)
			rest = next
		}
	}
	issuer := strings.TrimSpace(p.SAMLEntityID)
	if issuer == "" {
		issuer = spEntityID
	}
	return &saml2.SAMLServiceProvider{
		IdentityProviderSSOURL:      strings.TrimSpace(p.SAMLSSOURL),
		IdentityProviderIssuer:      issuer,
		ServiceProviderIssuer:       spEntityID,
		AssertionConsumerServiceURL: acsURL,
		AudienceURI:                 spEntityID,
		IDPCertificateStore:         &certStore,
		SkipSignatureValidation:     len(certStore.Roots) == 0,
	}, nil
}

func MetadataXML(p api.Provider, spEntityID, acsURL string) ([]byte, error) {
	sp, err := BuildSP(p, spEntityID, acsURL)
	if err != nil {
		// Allow metadata generation even before SSO URL is configured.
		sp = &saml2.SAMLServiceProvider{
			ServiceProviderIssuer:       spEntityID,
			AssertionConsumerServiceURL: acsURL,
			AudienceURI:                 spEntityID,
		}
	}
	md, err := sp.Metadata()
	if err != nil {
		return nil, err
	}
	raw, err := xml.MarshalIndent(md, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), raw...), nil
}

func BuildAuthURL(p api.Provider, spEntityID, acsURL, relayState string) (string, error) {
	sp, err := BuildSP(p, spEntityID, acsURL)
	if err != nil {
		return "", err
	}
	return sp.BuildAuthURL(relayState)
}

func VerifyResponse(p api.Provider, spEntityID, acsURL, encodedResponse string) (AssertionClaims, error) {
	sp, err := BuildSP(p, spEntityID, acsURL)
	if err != nil {
		return AssertionClaims{}, err
	}
	info, err := sp.RetrieveAssertionInfo(encodedResponse)
	if err != nil {
		return AssertionClaims{}, fmt.Errorf("%w: saml assertion verification failed: %v", api.ErrUnauthorized, err)
	}
	if info.WarningInfo != nil && info.WarningInfo.InvalidTime {
		return AssertionClaims{}, fmt.Errorf("%w: saml assertion expired or not yet valid", api.ErrUnauthorized)
	}
	emailKey := strings.TrimSpace(p.EmailClaim)
	if emailKey == "" {
		emailKey = "email"
	}
	nameKey := strings.TrimSpace(p.NameClaim)
	if nameKey == "" {
		nameKey = "displayName"
	}
	groupsKey := strings.TrimSpace(p.GroupsClaim)
	if groupsKey == "" {
		groupsKey = "groups"
	}
	deptKey := strings.TrimSpace(p.DepartmentClaim)
	if deptKey == "" {
		deptKey = "department"
	}

	email := firstAttr(info, emailKey, "email", "mail", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress")
	if email == "" && strings.Contains(info.NameID, "@") {
		email = info.NameID
	}
	name := firstAttr(info, nameKey, "displayName", "name", "cn", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name")
	groups := allAttrs(info, groupsKey, "groups", "memberOf", "http://schemas.microsoft.com/ws/2008/06/identity/claims/groups")
	dept := firstAttr(info, deptKey, "department")

	return AssertionClaims{
		NameID:     info.NameID,
		Email:      strings.ToLower(strings.TrimSpace(email)),
		Name:       strings.TrimSpace(name),
		Groups:     groups,
		Department: strings.TrimSpace(dept),
	}, nil
}

func firstAttr(info *saml2.AssertionInfo, keys ...string) string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		if v := strings.TrimSpace(info.Values.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

func allAttrs(info *saml2.AssertionInfo, keys ...string) []string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		if attr, ok := info.Values[k]; ok && len(attr.Values) > 0 {
			out := make([]string, 0, len(attr.Values))
			for _, v := range attr.Values {
				if s := strings.TrimSpace(v.Value); s != "" {
					out = append(out, s)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

// Package service wraps github.com/go-webauthn/webauthn to implement FIDO2 / WebAuthn
// Passkey registration, discoverable & email-scoped login, and DLP Step-Up authentication.
package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/config"
)

type WebAuthnUser struct {
	AccountID   string
	Email       string
	DisplayName string
	Creds       []api.Credential
}

func (u WebAuthnUser) WebAuthnID() []byte          { return []byte(u.AccountID) }
func (u WebAuthnUser) WebAuthnName() string        { return u.Email }
func (u WebAuthnUser) WebAuthnDisplayName() string {
	if strings.TrimSpace(u.DisplayName) != "" {
		return u.DisplayName
	}
	return u.Email
}
func (u WebAuthnUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(u.Creds))
	for _, c := range u.Creds {
		transports := make([]protocol.AuthenticatorTransport, 0, len(c.Transports))
		for _, t := range c.Transports {
			transports = append(transports, protocol.AuthenticatorTransport(t))
		}
		out = append(out, webauthn.Credential{
			ID:              c.RawID,
			PublicKey:       c.PublicKey,
			AttestationType: c.AttestationType,
			Transport:       transports,
			Flags: webauthn.CredentialFlags{
				BackupEligible: c.BackupEligible,
				BackupState:    c.BackupState,
			},
			Authenticator: webauthn.Authenticator{
				AAGUID:    c.AAGUID,
				SignCount: c.SignCount,
			},
		})
	}
	return out
}

// BuildWebAuthn constructs a WebAuthn relying-party verifier using explicitly configured
// RP settings or a server-trusted origin (site.branding.publicBaseUrl or verified request host).
// It NEVER trusts client-supplied Origin headers as allowed RPOrigins.
func BuildWebAuthn(cfg cfgpkg.Settings, trustedOrigin, reqHost, reqScheme string) (*webauthn.WebAuthn, error) {
	var parsedOrigin *url.URL
	if raw := strings.TrimRight(strings.TrimSpace(trustedOrigin), "/"); raw != "" {
		if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			parsedOrigin = u
		}
	}

	rpID := strings.TrimSpace(cfg.RPID)
	if rpID == "" && parsedOrigin != nil {
		rpID = parsedOrigin.Hostname()
	}
	if rpID == "" && strings.TrimSpace(reqHost) != "" {
		if h, _, err := net.SplitHostPort(strings.TrimSpace(reqHost)); err == nil {
			rpID = h
		} else {
			rpID = strings.TrimSpace(reqHost)
		}
	}
	if rpID == "" {
		rpID = "localhost"
	}

	origins := append([]string(nil), cfg.RPOrigins...)
	if len(origins) == 0 {
		if parsedOrigin != nil {
			origins = append(origins, parsedOrigin.Scheme+"://"+parsedOrigin.Host)
		} else if host := strings.TrimSpace(reqHost); host != "" {
			scheme := strings.ToLower(strings.TrimSpace(reqScheme))
			if scheme != "http" && scheme != "https" {
				scheme = "https"
			}
			origins = append(origins, scheme+"://"+host)
		}
	}
	if len(origins) == 0 {
		origins = []string{"http://localhost:5173"}
	}
	uv := protocol.VerificationPreferred
	switch cfg.UserVerification {
	case "required":
		uv = protocol.VerificationRequired
	case "discouraged":
		uv = protocol.VerificationDiscouraged
	}
	return webauthn.New(&webauthn.Config{
		RPDisplayName: cfg.RPDisplayName,
		RPID:          rpID,
		RPOrigins:     origins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementPreferred,
			UserVerification: uv,
		},
	})
}

func BeginRegistration(wa *webauthn.WebAuthn, user WebAuthnUser) (*protocol.CredentialCreation, []byte, error) {
	exclude := make([]protocol.CredentialDescriptor, 0, len(user.Creds))
	for _, c := range user.Creds {
		exclude = append(exclude, protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: c.RawID,
		})
	}
	opts, sessionData, err := wa.BeginRegistration(user, webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, nil, err
	}
	rawSession, err := json.Marshal(sessionData)
	if err != nil {
		return nil, nil, err
	}
	return opts, rawSession, nil
}

func FinishRegistration(wa *webauthn.WebAuthn, user WebAuthnUser, rawSession []byte, rawCredentialJSON []byte, name string, nowMs int64) (api.Credential, error) {
	var sessionData webauthn.SessionData
	if err := json.Unmarshal(rawSession, &sessionData); err != nil {
		return api.Credential{}, fmt.Errorf("%w: invalid session data", api.ErrChallengeInvalid)
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(rawCredentialJSON))
	if err != nil {
		return api.Credential{}, fmt.Errorf("%w: %v", api.ErrVerifyFailed, err)
	}
	cred, err := wa.CreateCredential(user, sessionData, parsed)
	if err != nil {
		return api.Credential{}, fmt.Errorf("%w: %v", api.ErrVerifyFailed, err)
	}
	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}
	if strings.TrimSpace(name) == "" {
		name = "Passkey"
	}
	return api.Credential{
		CredentialID:    base64.RawURLEncoding.EncodeToString(cred.ID),
		RawID:           cred.ID,
		AccountID:       user.AccountID,
		Name:            strings.TrimSpace(name),
		PublicKey:       cred.PublicKey,
		AttestationType: cred.AttestationType,
		AAGUID:          cred.Authenticator.AAGUID,
		SignCount:       cred.Authenticator.SignCount,
		Transports:      transports,
		BackupEligible:  cred.Flags.BackupEligible,
		BackupState:     cred.Flags.BackupState,
		CreatedAt:       nowMs,
	}, nil
}

func BeginLogin(wa *webauthn.WebAuthn, user *WebAuthnUser) (*protocol.CredentialAssertion, []byte, error) {
	var opts *protocol.CredentialAssertion
	var sessionData *webauthn.SessionData
	var err error
	if user != nil && len(user.Creds) > 0 {
		opts, sessionData, err = wa.BeginLogin(*user)
	} else {
		opts, sessionData, err = wa.BeginDiscoverableLogin()
	}
	if err != nil {
		return nil, nil, err
	}
	rawSession, err := json.Marshal(sessionData)
	if err != nil {
		return nil, nil, err
	}
	return opts, rawSession, nil
}

func FinishLogin(
	wa *webauthn.WebAuthn,
	rawSession []byte,
	rawAssertionJSON []byte,
	user *WebAuthnUser,
	discoverHandler webauthn.DiscoverableUserHandler,
) (accountID string, credID string, signCount uint32, err error) {
	var sessionData webauthn.SessionData
	if err := json.Unmarshal(rawSession, &sessionData); err != nil {
		return "", "", 0, fmt.Errorf("%w: invalid session data", api.ErrChallengeInvalid)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(rawAssertionJSON))
	if err != nil {
		return "", "", 0, fmt.Errorf("%w: %v", api.ErrVerifyFailed, err)
	}
	var cred *webauthn.Credential
	if user != nil && len(sessionData.UserID) > 0 {
		cred, err = wa.ValidateLogin(*user, sessionData, parsed)
		if err != nil {
			return "", "", 0, fmt.Errorf("%w: %v", api.ErrVerifyFailed, err)
		}
		accountID = user.AccountID
	} else {
		var u webauthn.User
		u, cred, err = wa.ValidatePasskeyLogin(discoverHandler, sessionData, parsed)
		if err != nil {
			return "", "", 0, fmt.Errorf("%w: %v", api.ErrVerifyFailed, err)
		}
		accountID = string(u.WebAuthnID())
	}
	if cred.Authenticator.CloneWarning {
		return "", "", 0, fmt.Errorf("%w: authenticator clone detected", api.ErrVerifyFailed)
	}
	return accountID, base64.RawURLEncoding.EncodeToString(cred.ID), cred.Authenticator.SignCount, nil
}

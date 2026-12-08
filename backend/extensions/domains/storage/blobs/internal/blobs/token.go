package blobs

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

type TokenSigner struct {
	secret  []byte
	baseURL string
}

func NewTokenSigner(secret string, baseURL string, random io.Reader) (*TokenSigner, error) {
	key := []byte(strings.TrimSpace(secret))
	if len(key) < 16 {
		buf := make([]byte, 32)
		r := random
		if r == nil {
			r = rand.Reader
		}
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		key = buf
	}
	return &TokenSigner{
		secret:  key,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
	}, nil
}

type wireClaims struct {
	A  string   `json:"a"`            // action: preview | download
	H  string   `json:"h"`            // sha256
	F  string   `json:"f,omitempty"`  // filename
	M  string   `json:"m,omitempty"`  // mimeType
	U  string   `json:"u,omitempty"`  // accountId
	W  string   `json:"w,omitempty"`  // watermarkText
	C  []string `json:"c,omitempty"`  // allowed download CIDRs
	Ex int64    `json:"ex"`           // expiresAt unix millis
}

func (s *TokenSigner) BaseURL() string {
	return s.baseURL
}

func (s *TokenSigner) Sign(action string, in api.StreamGrantInput, now time.Time) (api.PresignedGrant, error) {
	return s.SignWithOptions(action, in, nil, s.baseURL, now)
}

func (s *TokenSigner) SignWithOptions(action string, in api.StreamGrantInput, allowedCIDRs []string, baseURL string, now time.Time) (api.PresignedGrant, error) {
	ttl := in.TTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if ttl > 30*time.Minute {
		ttl = 30 * time.Minute
	}
	exp := now.Add(ttl).UTC().UnixMilli()
	payload, err := json.Marshal(wireClaims{
		A:  action,
		H:  in.SHA256,
		F:  in.Filename,
		M:  in.MIMEType,
		U:  in.AccountID,
		W:  in.WatermarkText,
		C:  allowedCIDRs,
		Ex: exp,
	})
	if err != nil {
		return api.PresignedGrant{}, err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	tok := encoded + "." + sig
	pathPrefix := "/api/v1/storage/download/"
	if action == api.StreamActionPreview {
		pathPrefix = "/api/v1/storage/preview/"
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = s.baseURL
	}
	return api.PresignedGrant{
		URL:       base + pathPrefix + tok,
		Method:    "GET",
		Token:     tok,
		ExpiresAt: exp,
	}, nil
}

func (s *TokenSigner) Verify(token string, expectedAction string, now time.Time) (api.StreamClaims, error) {
	claims, _, err := s.VerifyWithCIDRs(token, expectedAction, now)
	return claims, err
}

func (s *TokenSigner) VerifyWithCIDRs(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(parts[0]))
	wantSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(wantSig, gotSig) {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	var c wireClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	if c.A != expectedAction || c.Ex <= now.UTC().UnixMilli() {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	normHash, ok := NormalizeSHA256(c.H)
	if !ok {
		return api.StreamClaims{}, nil, api.ErrInvalidToken
	}
	return api.StreamClaims{
		Action:        c.A,
		SHA256:        normHash,
		Filename:      c.F,
		MIMEType:      c.M,
		AccountID:     c.U,
		WatermarkText: c.W,
		ExpiresAt:     c.Ex,
	}, c.C, nil
}

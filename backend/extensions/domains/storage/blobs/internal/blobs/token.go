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
	secret []byte
}

func NewTokenSigner(secret string, random io.Reader) (*TokenSigner, error) {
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
	return &TokenSigner{secret: key}, nil
}

type wireClaims struct {
	A                 string   `json:"a"`           // action: preview | download
	H                 string   `json:"h"`           // sha256
	F                 string   `json:"f,omitempty"` // filename
	M                 string   `json:"m,omitempty"` // mimeType
	U                 string   `json:"u,omitempty"` // accountId
	W                 string   `json:"w,omitempty"` // watermarkText
	C                 []string `json:"c,omitempty"` // allowed download CIDRs
	Ex                int64    `json:"ex"`          // expiresAt unix millis
	ShareID           string   `json:"share,omitempty"`
	ViewID            string   `json:"view,omitempty"`
	NodeID            string   `json:"node,omitempty"`
	VersionNo         int64    `json:"version,omitempty"`
	RequireConversion bool     `json:"convert,omitempty"`
	ShareRevision     int64    `json:"rev,omitempty"`
}

func (s *TokenSigner) Sign(action string, in api.StreamGrantInput, allowedCIDRs []string, now time.Time) (api.PresignedGrant, error) {
	return s.sign(wireClaims{A: action, H: in.SHA256, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, C: allowedCIDRs}, "", in.TTL, now)
}

const ShareTokenPrefix = "share1."

func (s *TokenSigner) SignShare(in api.ShareStreamInput, now time.Time) (api.PresignedGrant, error) {
	hash, ok := NormalizeSHA256(in.SHA256)
	if !ok || (in.Action != api.StreamActionPreview && in.Action != api.StreamActionDownload) || in.ShareID == "" || in.ViewID == "" || in.NodeID == "" || in.VersionNo <= 0 || in.ShareRevision < 0 {
		return api.PresignedGrant{}, api.ErrInvalidToken
	}
	return s.sign(wireClaims{
		A: in.Action, H: hash, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText,
		ShareID: in.ShareID, ViewID: in.ViewID, NodeID: in.NodeID, VersionNo: in.VersionNo, RequireConversion: in.RequireConversion, ShareRevision: in.ShareRevision,
	}, ShareTokenPrefix, in.TTL, now)
}

func (s *TokenSigner) sign(claims wireClaims, prefix string, ttl time.Duration, now time.Time) (api.PresignedGrant, error) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if ttl > 30*time.Minute {
		ttl = 30 * time.Minute
	}
	claims.Ex = now.Add(ttl).UTC().UnixMilli()
	payload, err := json.Marshal(claims)
	if err != nil {
		return api.PresignedGrant{}, err
	}
	encoded := prefix + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	tok := encoded + "." + sig
	pathPrefix := "/api/v1/storage/download/"
	if claims.A == api.StreamActionPreview {
		pathPrefix = "/api/v1/storage/preview/"
	}
	return api.PresignedGrant{
		URL:       pathPrefix + tok,
		Method:    "GET",
		Token:     tok,
		ExpiresAt: claims.Ex,
	}, nil
}

func (s *TokenSigner) Verify(token string, expectedAction string, now time.Time) (api.StreamClaims, error) {
	claims, _, err := s.VerifyWithCIDRs(token, expectedAction, now)
	return claims, err
}

func (s *TokenSigner) VerifyWithCIDRs(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, error) {
	c, cidrs, err := s.verify(token, "", expectedAction, now)
	return c.StreamClaims, cidrs, err
}

func (s *TokenSigner) VerifyShare(token, expectedAction string, now time.Time) (api.ShareStreamClaims, error) {
	c, _, err := s.verify(token, ShareTokenPrefix, expectedAction, now)
	if err != nil || c.ShareID == "" || c.ViewID == "" || c.NodeID == "" || c.VersionNo <= 0 || c.ShareRevision < 0 {
		return api.ShareStreamClaims{}, api.ErrInvalidToken
	}
	return c, nil
}

func (s *TokenSigner) verify(token, prefix, expectedAction string, now time.Time) (api.ShareStreamClaims, []string, error) {
	body, ok := strings.CutPrefix(token, prefix)
	if !ok {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	parts := strings.Split(body, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(prefix + parts[0]))
	wantSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(wantSig, gotSig) {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	var c wireClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	if c.A != expectedAction || c.Ex <= now.UTC().UnixMilli() {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	normHash, ok := NormalizeSHA256(c.H)
	if !ok {
		return api.ShareStreamClaims{}, nil, api.ErrInvalidToken
	}
	claims := api.StreamClaims{
		Action:        c.A,
		SHA256:        normHash,
		Filename:      c.F,
		MIMEType:      c.M,
		AccountID:     c.U,
		WatermarkText: c.W,
		ExpiresAt:     c.Ex,
	}
	return api.ShareStreamClaims{
		StreamClaims: claims,
		ShareID:      c.ShareID, ViewID: c.ViewID, NodeID: c.NodeID,
		VersionNo: c.VersionNo, RequireConversion: c.RequireConversion, ShareRevision: c.ShareRevision,
	}, c.C, nil
}

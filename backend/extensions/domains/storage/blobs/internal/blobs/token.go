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

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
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

// DeriveKey returns a domain-separated 32-byte HMAC key derived from the signer secret
// so sibling modules (e.g. spaces ZIP archive tokens) remain valid across replicas and restarts.
func (t *TokenSigner) DeriveKey(purpose string) []byte {
	if t == nil || len(t.secret) == 0 {
		return nil
	}
	mac := hmac.New(sha256.New, t.secret)
	_, _ = mac.Write([]byte("kanri-subkey:" + purpose)) // hash.Hash.Write never fails.
	return mac.Sum(nil)
}

type wireClaims struct {
	A                 string   `json:"a"`           // action: preview | download
	H                 string   `json:"h"`           // sha256
	F                 string   `json:"f,omitempty"` // filename
	M                 string   `json:"m,omitempty"` // mimeType
	U                 string   `json:"u,omitempty"` // accountId
	W                 string   `json:"w,omitempty"` // watermarkText
	S                 string   `json:"s,omitempty"` // preferred storeId hint (0-RTT)
	C                 []string `json:"c,omitempty"` // allowed download CIDRs
	Ex                int64    `json:"ex"`          // expiresAt unix millis
	ShareID           string   `json:"share,omitempty"`
	ViewID            string   `json:"view,omitempty"`
	NodeID            string   `json:"node,omitempty"`
	VersionNo         int64    `json:"version,omitempty"`
	RequireConversion    bool     `json:"convert,omitempty"`
	ExportPDF            bool     `json:"exportPdf,omitempty"`
	RawSource            bool     `json:"raw,omitempty"`
	AllowClientWatermark bool     `json:"twm,omitempty"`
	ShareRevision        int64    `json:"rev,omitempty"`
}

func (s *TokenSigner) Sign(action string, in api.StreamGrantInput, allowedCIDRs []string, now time.Time) (api.PresignedGrant, error) {
	return s.SignWithStoreHint(action, in, "", allowedCIDRs, now)
}

func (s *TokenSigner) SignWithStoreHint(action string, in api.StreamGrantInput, storeID string, allowedCIDRs []string, now time.Time) (api.PresignedGrant, error) {
	return s.sign(wireClaims{A: action, H: in.SHA256, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, S: strings.TrimSpace(storeID), C: allowedCIDRs}, "", in.TTL, now)
}

func (s *TokenSigner) SignRawPreviewWithStoreHint(in api.StreamGrantInput, storeID string, now time.Time) (api.PresignedGrant, error) {
	return s.sign(wireClaims{A: api.StreamActionPreview, H: in.SHA256, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, S: strings.TrimSpace(storeID), RawSource: true, AllowClientWatermark: true}, "", in.TTL, now)
}

func (s *TokenSigner) SignTieredPreviewWithStoreHint(in api.StreamGrantInput, storeID string, now time.Time) (api.PresignedGrant, error) {
	return s.sign(wireClaims{A: api.StreamActionPreview, H: in.SHA256, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, S: strings.TrimSpace(storeID), AllowClientWatermark: true}, "", in.TTL, now)
}

func (s *TokenSigner) SignPDFExportWithStoreHint(in api.StreamGrantInput, storeID string, allowedCIDRs []string, now time.Time) (api.PresignedGrant, error) {
	return s.sign(wireClaims{A: api.StreamActionDownload, H: in.SHA256, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, S: strings.TrimSpace(storeID), C: allowedCIDRs, ExportPDF: true}, "", in.TTL, now)
}

const (
	ShareTokenPrefix = "share1."
	RelayTokenPrefix = "relay1."
)

type relayWireClaims struct {
	A  string `json:"a"`            // relay_put | relay_part
	U  string `json:"u"`            // uploadId
	S  string `json:"s,omitempty"`  // pinned storeId
	K  string `json:"k"`            // staging object key
	PU string `json:"pu,omitempty"` // provider multipart uploadId
	PN int32  `json:"pn,omitempty"` // partNumber (1..10000)
	CT string `json:"ct,omitempty"` // contentType
	MB int64  `json:"mb"`           // max allowed bytes
	Ex int64  `json:"ex"`           // expiresAt unix millis
}

func (s *TokenSigner) SignRelayUpload(in api.RelayUploadClaims, ttl time.Duration, now time.Time) (api.PresignedGrant, error) {
	if s == nil || len(s.secret) == 0 {
		return api.PresignedGrant{}, api.ErrUnavailable
	}
	if !objectstore.ValidObjectKey(in.Key) || strings.TrimSpace(in.UploadID) == "" || in.MaxBytes <= 0 {
		return api.PresignedGrant{}, api.ErrInvalidInput
	}
	switch in.Action {
	case api.RelayActionPut:
	case api.RelayActionPart:
		if strings.TrimSpace(in.ProviderUploadID) == "" || in.PartNumber < 1 || in.PartNumber > 10000 {
			return api.PresignedGrant{}, api.ErrInvalidInput
		}
	default:
		return api.PresignedGrant{}, api.ErrInvalidInput
	}
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if ttl > 2*time.Hour {
		ttl = 2 * time.Hour
	}
	expiresAt := now.Add(ttl).UTC().UnixMilli()
	wire := relayWireClaims{
		A:  in.Action,
		U:  strings.TrimSpace(in.UploadID),
		S:  strings.TrimSpace(in.StoreID),
		K:  in.Key,
		PU: strings.TrimSpace(in.ProviderUploadID),
		PN: in.PartNumber,
		CT: strings.TrimSpace(in.ContentType),
		MB: in.MaxBytes,
		Ex: expiresAt,
	}
	payload, err := json.Marshal(wire)
	if err != nil {
		return api.PresignedGrant{}, err
	}
	encoded := RelayTokenPrefix + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	tok := encoded + "." + sig
	headers := map[string]string{}
	if in.Action == api.RelayActionPut && wire.CT != "" {
		headers["Content-Type"] = wire.CT
	}
	return api.PresignedGrant{
		URL:       "/api/v1/storage/direct/" + tok,
		Method:    "PUT",
		Headers:   headers,
		Token:     tok,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *TokenSigner) VerifyRelayUpload(token string, now time.Time) (api.RelayUploadClaims, error) {
	if s == nil || len(s.secret) == 0 {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	body, ok := strings.CutPrefix(token, RelayTokenPrefix)
	if !ok {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	parts := strings.Split(body, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(RelayTokenPrefix + parts[0]))
	wantSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(wantSig, gotSig) {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	var c relayWireClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	if c.Ex <= now.UTC().UnixMilli() || !objectstore.ValidObjectKey(c.K) || strings.TrimSpace(c.U) == "" || c.MB <= 0 {
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	switch c.A {
	case api.RelayActionPut:
	case api.RelayActionPart:
		if strings.TrimSpace(c.PU) == "" || c.PN < 1 || c.PN > 10000 {
			return api.RelayUploadClaims{}, api.ErrInvalidToken
		}
	default:
		return api.RelayUploadClaims{}, api.ErrInvalidToken
	}
	return api.RelayUploadClaims{
		Action:           c.A,
		UploadID:         strings.TrimSpace(c.U),
		StoreID:          strings.TrimSpace(c.S),
		Key:              c.K,
		ProviderUploadID: strings.TrimSpace(c.PU),
		PartNumber:       c.PN,
		ContentType:      strings.TrimSpace(c.CT),
		MaxBytes:         c.MB,
		ExpiresAt:        c.Ex,
	}, nil
}

func (s *TokenSigner) SignShare(in api.ShareStreamInput, now time.Time) (api.PresignedGrant, error) {
	return s.SignShareWithStoreHint(in, "", now)
}

func (s *TokenSigner) SignShareWithStoreHint(in api.ShareStreamInput, storeID string, now time.Time) (api.PresignedGrant, error) {
	hash, ok := NormalizeSHA256(in.SHA256)
	if !ok || (in.Action != api.StreamActionPreview && in.Action != api.StreamActionDownload) || in.ShareID == "" || in.ViewID == "" || in.NodeID == "" || in.VersionNo <= 0 || in.ShareRevision < 0 {
		return api.PresignedGrant{}, api.ErrInvalidToken
	}
	return s.sign(wireClaims{
		A: in.Action, H: hash, F: in.Filename, M: in.MIMEType, U: in.AccountID, W: in.WatermarkText, S: strings.TrimSpace(storeID),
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
	claims, _, _, err := s.VerifyWithHint(token, expectedAction, now)
	return claims, err
}

func (s *TokenSigner) VerifyWithCIDRs(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, error) {
	c, meta, err := s.verify(token, "", expectedAction, now)
	return c.StreamClaims, meta.AllowedCIDRs, err
}

func (s *TokenSigner) VerifyWithHint(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, string, error) {
	c, meta, err := s.verify(token, "", expectedAction, now)
	return c.StreamClaims, meta.AllowedCIDRs, meta.StoreID, err
}

func (s *TokenSigner) VerifyWithExport(token string, expectedAction string, now time.Time) (api.StreamClaims, []string, string, bool, error) {
	c, meta, err := s.verify(token, "", expectedAction, now)
	return c.StreamClaims, meta.AllowedCIDRs, meta.StoreID, meta.ExportPDF, err
}

func (s *TokenSigner) VerifyMeta(token string, expectedAction string, now time.Time) (api.StreamClaims, api.StreamTokenMeta, error) {
	c, meta, err := s.verify(token, "", expectedAction, now)
	return c.StreamClaims, meta, err
}

func (s *TokenSigner) VerifyShare(token, expectedAction string, now time.Time) (api.ShareStreamClaims, error) {
	c, _, err := s.VerifyShareWithHint(token, expectedAction, now)
	return c, err
}

func (s *TokenSigner) VerifyShareWithHint(token, expectedAction string, now time.Time) (api.ShareStreamClaims, string, error) {
	c, meta, err := s.verify(token, ShareTokenPrefix, expectedAction, now)
	if err != nil || c.ShareID == "" || c.ViewID == "" || c.NodeID == "" || c.VersionNo <= 0 || c.ShareRevision < 0 {
		return api.ShareStreamClaims{}, "", api.ErrInvalidToken
	}
	return c, meta.StoreID, nil
}

func (s *TokenSigner) verify(token, prefix, expectedAction string, now time.Time) (api.ShareStreamClaims, api.StreamTokenMeta, error) {
	body, ok := strings.CutPrefix(token, prefix)
	if !ok {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	parts := strings.Split(body, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(prefix + parts[0]))
	wantSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(wantSig, gotSig) {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	var c wireClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	if c.A != expectedAction || c.Ex <= now.UTC().UnixMilli() {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
	}
	normHash, ok := NormalizeSHA256(c.H)
	if !ok {
		return api.ShareStreamClaims{}, api.StreamTokenMeta{}, api.ErrInvalidToken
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
	meta := api.StreamTokenMeta{
		AllowedCIDRs:         c.C,
		StoreID:              strings.TrimSpace(c.S),
		ExportPDF:            c.ExportPDF,
		RawSource:            c.RawSource,
		AllowClientWatermark: c.AllowClientWatermark,
	}
	return api.ShareStreamClaims{
		StreamClaims: claims,
		ShareID:      c.ShareID, ViewID: c.ViewID, NodeID: c.NodeID,
		VersionNo: c.VersionNo, RequireConversion: c.RequireConversion, ShareRevision: c.ShareRevision,
	}, meta, nil
}

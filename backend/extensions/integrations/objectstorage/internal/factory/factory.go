package factory

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/localdriver"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/s3driver"
)

type LocalTokenClaims = localdriver.LocalTokenClaims

type LocalTokenHandler interface {
	VerifyToken(token string, now time.Time) (LocalTokenClaims, error)
	VerifyAndWriteUpload(ctx context.Context, token string, r io.Reader, size int64) (etag string, written int64, err error)
	VerifyDownload(token string) (key, contentType, disposition string, err error)
	PutMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader) (etag string, err error)
}

type Bundle struct {
	Store       objectstore.Store
	LocalTokens LocalTokenHandler
	openFn      func(context.Context) error
	closeFn     func() error
}

func (b *Bundle) Open(ctx context.Context) error {
	if b.openFn == nil {
		return nil
	}
	return b.openFn(ctx)
}

func (b *Bundle) Close() error {
	if b.closeFn == nil {
		return nil
	}
	return b.closeFn()
}

func Build(cfg config.Settings, borrowedHTTP *http.Client, gate dependency.Gate, clk clock.Source, rnd io.Reader) *Bundle {
	if cfg.Driver == config.DriverS3 {
		st := s3driver.New(s3driver.Options{
			Endpoint:        cfg.Endpoint,
			PublicBaseURL:   cfg.PublicBaseURL,
			Bucket:          cfg.Bucket,
			Region:          cfg.Region,
			AccessKeyID:     cfg.AccessKeyID,
			SecretAccessKey: cfg.SecretAccessKey,
			PathStyle:       cfg.PathStyle,
			HTTPClient:      borrowedHTTP,
			Gate:            gate,
			Clock:           clk,
		})
		return &Bundle{
			Store:       st,
			LocalTokens: disabledLocalTokens{},
			openFn:      st.Open,
			closeFn:     st.Close,
		}
	}

	st := localdriver.New(localdriver.Options{
		RootDir:       cfg.LocalRoot,
		SigningSecret: cfg.SigningSecret,
		Clock:         clk,
		Random:        rnd,
	})
	return &Bundle{
		Store:       st,
		LocalTokens: st,
		openFn:      st.Open,
		closeFn:     st.Close,
	}
}

type disabledLocalTokens struct{}

func (disabledLocalTokens) VerifyToken(string, time.Time) (LocalTokenClaims, error) {
	return LocalTokenClaims{}, objectstore.ErrUnavailable
}

func (disabledLocalTokens) VerifyAndWriteUpload(context.Context, string, io.Reader, int64) (string, int64, error) {
	return "", 0, objectstore.ErrUnavailable
}

func (disabledLocalTokens) VerifyDownload(string) (string, string, string, error) {
	return "", "", "", objectstore.ErrUnavailable
}

func (disabledLocalTokens) PutMultipartPart(context.Context, string, string, int32, io.Reader) (string, error) {
	return "", objectstore.ErrUnavailable
}

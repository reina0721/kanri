// Package imagefixture grants three kinds of upload URL over an independent test protocol.
package imagefixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Planned interface {
	CheckImage(context.Context) error
	SignImage(context.Context, string, time.Time) (string, error)
}
type Inputs struct {
	Endpoint string
	Client   *http.Client
}

func Load(ctx context.Context, s config.Section) (string, error) {
	endpoint, _ := s.Lookup("IMAGE_FIXTURE_ENDPOINT")
	return endpoint, ctx.Err()
}
func Bind(in Inputs) (planned Planned, err error) {
	return in, nil
}

func (s Inputs) sign(ctx context.Context, name string) (string, string, error) {
	body, err := json.Marshal(struct{ Name string }{name})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint+"/grant-image", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", errors.New("image signing unavailable")
	}
	var grant struct{ URL, Filename string }
	err = json.NewDecoder(resp.Body).Decode(&grant)
	return grant.URL, grant.Filename, err
}

func (s Inputs) CheckImage(ctx context.Context) error { return ctx.Err() }
func (s Inputs) SignImage(ctx context.Context, name string, _ time.Time) (string, error) {
	url, received, err := s.sign(ctx, name)
	if err == nil && received != name {
		return "", errors.New("unexpected provider name")
	}
	return url, err
}

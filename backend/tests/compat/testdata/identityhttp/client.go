// Package identityhttp makes real requests to the generated product using a disposable database.
package identityhttp

import (
	"context"
	"encoding/json"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"io"
	"net/http"
	"strings"
	"testing"
)

type Response struct {
	Code    int
	Body    []byte
	Cookies []*http.Cookie
}
type Client struct {
	t      *testing.T
	ctx    context.Context
	server *fixtures.Server
}

func Start(t *testing.T, ctx context.Context, db *mongo.Database) *Client {
	return &Client{t, ctx, fixtures.Start(t, "dev", db)}
}
func (c *Client) Send(method, path, body, credentials string) (Response, error) {
	req, err := http.NewRequestWithContext(c.ctx, method, c.server.URL+path, strings.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", credentials)
	res, err := c.server.Client().Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return Response{Code: res.StatusCode, Body: data, Cookies: res.Cookies()}, err
}
func (c *Client) Call(method, path, body, credentials string) (map[string]any, []*http.Cookie) {
	c.t.Helper()
	wire, err := c.Send(method, path, body, credentials)
	if err != nil || wire.Code != http.StatusOK {
		c.t.Fatalf("%s returned HTTP %d: %v", path, wire.Code, err)
	}
	var reply map[string]any
	if err := json.Unmarshal(wire.Body, &reply); err != nil {
		c.t.Fatal(err)
	}
	return reply, wire.Cookies
}

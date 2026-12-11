package sender

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
)

type stubSafeHTTP struct {
	client *http.Client
}

func (s stubSafeHTTP) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return s.client.Do(req)
}

func TestMobileGatewayReturnsRetryableErrorOn503AndExpiredOn410(t *testing.T) {
	status := http.StatusServiceUnavailable
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	defer srv.Close()

	s := New(push.RuntimeSettings{MobileGatewayURL: srv.URL}, stubSafeHTTP{client: srv.Client()}, nil)
	msg := push.Message{
		Subscription: push.DeviceSubscription{Channel: push.ChannelMobile, Platform: "ios", Endpoint: "tok-1"},
		Title:        "Hi",
		Body:         "Test",
		URL:          "https://kb.example.com/s/s1/node/n1",
	}

	res, err := s.Send(context.Background(), msg)
	if !errors.Is(err, push.ErrRetryable) || res.Delivered {
		t.Fatalf("expected ErrRetryable on 503, got res=%+v err=%v", res, err)
	}

	status = http.StatusGone
	res, err = s.Send(context.Background(), msg)
	if err != nil || !res.Expired || res.Delivered {
		t.Fatalf("expected Expired=true and nil err on 410, got res=%+v err=%v", res, err)
	}
}

func TestAPNsDeliveryAndExpiration(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	p8PEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))

	respStatus := http.StatusOK
	respBody := `{}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apns-topic") != "com.kanri.app" {
			t.Errorf("missing apns-topic header: %q", r.Header.Get("apns-topic"))
		}
		if r.Header.Get("authorization") == "" {
			t.Errorf("missing bearer JWT authorization header")
		}
		w.WriteHeader(respStatus)
		_, _ = io.WriteString(w, respBody)
	}))
	defer srv.Close()

	s := New(push.RuntimeSettings{
		APNsKeyID:     "KEY1234567",
		APNsTeamID:    "TEAM123456",
		APNsBundleID:  "com.kanri.app",
		APNsAuthKeyP8: p8PEM,
	}, stubSafeHTTP{client: srv.Client()}, nil)
	s.apnsHost = srv.URL

	msg := push.Message{
		Subscription: push.DeviceSubscription{Channel: push.ChannelAPNs, Platform: "ios", Endpoint: "deadbeef"},
		Title:        "Comment mention",
		Body:         "@alice mentioned you",
		URL:          "https://kb.example.com/s/s1/node/n1",
	}

	res, err := s.Send(context.Background(), msg)
	if err != nil || !res.Delivered {
		t.Fatalf("expected APNs delivered, got res=%+v err=%v", res, err)
	}

	respStatus = http.StatusGone
	respBody = `{"reason":"Unregistered"}`
	res, err = s.Send(context.Background(), msg)
	if err != nil || !res.Expired {
		t.Fatalf("expected APNs Expired=true on 410, got res=%+v err=%v", res, err)
	}
}

func TestSendIMAllFiveProviders(t *testing.T) {
	providers := []string{
		push.IMProviderFeishu,
		push.IMProviderDingTalk,
		push.IMProviderWeCom,
		push.IMProviderSlack,
		push.IMProviderTeams,
	}
	for _, p := range providers {
		t.Run(p, func(t *testing.T) {
			var captured map[string]any
			var capturedQuery string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capturedQuery = r.URL.RawQuery
				body, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(body, &captured)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"code":0,"errcode":0,"ok":true}`)
			}))
			defer srv.Close()

			s := New(push.RuntimeSettings{}, stubSafeHTTP{client: srv.Client()}, nil)
			res, err := s.SendIM(context.Background(), push.IMTarget{
				Provider:   p,
				WebhookURL: srv.URL,
				Secret:     "top-secret",
			}, push.IMMessage{
				Title:       "Approval Requested",
				Body:        "Please review Design Spec v2",
				SpaceName:   "Engineering",
				NodeName:    "Design Spec",
				ActionLabel: "Review Now",
				ActionURL:   "https://kb.example.com/s/eng/node/doc1",
			})
			if err != nil || !res.Delivered {
				t.Fatalf("provider %s failed: res=%+v err=%v", p, res, err)
			}
			if len(captured) == 0 {
				t.Fatalf("provider %s sent empty payload", p)
			}
			if p == push.IMProviderFeishu && captured["sign"] == "" {
				t.Fatalf("feishu payload missing signature")
			}
			if p == push.IMProviderDingTalk && capturedQuery == "" {
				t.Fatalf("dingtalk url missing timestamp/sign query")
			}
		})
	}
}

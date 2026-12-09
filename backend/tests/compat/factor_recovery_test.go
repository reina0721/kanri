package compat_test

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	smtp "github.com/emersion/go-smtp"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type factorTestMailbox struct {
	codes chan<- string
	to    string
}

func (*factorTestMailbox) Logout() error                        { return nil }
func (m *factorTestMailbox) Reset()                             { m.to = "" }
func (*factorTestMailbox) Mail(string, *smtp.MailOptions) error { return nil }
func (m *factorTestMailbox) Rcpt(address string, _ *smtp.RcptOptions) error {
	m.to = address
	return nil
}
func (m *factorTestMailbox) Data(r io.Reader) error {
	msg, err := mail.ReadMessage(r)
	if err != nil {
		return err
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		return err
	}
	if m.to != "employee@example.test" || !strings.HasPrefix(media, "multipart/") {
		_, err = io.Copy(io.Discard, msg.Body)
		return err
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(part)
		if err != nil {
			return err
		}
		if strings.HasPrefix(part.Header.Get("Content-Type"), "text/plain") {
			code := regexp.MustCompile(`(?m)^([0-9]{6})\r?$`).FindSubmatch(raw)
			if len(code) > 0 {
				m.codes <- string(code[1])
			}
		}
	}
}

func TestFactorRecoveryWithSMTP(t *testing.T) {
	settings := map[string]string{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS": "1", "GENERAL_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS": "1"}
	for _, mode := range []string{"colocated", "split"} {
		t.Run(mode, func(t *testing.T) {
			srv := startFactorSQLite(t, mode == "split", settings)
			runFactorRecovery(t, srv)
		})
	}
	t.Run("mongodb", func(t *testing.T) {
		_, db := mongotest.MongoDatabase(t, 0)
		srv := fixtures.StartWithConfig(t, "dev", db, settings)
		runFactorRecovery(t, srv)
	})
}

func startFactorSQLite(t *testing.T, split bool, settings map[string]string) *fixtures.Server {
	t.Helper()
	dataDir := t.TempDir()
	if split {
		topology := storage.TopologyDocument{
			Version: storage.TopologyVersion,
			Stores: map[string]storage.StoreSpec{
				"primary":      {Kind: storage.KindDatastore, Driver: "sqlite", Config: map[string]any{"path": filepath.Join(dataDir, "primary.db")}},
				"verification": {Kind: storage.KindDatastore, Driver: "sqlite", Config: map[string]any{"path": filepath.Join(dataDir, "verification.db")}},
				"cache":        {Kind: storage.KindCache, Driver: "memory"},
				"blobs":        {Kind: storage.KindBlob, Driver: "local", Config: map[string]any{"root": filepath.Join(dataDir, "blobs")}},
				"pubsub":       {Kind: storage.KindPubSub, Driver: "memory"},
			},
			Roles:    storage.RoleBindings{Config: "primary", Data: "primary", Audit: "primary", Jobs: "primary", Cache: "cache", Blob: "blobs", PubSub: "pubsub"},
			Bindings: map[string]storage.DomainBinding{"domains.verification": {Datastore: "verification"}},
		}
		raw, err := json.Marshal(topology)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "topology.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return fixtures.StartEmbedded(t, "dev", filepath.Join(dataDir, "factor.db"), settings)
}

func runFactorRecovery(t *testing.T, srv *fixtures.Server) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	codes := make(chan string, 16)
	relay := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return &factorTestMailbox{codes: codes}, nil }))
	relay.Domain = "localhost"
	relay.MaxMessageBytes = 1 << 20
	finished := make(chan error, 1)
	go func() { finished <- relay.Serve(listener) }()
	t.Cleanup(func() {
		if err := relay.Close(); err != nil {
			t.Error(err)
		}
		if err := <-finished; err != nil {
			t.Error(err)
		}
	})
	nextCode := func() string {
		t.Helper()
		select {
		case c := <-codes:
			return c
		case <-time.After(5 * time.Second):
			t.Fatal("verification email did not reach the bound mailbox")
			return ""
		}
	}

	admin := newAPIClient(t, srv)
	adminPass := "AdminPassword#2026"
	userPass := "EmployeePassword#2026"
	const mailAddress = "employee@example.test"
	admin.mustJSON(201, "POST", "/api/v1/auth/bootstrap", map[string]any{"username": "sysadmin", "email": "admin@example.test", "password": adminPass}, nil)
	created := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/admin/users", map[string]any{"username": "employee", "email": mailAddress, "password": userPass}, nil))
	resetPath := fmt.Sprintf("/api/v1/admin/users/%.0f/2fa/reset", created["uid"])
	login := map[string]any{"email": mailAddress, "password": userPass}
	employee := newAPIClient(t, srv)
	employee.mustJSON(200, "POST", "/api/v1/auth/login", login, nil)
	const root = "/api/v1/me/2fa"
	state := func(want string) {
		t.Helper()
		if got := mustDataMap(t, employee.mustJSON(200, "GET", root, nil, nil))["method"]; got != want {
			t.Fatalf("factor = %v, want %s", got, want)
		}
	}
	site := func() map[string]any {
		t.Helper()
		return mustDataMap(t, employee.mustJSON(200, "GET", "/api/v1/site/config", nil, nil))["auth"].(map[string]any)
	}
	if cfg := site(); cfg["mailDeliveryEnabled"] != false || cfg["allowMagicLinkLogin"] != false {
		t.Fatalf("unconfigured mail policy = %v", cfg)
	}
	employee.mustJSON(503, "POST", root+"/email/prepare", map[string]any{"password": userPass}, nil)
	state("none")
	cfg := map[string]any{"enabled": true, "host": "127.0.0.1", "port": listener.Addr().(*net.TCPAddr).Port, "fromAddress": "kanri@example.test", "tlsMode": "none"}
	setConfig := func(ns string, values map[string]any) {
		t.Helper()
		admin.mustJSON(200, "PUT", "/api/v1/admin/runtime-config/"+ns, map[string]any{"values": values}, nil)
	}
	setConfig("mail.delivery", cfg)
	if site()["mailDeliveryEnabled"] != true {
		t.Fatal("active relay not reflected in public policy")
	}
	prepare := func() {
		t.Helper()
		employee.mustJSON(200, "POST", root+"/email/prepare", map[string]any{"password": userPass}, nil)
	}
	confirm := func(c string) {
		t.Helper()
		employee.mustJSON(200, "POST", root+"/email/confirm", map[string]any{"verificationCode": c}, nil)
	}
	prepare()
	state("none")
	confirm(nextCode())
	state("email")

	// The server supplies the active cooldown after a send. Wait only when requested.
	sendAfterCooldown := func(c *apiClient, path string, body any) {
		t.Helper()
		status, _, headers := c.doJSON(http.MethodPost, path, body, nil)
		if status == 200 {
			return
		}
		if status != 429 {
			t.Fatalf("send %s returned %d", path, status)
		}
		seconds, err := strconv.Atoi(headers.Get("Retry-After"))
		if err != nil || seconds < 1 || seconds > 5 {
			t.Fatalf("invalid retry delay %q", headers.Get("Retry-After"))
		}
		timer := time.NewTimer(time.Duration(seconds) * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
		c.mustJSON(200, "POST", path, body, nil)
	}
	sendAfterCooldown(employee, root+"/email-codes", map[string]any{"purpose": "delete-email-2fa"})
	employee.mustJSON(200, "POST", root+"/email/disable", map[string]any{"password": userPass, "verificationCode": nextCode()}, nil)
	state("none")
	sendAfterCooldown(employee, root+"/email/prepare", map[string]any{"password": userPass})
	confirm(nextCode())
	public := newAPIClient(t, srv)
	loginCode := func() string {
		t.Helper()
		sendAfterCooldown(public, "/api/v1/verification/email-codes", map[string]any{"email": mailAddress, "purpose": "login"})
		return nextCode()
	}
	beforeReset := loginCode()
	bearer := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/auth/elevated-bearer", map[string]any{"password": adminPass}, nil))["token"].(string)
	operator := newPATClient(t, srv, bearer)
	operator.mustJSON(200, "POST", resetPath, map[string]any{"requestId": "3dddbd92-eeda-4698-b062-1918dfd810cc"}, nil)
	employee = newAPIClient(t, srv)
	employee.mustJSON(200, "POST", "/api/v1/auth/login", login, nil)
	state("none")
	prepare()
	confirm(nextCode())
	operator.mustJSON(200, "POST", resetPath, map[string]any{"requestId": "3dddbd92-eeda-4698-b062-1918dfd810cc"}, nil)
	state("email")
	checkLogin := func(code string, want int) map[string]any {
		t.Helper()
		return public.mustJSON(want, "POST", "/api/v1/auth/login", map[string]any{"email": mailAddress, "password": userPass, "verificationCode": code}, nil)
	}
	rejected := checkLogin(beforeReset, http.StatusUnauthorized)
	if rejected["error"].(map[string]any)["code"] != "accounts.email_code_invalid" {
		t.Fatal("old email challenge returned the wrong failure")
	}
	checkLogin(loginCode(), http.StatusOK)
	setConfig("security.login", map[string]any{"requireMfaForAllUsers": true})
	cfg["enabled"] = false
	setConfig("mail.delivery", cfg)
	newPATClient(t, srv, bearer).mustJSON(200, "POST", resetPath, map[string]any{"requestId": "b14eb9ed-9545-4246-b795-49562e95f301"}, nil)
	fresh := newAPIClient(t, srv)
	needs := fresh.mustJSON(403, "POST", "/api/v1/auth/login", login, nil)["error"].(map[string]any)
	if needs["code"] != "accounts.mfa_enrollment_required" {
		t.Fatal("expected enrollment requirement")
	}
	token := needs["params"].(map[string]any)["enrollmentToken"].(string)
	headers := map[string]string{"Authorization": "Enrollment " + token}
	provision := mustDataMap(t, fresh.mustJSON(201, "POST", root+"/totp", nil, headers))["otpAuth"].(string)
	key, err := otp.NewKeyFromURL(provision)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	complete := mustDataMap(t, fresh.mustJSON(200, "POST", root+"/totp/confirm", map[string]any{"otpAuth": provision, "totpCode": code}, headers))
	backup := complete["backupCodes"].([]any)
	// A backup code proves the new authenticator without reusing its enrollment time step.
	login["totpCode"] = backup[0]
	fresh.mustJSON(200, "POST", "/api/v1/auth/login", login, nil)
}

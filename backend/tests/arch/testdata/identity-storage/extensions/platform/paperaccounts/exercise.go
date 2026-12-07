package paperaccounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	verify "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Routes []transport.Route

func NewRoutes() *Routes                           { return new(Routes) }
func (*Routes) Identity(r transport.Route) string  { return r.ID }
func (r *Routes) AddRoute(x transport.Route) error { *r = append(*r, x); return nil }

type ExerciseInputs struct {
	Units  spi.UnitSink
	Proofs verify.Proofs
	Routes *Routes
}

func Exercise(in ExerciseInputs) error {
	return in.Units.Add(host.Unit{ID: "platform.paperaccounts.exercise", Start: func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		mux := http.NewServeMux()
		for _, r := range *in.Routes {
			mux.Handle(r.Method+" "+r.Path, r.Handle)
		}
		srv := httptest.NewServer(mux)
		defer srv.Close()
		available := func(want bool) error {
			resp, err := http.Post(srv.URL+"/user/checkInvitationCode", "application/json", strings.NewReader(`{"invitationCode":"KIRA-ABCD-EF01"}`))
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return err
			}
			text := "邀请码检查未通过"
			if want {
				text = "邀请码检查通过"
			}
			expected := fmt.Sprintf(`{"success":true,"message":%q,"isAvailableInvitationCode":%t}`, text, want)
			if resp.StatusCode != 200 || string(body) != expected+"\n" {
				return fmt.Errorf("unexpected invitation response %d %q", resp.StatusCode, body)
			}
			return nil
		}
		if _, err := os.Stat("independent-store.json"); err == nil {
			if err = available(false); err != nil {
				return err
			}
			fmt.Println("restored")
			return nil
		}
		if err := available(true); err != nil {
			return err
		}
		if state := in.Proofs.StateByEmail(ctx, "owner@example.test"); state.Condition != verify.FactorEmailEnabled {
			return errors.New("independent factor lookup failed")
		}
		register := func(name string) ([]byte, []*http.Cookie, error) {
			body := fmt.Sprintf(`{"email":"%s@example.test","username":"%s","verificationCode":"123456","passwordHash":"historical-digest","invitationCode":"KIRA-ABCD-EF01"}`, name, name)
			resp, err := http.Post(srv.URL+"/user/registering", "application/json", strings.NewReader(body))
			if err != nil {
				return nil, nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				return nil, nil, errors.New("unexpected registration status")
			}
			raw, err := io.ReadAll(resp.Body)
			return raw, resp.Cookies(), err
		}
		raw, cookies, err := register("rollback")
		if err != nil {
			return err
		}
		if len(cookies) != 0 || string(raw) != `{"success":false,"message":"用户注册失败：无法保存用户资料"}`+"\n" {
			return fmt.Errorf("failed registration changed its HTTP result: %q (%d cookies)", raw, len(cookies))
		}
		if err := available(true); err != nil {
			return err
		}
		if _, err := os.Stat("independent-store.json"); !errors.Is(err, os.ErrNotExist) {
			return errors.New("uncommitted provider wrote a file")
		}
		raw, cookies, err = register("accepted")
		if err != nil {
			return err
		}
		contents, err := os.ReadFile("independent-store.json")
		if err != nil {
			return err
		}
		var oracle state
		if err = json.Unmarshal(contents, &oracle); err != nil {
			return err
		}
		expected := fmt.Sprintf(`{"success":true,"message":"用户注册成功","UUID":%q,"uid":1,"token":%q}`, oracle.UUID, oracle.Token)
		if oracle.UUID == "" || oracle.Token == "" || string(raw) != expected+"\n" {
			return fmt.Errorf("successful registration differed from persisted account: %q", raw)
		}
		names := make([]string, 0, len(cookies))
		for _, c := range cookies {
			names = append(names, c.Name)
		}
		if !slices.Equal(names, []string{"token", "email", "uid", "uuid", "user-data-bootstrap-hint"}) {
			return fmt.Errorf("registration cookie order changed: %v", names)
		}
		if err := available(false); err != nil {
			return err
		}
		fmt.Println("committed")
		return nil
	}})
}

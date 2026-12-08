package smtpconfig

import (
	"context"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

type Settings struct {
	Budget               dependency.Policy
	Host                 string
	Port                 string
	Username             string
	Password             string
	From                 string
	FromName             string
	TLSMode              string
	TimeoutSeconds       int
	AllowUnauthenticated bool
}

// DynamicOverlay carries hot-reloaded mail settings contributed from runtimecfg.
type DynamicOverlay struct {
	Enabled        bool
	Host           string
	Port           int
	TLSMode        string
	Username       string
	Password       string
	FromAddress    string
	FromName       string
	TimeoutSeconds int
}

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	var v Settings
	v.Host, _ = s.Lookup("MAIL_DELIVERY_HOST")
	v.Port, _ = s.Lookup("MAIL_DELIVERY_PORT")
	v.Username, _ = s.Lookup("MAIL_DELIVERY_USER")
	v.Password, _ = s.Lookup("MAIL_DELIVERY_PASSWORD")
	v.From, _ = s.Lookup("MAIL_FROM_ADDRESS")
	budget, err := dependency.LoadPolicy(s, "EMAIL_DELIVERY_DEPENDENCY_POLICY")
	v.Budget = budget
	return v, err
}

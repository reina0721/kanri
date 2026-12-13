package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "identity.federation"

type Settings struct {
	SSOEnabled                 bool
	ForceSSOLogin              bool
	ForceSSOAllowAdminFallback bool
	AutoProvisionJIT           bool
	DefaultSSORole             string
	SCIMEnabled                bool
	SCIMOffboardRemoteWipe     bool
	LDAPSyncIntervalMinutes    int
	GuestsEnabled              bool
	GuestAllowedDomains        []string
	GuestMaxExpiryDays         int
	GuestRequireMFA            bool
	ServiceAccountsEnabled     bool
	OAuthTokenTTLSeconds       int
}

type rawSettings struct {
	SSOEnabled                 bool   `json:"ssoEnabled"`
	ForceSSOLogin              bool   `json:"forceSsoLogin"`
	ForceSSOAllowAdminFallback bool   `json:"forceSsoAllowAdminFallback"`
	AutoProvisionJIT           bool   `json:"autoProvisionJit"`
	DefaultSSORole             string `json:"defaultSsoRole"`
	SCIMEnabled                bool   `json:"scimEnabled"`
	SCIMOffboardRemoteWipe     bool   `json:"scimOffboardRemoteWipe"`
	LDAPSyncIntervalMinutes    int    `json:"ldapSyncIntervalMinutes"`
	GuestsEnabled              bool   `json:"guestsEnabled"`
	GuestAllowedDomains        string `json:"guestAllowedDomains"`
	GuestMaxExpiryDays         int    `json:"guestMaxExpiryDays"`
	GuestRequireMFA            bool   `json:"guestRequireMfa"`
	ServiceAccountsEnabled     bool   `json:"serviceAccountsEnabled"`
	OAuthTokenTTLSeconds       int    `json:"oauthTokenTtlSeconds"`
}

func Defaults() Settings {
	return Settings{
		SSOEnabled:                 false,
		ForceSSOLogin:              false,
		ForceSSOAllowAdminFallback: true,
		AutoProvisionJIT:           true,
		DefaultSSORole:             "user",
		SCIMEnabled:                false,
		SCIMOffboardRemoteWipe:     true,
		LDAPSyncIntervalMinutes:    60,
		GuestsEnabled:              true,
		GuestAllowedDomains:        nil,
		GuestMaxExpiryDays:         90,
		GuestRequireMFA:            true,
		ServiceAccountsEnabled:     true,
		OAuthTokenTTLSeconds:       3600,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		SSOEnabled:                 d.SSOEnabled,
		ForceSSOLogin:              d.ForceSSOLogin,
		ForceSSOAllowAdminFallback: d.ForceSSOAllowAdminFallback,
		AutoProvisionJIT:           d.AutoProvisionJIT,
		DefaultSSORole:             d.DefaultSSORole,
		SCIMEnabled:                d.SCIMEnabled,
		SCIMOffboardRemoteWipe:     d.SCIMOffboardRemoteWipe,
		LDAPSyncIntervalMinutes:    d.LDAPSyncIntervalMinutes,
		GuestsEnabled:              d.GuestsEnabled,
		GuestAllowedDomains:        "",
		GuestMaxExpiryDays:         d.GuestMaxExpiryDays,
		GuestRequireMFA:            d.GuestRequireMFA,
		ServiceAccountsEnabled:     d.ServiceAccountsEnabled,
		OAuthTokenTTLSeconds:       d.OAuthTokenTTLSeconds,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	role := strings.TrimSpace(loaded.DefaultSSORole)
	if role == "" {
		role = d.DefaultSSORole
	}
	return Settings{
		SSOEnabled:                 loaded.SSOEnabled,
		ForceSSOLogin:              loaded.ForceSSOLogin,
		ForceSSOAllowAdminFallback: loaded.ForceSSOAllowAdminFallback,
		AutoProvisionJIT:           loaded.AutoProvisionJIT,
		DefaultSSORole:             role,
		SCIMEnabled:                loaded.SCIMEnabled,
		SCIMOffboardRemoteWipe:     loaded.SCIMOffboardRemoteWipe,
		LDAPSyncIntervalMinutes:    clamp(loaded.LDAPSyncIntervalMinutes, 5, 1440, d.LDAPSyncIntervalMinutes),
		GuestsEnabled:              loaded.GuestsEnabled,
		GuestAllowedDomains:        splitCSV(loaded.GuestAllowedDomains),
		GuestMaxExpiryDays:         clamp(loaded.GuestMaxExpiryDays, 1, 365, d.GuestMaxExpiryDays),
		GuestRequireMFA:            loaded.GuestRequireMFA,
		ServiceAccountsEnabled:     loaded.ServiceAccountsEnabled,
		OAuthTokenTTLSeconds:       clamp(loaded.OAuthTokenTTLSeconds, 300, 86400, d.OAuthTokenTTLSeconds),
	}
}

func Schema() runtimecfg.SchemaSpec {
	f := func(v float64) *float64 { return &v }
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.federation",
		Fields: []runtimecfg.FieldSpec{
			{Key: "ssoEnabled", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "forceSsoLogin", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "forceSsoAllowAdminFallback", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "autoProvisionJit", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultSsoRole", Type: runtimecfg.TypeString, Default: "user", HotReload: true},
			{Key: "scimEnabled", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "scimOffboardRemoteWipe", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "ldapSyncIntervalMinutes", Type: runtimecfg.TypeInt, Default: 60, Min: f(5), Max: f(1440), HotReload: true},
			{Key: "guestsEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "guestAllowedDomains", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "guestMaxExpiryDays", Type: runtimecfg.TypeInt, Default: 90, Min: f(1), Max: f(365), HotReload: true},
			{Key: "guestRequireMfa", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "serviceAccountsEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "oauthTokenTtlSeconds", Type: runtimecfg.TypeInt, Default: 3600, Min: f(300), Max: f(86400), HotReload: true},
		},
	}
}

func clamp(v, lo, hi, def int) int {
	if v < lo || v > hi {
		return def
	}
	return v
}

func splitCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.ToLower(strings.TrimSpace(p)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

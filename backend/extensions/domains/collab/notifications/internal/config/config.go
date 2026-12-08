package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace     = "notifications"
	PushNamespace = "push.delivery"
)

type Settings struct {
	InAppEnabled  bool
	EmailEnabled  bool
	PushEnabled   bool
	RetentionDays int
	MaxPerUser    int
}

type rawSettings struct {
	InAppEnabled  bool `json:"inAppEnabled"`
	EmailEnabled  bool `json:"emailEnabled"`
	PushEnabled   bool `json:"pushEnabled"`
	RetentionDays int  `json:"retentionDays"`
	MaxPerUser    int  `json:"maxPerUser"`
}

type PushSettings struct {
	VAPIDPublicKey       string
	VAPIDPrivateKey      string
	VAPIDSubject         string
	MobileGatewayURL     string
	MobileGatewayToken   string
	AllowedInternalCIDRs []string
}

type rawPushSettings struct {
	VAPIDPublicKey       string `json:"vapidPublicKey"`
	VAPIDPrivateKey      string `json:"vapidPrivateKey"`
	VAPIDSubject         string `json:"vapidSubject"`
	MobileGatewayURL     string `json:"mobileGatewayUrl"`
	MobileGatewayToken   string `json:"mobileGatewayToken"`
	AllowedInternalCIDRs string `json:"allowedInternalCidrs"`
}

func Defaults() Settings {
	return Settings{
		InAppEnabled:  true,
		EmailEnabled:  true,
		PushEnabled:   true,
		RetentionDays: 90,
		MaxPerUser:    500,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		InAppEnabled:  d.InAppEnabled,
		EmailEnabled:  d.EmailEnabled,
		PushEnabled:   d.PushEnabled,
		RetentionDays: d.RetentionDays,
		MaxPerUser:    d.MaxPerUser,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		InAppEnabled:  loaded.InAppEnabled,
		EmailEnabled:  loaded.EmailEnabled,
		PushEnabled:   loaded.PushEnabled,
		RetentionDays: loaded.RetentionDays,
		MaxPerUser:    loaded.MaxPerUser,
	}
	if out.RetentionDays < 1 || out.RetentionDays > 3650 {
		out.RetentionDays = d.RetentionDays
	}
	if out.MaxPerUser < 20 || out.MaxPerUser > 5000 {
		out.MaxPerUser = d.MaxPerUser
	}
	return out
}

func LoadPush(ctx context.Context, reader runtimecfg.Reader) PushSettings {
	loaded, _, _ := runtimecfg.Load(ctx, reader, PushNamespace, rawPushSettings{})
	return PushSettings{
		VAPIDPublicKey:       strings.TrimSpace(loaded.VAPIDPublicKey),
		VAPIDPrivateKey:      strings.TrimSpace(loaded.VAPIDPrivateKey),
		VAPIDSubject:         strings.TrimSpace(loaded.VAPIDSubject),
		MobileGatewayURL:     strings.TrimRight(strings.TrimSpace(loaded.MobileGatewayURL), "/"),
		MobileGatewayToken:   strings.TrimSpace(loaded.MobileGatewayToken),
		AllowedInternalCIDRs: splitCSV(loaded.AllowedInternalCIDRs),
	}
}

func ToPushRuntimeSettings(s PushSettings) push.RuntimeSettings {
	return push.RuntimeSettings{
		VAPIDPublicKey:       s.VAPIDPublicKey,
		VAPIDPrivateKey:      s.VAPIDPrivateKey,
		VAPIDSubject:         s.VAPIDSubject,
		MobileGatewayURL:     s.MobileGatewayURL,
		MobileGatewayToken:   s.MobileGatewayToken,
		AllowedInternalCIDRs: s.AllowedInternalCIDRs,
	}
}

func Schema() runtimecfg.SchemaSpec {
	minDays := 1.0
	maxDays := 3650.0
	minMax := 20.0
	maxMax := 5000.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.notifications",
		Fields: []runtimecfg.FieldSpec{
			{Key: "inAppEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "emailEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "pushEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "retentionDays", Type: runtimecfg.TypeInt, Default: 90, Min: &minDays, Max: &maxDays, HotReload: true},
			{Key: "maxPerUser", Type: runtimecfg.TypeInt, Default: 500, Min: &minMax, Max: &maxMax, HotReload: true},
		},
	}
}

func PushSchema() runtimecfg.SchemaSpec {
	return runtimecfg.SchemaSpec{
		Namespace: PushNamespace,
		Owner:     "domains.notifications",
		Fields: []runtimecfg.FieldSpec{
			{Key: "vapidPublicKey", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "vapidPrivateKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "vapidSubject", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "mobileGatewayUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "mobileGatewayToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
		},
	}
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

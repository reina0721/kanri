package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace         = "notifications"
	PushNamespace     = "push.delivery"
	BrandingNamespace = "site.branding"
)

type Settings struct {
	InAppEnabled              bool
	EmailEnabled              bool
	PushEnabled               bool
	RetentionDays             int
	MaxPerUser                int
	DigestIntervalMinutes     int
	DefaultQuietHoursTimezone string
	IMEnabled                 bool
	MaxIMChannels             int
}

type rawSettings struct {
	InAppEnabled              bool   `json:"inAppEnabled"`
	EmailEnabled              bool   `json:"emailEnabled"`
	PushEnabled               bool   `json:"pushEnabled"`
	RetentionDays             int    `json:"retentionDays"`
	MaxPerUser                int    `json:"maxPerUser"`
	DigestIntervalMinutes     int    `json:"digestIntervalMinutes"`
	DefaultQuietHoursTimezone string `json:"defaultQuietHoursTimezone"`
	IMEnabled                 bool   `json:"imEnabled"`
	MaxIMChannels             int    `json:"maxImChannels"`
}

type PushSettings struct {
	VAPIDPublicKey        string
	VAPIDPrivateKey       string
	VAPIDSubject          string
	MobileGatewayURL      string
	MobileGatewayToken    string
	FCMProjectID          string
	FCMServiceAccountJSON string
	APNsKeyID             string
	APNsTeamID            string
	APNsBundleID          string
	APNsAuthKeyP8         string
	APNsProduction        bool
	AllowedInternalCIDRs  []string
}

type rawPushSettings struct {
	VAPIDPublicKey        string `json:"vapidPublicKey"`
	VAPIDPrivateKey       string `json:"vapidPrivateKey"`
	VAPIDSubject          string `json:"vapidSubject"`
	MobileGatewayURL      string `json:"mobileGatewayUrl"`
	MobileGatewayToken    string `json:"mobileGatewayToken"`
	FCMProjectID          string `json:"fcmProjectId"`
	FCMServiceAccountJSON string `json:"fcmServiceAccountJson"`
	APNsKeyID             string `json:"apnsKeyId"`
	APNsTeamID            string `json:"apnsTeamId"`
	APNsBundleID          string `json:"apnsBundleId"`
	APNsAuthKeyP8         string `json:"apnsAuthKeyP8"`
	APNsProduction        bool   `json:"apnsProduction"`
	AllowedInternalCIDRs  string `json:"allowedInternalCidrs"`
}

type BrandingSettings struct {
	SiteName      string
	LogoURL       string
	PublicBaseURL string
	SupportEmail  string
	DefaultLocale string
}

type rawBrandingSettings struct {
	SiteName      string `json:"siteName"`
	LogoURL       string `json:"logoUrl"`
	PublicBaseURL string `json:"publicBaseUrl"`
	SupportEmail  string `json:"supportEmail"`
	DefaultLocale string `json:"defaultLocale"`
}

func Defaults() Settings {
	return Settings{
		InAppEnabled:              true,
		EmailEnabled:              true,
		PushEnabled:               true,
		RetentionDays:             90,
		MaxPerUser:                500,
		DigestIntervalMinutes:     60,
		DefaultQuietHoursTimezone: "UTC",
		IMEnabled:                 true,
		MaxIMChannels:             50,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		InAppEnabled:              d.InAppEnabled,
		EmailEnabled:              d.EmailEnabled,
		PushEnabled:               d.PushEnabled,
		RetentionDays:             d.RetentionDays,
		MaxPerUser:                d.MaxPerUser,
		DigestIntervalMinutes:     d.DigestIntervalMinutes,
		DefaultQuietHoursTimezone: d.DefaultQuietHoursTimezone,
		IMEnabled:                 d.IMEnabled,
		MaxIMChannels:             d.MaxIMChannels,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		InAppEnabled:              loaded.InAppEnabled,
		EmailEnabled:              loaded.EmailEnabled,
		PushEnabled:               loaded.PushEnabled,
		RetentionDays:             loaded.RetentionDays,
		MaxPerUser:                loaded.MaxPerUser,
		DigestIntervalMinutes:     loaded.DigestIntervalMinutes,
		DefaultQuietHoursTimezone: strings.TrimSpace(loaded.DefaultQuietHoursTimezone),
		IMEnabled:                 loaded.IMEnabled,
		MaxIMChannels:             loaded.MaxIMChannels,
	}
	if out.RetentionDays < 1 || out.RetentionDays > 3650 {
		out.RetentionDays = d.RetentionDays
	}
	if out.MaxPerUser < 20 || out.MaxPerUser > 5000 {
		out.MaxPerUser = d.MaxPerUser
	}
	if out.DigestIntervalMinutes < 5 || out.DigestIntervalMinutes > 1440 {
		out.DigestIntervalMinutes = d.DigestIntervalMinutes
	}
	if out.DefaultQuietHoursTimezone == "" {
		out.DefaultQuietHoursTimezone = d.DefaultQuietHoursTimezone
	}
	if out.MaxIMChannels < 1 || out.MaxIMChannels > 500 {
		out.MaxIMChannels = d.MaxIMChannels
	}
	return out
}

func LoadPush(ctx context.Context, reader runtimecfg.Reader) PushSettings {
	loaded, _, _ := runtimecfg.Load(ctx, reader, PushNamespace, rawPushSettings{})
	return PushSettings{
		VAPIDPublicKey:        strings.TrimSpace(loaded.VAPIDPublicKey),
		VAPIDPrivateKey:       strings.TrimSpace(loaded.VAPIDPrivateKey),
		VAPIDSubject:          strings.TrimSpace(loaded.VAPIDSubject),
		MobileGatewayURL:      strings.TrimRight(strings.TrimSpace(loaded.MobileGatewayURL), "/"),
		MobileGatewayToken:    strings.TrimSpace(loaded.MobileGatewayToken),
		FCMProjectID:          strings.TrimSpace(loaded.FCMProjectID),
		FCMServiceAccountJSON: strings.TrimSpace(loaded.FCMServiceAccountJSON),
		APNsKeyID:             strings.TrimSpace(loaded.APNsKeyID),
		APNsTeamID:            strings.TrimSpace(loaded.APNsTeamID),
		APNsBundleID:          strings.TrimSpace(loaded.APNsBundleID),
		APNsAuthKeyP8:         strings.TrimSpace(loaded.APNsAuthKeyP8),
		APNsProduction:        loaded.APNsProduction,
		AllowedInternalCIDRs:  splitCSV(loaded.AllowedInternalCIDRs),
	}
}

func ToPushRuntimeSettings(s PushSettings) push.RuntimeSettings {
	return push.RuntimeSettings{
		VAPIDPublicKey:        s.VAPIDPublicKey,
		VAPIDPrivateKey:       s.VAPIDPrivateKey,
		VAPIDSubject:          s.VAPIDSubject,
		MobileGatewayURL:      s.MobileGatewayURL,
		MobileGatewayToken:    s.MobileGatewayToken,
		FCMProjectID:          s.FCMProjectID,
		FCMServiceAccountJSON: s.FCMServiceAccountJSON,
		APNsKeyID:             s.APNsKeyID,
		APNsTeamID:            s.APNsTeamID,
		APNsBundleID:          s.APNsBundleID,
		APNsAuthKeyP8:         s.APNsAuthKeyP8,
		APNsProduction:        s.APNsProduction,
		AllowedInternalCIDRs:  s.AllowedInternalCIDRs,
	}
}

func LoadBranding(ctx context.Context, reader runtimecfg.Reader) BrandingSettings {
	def := rawBrandingSettings{
		SiteName:      "Kanri",
		DefaultLocale: "en",
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, BrandingNamespace, def)
	out := BrandingSettings{
		SiteName:      strings.TrimSpace(loaded.SiteName),
		LogoURL:       strings.TrimSpace(loaded.LogoURL),
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(loaded.PublicBaseURL), "/"),
		SupportEmail:  strings.TrimSpace(loaded.SupportEmail),
		DefaultLocale: strings.TrimSpace(loaded.DefaultLocale),
	}
	if out.SiteName == "" {
		out.SiteName = "Kanri"
	}
	if out.DefaultLocale == "" {
		out.DefaultLocale = "en"
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minDays := 1.0
	maxDays := 3650.0
	minMax := 20.0
	maxMax := 5000.0
	minDigest := 5.0
	maxDigest := 1440.0
	minIM := 1.0
	maxIM := 500.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.notifications",
		Fields: []runtimecfg.FieldSpec{
			{Key: "inAppEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "emailEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "pushEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "retentionDays", Type: runtimecfg.TypeInt, Default: 90, Min: &minDays, Max: &maxDays, HotReload: true},
			{Key: "maxPerUser", Type: runtimecfg.TypeInt, Default: 500, Min: &minMax, Max: &maxMax, HotReload: true},
			{Key: "digestIntervalMinutes", Type: runtimecfg.TypeInt, Default: 60, Min: &minDigest, Max: &maxDigest, HotReload: true},
			{Key: "defaultQuietHoursTimezone", Type: runtimecfg.TypeString, Default: "UTC", HotReload: true},
			{Key: "imEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxImChannels", Type: runtimecfg.TypeInt, Default: 50, Min: &minIM, Max: &maxIM, HotReload: true},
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
			{Key: "fcmProjectId", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "fcmServiceAccountJson", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "apnsKeyId", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "apnsTeamId", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "apnsBundleId", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "apnsAuthKeyP8", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "apnsProduction", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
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

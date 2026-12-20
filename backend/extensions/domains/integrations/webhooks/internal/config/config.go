package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "integrations.webhooks"

type Settings struct {
	Enabled                  bool
	MaxSubscriptionsPerSpace int
	MaxGlobalSubscriptions   int
	DeliveryTimeoutSeconds   int
	DeliveryRetentionDays    int
	MaxRetries               int
	AutoDisableAfterFailures int
	AllowedInternalCIDRs     []string
	AllowHTTPForAllowedCIDRs bool
}

type rawSettings struct {
	Enabled                  bool   `json:"enabled"`
	MaxSubscriptionsPerSpace int    `json:"maxSubscriptionsPerSpace"`
	MaxGlobalSubscriptions   int    `json:"maxGlobalSubscriptions"`
	DeliveryTimeoutSeconds   int    `json:"deliveryTimeoutSeconds"`
	DeliveryRetentionDays    int    `json:"deliveryRetentionDays"`
	MaxRetries               int    `json:"maxRetries"`
	AutoDisableAfterFailures int    `json:"autoDisableAfterFailures"`
	AllowedInternalCIDRs     string `json:"allowedInternalCidrs"`
	AllowHTTPForAllowedCIDRs bool   `json:"allowHttpForAllowedCidrs"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                  true,
		MaxSubscriptionsPerSpace: 20,
		MaxGlobalSubscriptions:   50,
		DeliveryTimeoutSeconds:   15,
		DeliveryRetentionDays:    30,
		MaxRetries:               5,
		AutoDisableAfterFailures: 10,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                  d.Enabled,
		MaxSubscriptionsPerSpace: d.MaxSubscriptionsPerSpace,
		MaxGlobalSubscriptions:   d.MaxGlobalSubscriptions,
		DeliveryTimeoutSeconds:   d.DeliveryTimeoutSeconds,
		DeliveryRetentionDays:    d.DeliveryRetentionDays,
		MaxRetries:               d.MaxRetries,
		AutoDisableAfterFailures: d.AutoDisableAfterFailures,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                  loaded.Enabled,
		MaxSubscriptionsPerSpace: loaded.MaxSubscriptionsPerSpace,
		MaxGlobalSubscriptions:   loaded.MaxGlobalSubscriptions,
		DeliveryTimeoutSeconds:   loaded.DeliveryTimeoutSeconds,
		DeliveryRetentionDays:    loaded.DeliveryRetentionDays,
		MaxRetries:               loaded.MaxRetries,
		AutoDisableAfterFailures: loaded.AutoDisableAfterFailures,
		AllowedInternalCIDRs:     splitCSV(loaded.AllowedInternalCIDRs),
		AllowHTTPForAllowedCIDRs: loaded.AllowHTTPForAllowedCIDRs,
	}
	if out.MaxSubscriptionsPerSpace < 1 || out.MaxSubscriptionsPerSpace > 200 {
		out.MaxSubscriptionsPerSpace = d.MaxSubscriptionsPerSpace
	}
	if out.MaxGlobalSubscriptions < 1 || out.MaxGlobalSubscriptions > 500 {
		out.MaxGlobalSubscriptions = d.MaxGlobalSubscriptions
	}
	if out.DeliveryTimeoutSeconds < 3 || out.DeliveryTimeoutSeconds > 60 {
		out.DeliveryTimeoutSeconds = d.DeliveryTimeoutSeconds
	}
	if out.DeliveryRetentionDays < 1 || out.DeliveryRetentionDays > 365 {
		out.DeliveryRetentionDays = d.DeliveryRetentionDays
	}
	if out.MaxRetries < 1 || out.MaxRetries > 10 {
		out.MaxRetries = d.MaxRetries
	}
	if out.AutoDisableAfterFailures < 0 || out.AutoDisableAfterFailures > 100 {
		out.AutoDisableAfterFailures = d.AutoDisableAfterFailures
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minOne := 1.0
	maxSpace := 200.0
	maxGlobal := 500.0
	minTimeout := 3.0
	maxTimeout := 60.0
	maxRetDays := 365.0
	maxRetries := 10.0
	minZero := 0.0
	maxAutoDisable := 100.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.webhooks",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxSubscriptionsPerSpace", Type: runtimecfg.TypeInt, Default: 20, Min: &minOne, Max: &maxSpace, HotReload: true},
			{Key: "maxGlobalSubscriptions", Type: runtimecfg.TypeInt, Default: 50, Min: &minOne, Max: &maxGlobal, HotReload: true},
			{Key: "deliveryTimeoutSeconds", Type: runtimecfg.TypeInt, Default: 15, Min: &minTimeout, Max: &maxTimeout, HotReload: true},
			{Key: "deliveryRetentionDays", Type: runtimecfg.TypeInt, Default: 30, Min: &minOne, Max: &maxRetDays, HotReload: true, DescriptionKey: "webhooks.cfg_delivery_retention_days"},
			{Key: "maxRetries", Type: runtimecfg.TypeInt, Default: 5, Min: &minOne, Max: &maxRetries, HotReload: true},
			{Key: "autoDisableAfterFailures", Type: runtimecfg.TypeInt, Default: 10, Min: &minZero, Max: &maxAutoDisable, HotReload: true},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "allowHttpForAllowedCidrs", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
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

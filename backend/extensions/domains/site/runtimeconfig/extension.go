// Package runtimeconfig exposes dynamic runtime configuration namespaces,
// immutable revision rollback, and deterministic feature flag evaluation.
package runtimeconfig

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/store"
)

type Guard = httpapi.Guard
type MailSender = httpapi.MailSender
type RoleLookup = httpapi.RoleLookup
type RegistrationPolicyReader = httpapi.RegistrationPolicyReader
type FederationInfoReader = httpapi.FederationInfoReader
type PasskeysInfoReader = httpapi.PasskeysInfoReader
type AIInfoReader = httpapi.AIInfoReader
type OfficeEditorInfoReader = httpapi.OfficeEditorInfoReader
type Schemas = schemas.Schemas

func NewSchemas() *Schemas {
	return schemas.NewSchemas()
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.runtimeconfig.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Router   datastore.Router
	HotCache hotcache.Factory
	Broker   realtime.Broker
	Clock    clock.Source
	Cipher   secrets.EnvelopeCipher
	Units    spi.UnitSink
}

type StoreOutputs struct {
	SharePolicy api.SharePolicyReader
	Reader      runtimecfg.Reader
	Flags       runtimecfg.FlagEvaluator
	Store       api.Store
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.runtimeconfig.store requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	backend := store.NewDatastoreBackend(handle, in.Cipher)
	svc, err := store.NewService(store.Options{
		Backend:  backend,
		HotCache: in.HotCache,
		Broker:   in.Broker,
		Clock:    in.Clock,
	})
	if err != nil {
		return StoreOutputs{}, err
	}
	handle.OnSwitch(svc.PurgeCaches)
	if in.Units != nil {
		if err := in.Units.Add(svc.Unit("domains.runtimeconfig.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{
		SharePolicy: svc,
		Reader:      svc,
		Flags:       svc,
		Store:       svc,
	}, nil
}

type HTTPInputs struct {
	Routes             transport.Routes
	Rotators           secrets.EnvelopeRotatorSink
	Store              api.Store
	Schemas            *Schemas
	Guard              Guard
	Responder          transport.Responder
	Audit              audit.Recorder
	Admission          admission.Policy
	Clock              clock.Source
	Mail               MailSender
	Roles              RoleLookup
	RegistrationPolicy RegistrationPolicyReader
	FederationInfo     FederationInfoReader
	PasskeysInfo       PasskeysInfoReader
	AIInfo             AIInfoReader
	OfficeEditorInfo   OfficeEditorInfoReader
}

func RegisterHTTP(in HTTPInputs) (out api.SiteConfigProvider, err error) {
	if in.Routes == nil || in.Store == nil || in.Guard == nil || in.Responder == nil {
		return nil, errors.New("domains.runtimeconfig.http requires routes, store, guard, and responder")
	}
	if in.Rotators != nil {
		if rot, ok := in.Store.(interface {
			RotateEnvelopes(context.Context) (secrets.RotationResult, error)
		}); ok {
			if err := in.Rotators.AddRotator(secrets.EnvelopeRotator{
				ID:     "runtimeconfig",
				Rotate: rot.RotateEnvelopes,
			}); err != nil {
				return nil, err
			}
		}
	}
	schemas := in.Schemas
	if schemas == nil {
		schemas = NewSchemas()
	}
	h := httpapi.Handlers{
		Store:              in.Store,
		Schemas:            schemas,
		Guard:              in.Guard,
		Responder:          in.Responder,
		Audit:              in.Audit,
		Admission:          in.Admission,
		Clock:              in.Clock,
		Mail:               in.Mail,
		Roles:              in.Roles,
		RegistrationPolicy: in.RegistrationPolicy,
		FederationInfo:     in.FederationInfo,
		PasskeysInfo:       in.PasskeysInfo,
		AIInfo:             in.AIInfo,
		OfficeEditorInfo:   in.OfficeEditorInfo,
	}
	if err := h.Register(in.Routes); err != nil {
		return nil, err
	}
	return h, nil
}

type SecurityHeaderValues = struct {
	ContentTypeOptions string
	FrameOptions       string
	ReferrerPolicy     string
	HSTS               string
	PermissionsPolicy  string
}

type SecurityHeaderProvider = func(ctx context.Context) SecurityHeaderValues

type SecurityHeaderSink interface {
	AddSecurityHeaderProvider(SecurityHeaderProvider) error
}

type SecurityHeadersInputs struct {
	Reader runtimecfg.Reader
	Out    SecurityHeaderSink
}

func RegisterSecurityHeaders(in SecurityHeadersInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.security-headers requires security header sink")
	}
	return in.Out.AddSecurityHeaderProvider(func(ctx context.Context) SecurityHeaderValues {
		cfg, _, _ := api.LoadSecurityHeaders(ctx, in.Reader)
		if !cfg.Enabled {
			return SecurityHeaderValues{
				ContentTypeOptions: "off",
				FrameOptions:       "off",
				ReferrerPolicy:     "off",
				HSTS:               "off",
				PermissionsPolicy:  "off",
			}
		}
		return SecurityHeaderValues{
			FrameOptions:      headerOrOff(cfg.FrameOptions),
			ReferrerPolicy:    headerOrOff(cfg.ReferrerPolicy),
			HSTS:              headerOrOff(cfg.HSTS),
			PermissionsPolicy: headerOrOff(cfg.PermissionsPolicy),
		}
	})
}

func headerOrOff(v string) string {
	if strings.TrimSpace(v) == "" {
		return "off"
	}
	return v
}

type MailDynamicSettings = struct {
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

type MailSettingsProvider = struct {
	ID   string
	Load func(ctx context.Context) (MailDynamicSettings, bool, error)
}

type MailSettingsSink interface {
	AddSettingsProvider(MailSettingsProvider) error
}

type MailBridgeInputs struct {
	Reader runtimecfg.Reader
	Out    MailSettingsSink
}

func RegisterMailBridge(in MailBridgeInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.mail-bridge requires mail settings sink")
	}
	return in.Out.AddSettingsProvider(MailSettingsProvider{
		ID: "mail-delivery",
		Load: func(ctx context.Context) (MailDynamicSettings, bool, error) {
			cfg, _, found, err := api.LoadMailDelivery(ctx, in.Reader)
			if err != nil || !found {
				return MailDynamicSettings{}, false, err
			}
			return MailDynamicSettings{
				Enabled:        cfg.Enabled,
				Host:           cfg.Host,
				Port:           cfg.Port,
				TLSMode:        cfg.TLSMode,
				Username:       cfg.Username,
				Password:       cfg.Password,
				FromAddress:    cfg.FromAddress,
				FromName:       cfg.FromName,
				TimeoutSeconds: cfg.TimeoutSeconds,
			}, true, nil
		},
	})
}

type OutboxBridgeInputs struct {
	Reader runtimecfg.Reader
	Out    domainevents.SettingsProviderSink
}

func RegisterOutboxBridge(in OutboxBridgeInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.outbox-bridge requires outbox settings sink")
	}
	return in.Out.AddSettingsProvider(domainevents.SettingsProvider{
		ID: "system-outbox",
		Load: func(ctx context.Context) (domainevents.OutboxSettings, bool, error) {
			if in.Reader == nil {
				return domainevents.DefaultOutboxSettings(), false, nil
			}
			cfg, _, err := runtimecfg.Load(ctx, in.Reader, "system.outbox", domainevents.DefaultOutboxSettings())
			if err != nil {
				return domainevents.DefaultOutboxSettings(), false, err
			}
			return cfg, true, nil
		},
	})
}

type ObservabilityBridgeInputs struct {
	Reader runtimecfg.Reader
	Out    telemetry.SettingsProviderSink
}

func RegisterObservabilityBridge(in ObservabilityBridgeInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.observability-bridge requires observability settings sink")
	}
	return in.Out.AddSettingsProvider(telemetry.SettingsProvider{
		ID: "system-observability",
		Load: func(ctx context.Context) (telemetry.TraceRuntimeSettings, bool, error) {
			if in.Reader == nil {
				return telemetry.DefaultTraceRuntimeSettings(), false, nil
			}
			cfg, _, err := runtimecfg.Load(ctx, in.Reader, "system.observability", telemetry.DefaultTraceRuntimeSettings())
			if err != nil {
				return telemetry.DefaultTraceRuntimeSettings(), false, err
			}
			return cfg, true, nil
		},
	})
}

type StorageBridgeInputs struct {
	Reader runtimecfg.Reader
	Out    storage.SettingsProviderSink
}

func RegisterStorageBridge(in StorageBridgeInputs) error {
	if in.Out == nil {
		return errors.New("domains.runtimeconfig.storage-bridge requires storage settings sink")
	}
	return in.Out.AddSettingsProvider(storage.SettingsProvider{
		ID: "storage-policy",
		Load: func(ctx context.Context) (storage.RuntimeSettings, bool, error) {
			def := storage.DefaultRuntimeSettings()
			if in.Reader == nil {
				return def, false, nil
			}
			type wireTelemetry struct {
				DefaultSoftBudgetBytes     int64 `json:"defaultSoftBudgetBytes"`
				WarnThresholdPct           int   `json:"warnThresholdPct"`
				CritThresholdPct           int   `json:"critThresholdPct"`
				InventoryScanIntervalHours int   `json:"inventoryScanIntervalHours"`
				OrphanGraceHours           int   `json:"orphanGraceHours"`
				LiveWindowSeconds          int   `json:"liveWindowSeconds"`
			}
			type wireMobility struct {
				DefaultMaxMBps          int `json:"defaultMaxMBps"`
				DefaultMaxIOPS          int `json:"defaultMaxIOPS"`
				DefaultConcurrency      int `json:"defaultConcurrency"`
				SourceDBRTTBackoffMs    int `json:"sourceDbRttBackoffMs"`
				CacheDrainGraceSeconds  int `json:"cacheDrainGraceSeconds"`
				PubSubBridgeSeconds     int `json:"pubsubBridgeSeconds"`
				BitrotScrubIntervalDays int `json:"bitrotScrubIntervalDays"`
				MaxConcurrentJobs       int `json:"maxConcurrentJobs"`
			}
			tDef := wireTelemetry{
				DefaultSoftBudgetBytes:     def.Telemetry.DefaultSoftBudgetBytes,
				WarnThresholdPct:           def.Telemetry.WarnThresholdPct,
				CritThresholdPct:           def.Telemetry.CritThresholdPct,
				InventoryScanIntervalHours: def.Telemetry.InventoryScanIntervalHours,
				OrphanGraceHours:           def.Telemetry.OrphanGraceHours,
				LiveWindowSeconds:          def.Telemetry.LiveWindowSeconds,
			}
			mDef := wireMobility{
				DefaultMaxMBps:          def.Mobility.DefaultMaxMBps,
				DefaultMaxIOPS:          def.Mobility.DefaultMaxIOPS,
				DefaultConcurrency:      def.Mobility.DefaultConcurrency,
				SourceDBRTTBackoffMs:    def.Mobility.SourceDBRTTBackoffMs,
				CacheDrainGraceSeconds:  def.Mobility.CacheDrainGraceSeconds,
				PubSubBridgeSeconds:     def.Mobility.PubSubBridgeSeconds,
				BitrotScrubIntervalDays: def.Mobility.BitrotScrubIntervalDays,
				MaxConcurrentJobs:       def.Mobility.MaxConcurrentJobs,
			}
			tVal, _, _ := runtimecfg.Load(ctx, in.Reader, "storage.telemetry", tDef)
			mVal, _, _ := runtimecfg.Load(ctx, in.Reader, "storage.mobility", mDef)
			return storage.RuntimeSettings{
				Telemetry: storage.TelemetrySettings{
					DefaultSoftBudgetBytes:     tVal.DefaultSoftBudgetBytes,
					WarnThresholdPct:           tVal.WarnThresholdPct,
					CritThresholdPct:           tVal.CritThresholdPct,
					InventoryScanIntervalHours: tVal.InventoryScanIntervalHours,
					OrphanGraceHours:           tVal.OrphanGraceHours,
					LiveWindowSeconds:          tVal.LiveWindowSeconds,
				},
				Mobility: storage.MobilitySettings{
					DefaultMaxMBps:          mVal.DefaultMaxMBps,
					DefaultMaxIOPS:          mVal.DefaultMaxIOPS,
					DefaultConcurrency:      mVal.DefaultConcurrency,
					SourceDBRTTBackoffMs:    mVal.SourceDBRTTBackoffMs,
					CacheDrainGraceSeconds:  mVal.CacheDrainGraceSeconds,
					PubSubBridgeSeconds:     mVal.PubSubBridgeSeconds,
					BitrotScrubIntervalDays: mVal.BitrotScrubIntervalDays,
					MaxConcurrentJobs:       mVal.MaxConcurrentJobs,
				},
			}, true, nil
		},
	})
}

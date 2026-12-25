// Package spaces owns Kanri knowledge spaces, stable-ID folder/file trees,
// immutable file versions, line-level text diffs, trash recovery, controlled shares,
// and the atomic desktop sync engine.
package spaces

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/httpapi"
	smaint "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/maintenance"
	domain "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.spaces.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.spaces.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type NodeLookupInputs struct {
	Router datastore.Router
}

func BindNodeLookup(in NodeLookupInputs) (out api.NodeLookup, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.spaces.node-lookup requires datastore router")
	}
	return store.NewNodeLookup(in.Router.For(store.OwnerID)), nil
}

func BindMetadataReader(in NodeLookupInputs) (out api.MetadataReader, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.spaces.metadata-reader requires datastore router")
	}
	return store.NewNodeLookup(in.Router.For(store.OwnerID)), nil
}

type WatermarkInputs struct {
	Accounts     httpapi.AccountDirectory
	ProfileCards httpapi.ProfileCards
}

func BindWatermarkRenderer(in WatermarkInputs) (out api.WatermarkRenderer, err error) {
	return domain.WatermarkDirectory{Accounts: in.Accounts, Profiles: in.ProfileCards}, nil
}

type StoreInputs struct {
	Units            spi.UnitSink
	SharePolicy      store.SharePolicyReader
	ShareGrants      store.ShareGrants
	ShareAccounts    store.ShareAccounts
	SharePermissions store.SharePermissions
	Router           datastore.Router
	Blobs            store.BlobStore
	BlobGrants       store.BlobGrants
	ACL              store.ACLEvaluator
	ACLLifecycle     store.ACLLifecycle
	Realtime         realtime.Publisher
	Broker           realtime.Broker
	Cache            hotcache.Factory
	Clock            clock.Source
	PolicyEval       store.ACLPolicyEvaluator
	DLP              store.DLPEvaluator
	Sensitivity      store.SensitivityResolver
	Teams            store.TeamsMembership
	RuntimeCfg       runtimecfg.Reader
	Events           domainevents.Dispatcher
	Locks            store.LocksChecker
	Search           store.FulltextSearchProvider
	Retention        store.RetentionGuard
	PreviewConverter docpreview.Converter
	PreviewService   store.SharePreviewService
	DocEngine        docpreview.Engine
	Notifications    store.NotificationsDispatcher
	Enqueuer         jobs.Enqueuer
	Cipher           secrets.EnvelopeCipher
	Compliance       compliance.SectionContributorSink
	LifecycleHooks   *store.NodeLifecycleHooks
}

func NewNodeLifecycleHooks() *store.NodeLifecycleHooks {
	return store.NewNodeLifecycleHooks()
}

func NodeLifecycleHookID(h content.NodeLifecycleHook) string {
	return store.NodeLifecycleHookID(h)
}

type StoreOutputs struct {
	ShareAuthorizer api.ShareStreamAuthorizer
	Store           api.Store
	SyncEngine      api.SyncEngine
	VersionWriter   api.VersionWriter
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.spaces.store requires datastore router")
	}
	st := store.New(in.Router, in.Blobs, in.BlobGrants, in.ACL, in.ACLLifecycle, in.Realtime, in.Clock)
	st.SetExtensions(store.Extensions{
		SharePolicy: in.SharePolicy,
		ShareGrants: in.ShareGrants, ShareAccounts: in.ShareAccounts, SharePermissions: in.SharePermissions,
		PolicyEval:       in.PolicyEval,
		DLP:              in.DLP,
		Sensitivity:      in.Sensitivity,
		Teams:            in.Teams,
		RuntimeCfg:       in.RuntimeCfg,
		Events:           in.Events,
		Locks:            in.Locks,
		Search:           in.Search,
		Cache:            in.Cache,
		Broker:           in.Broker,
		Retention:        in.Retention,
		PreviewConverter: in.PreviewConverter,
		PreviewService:   in.PreviewService,
		DocEngine:        in.DocEngine,
		Notifications:    in.Notifications,
		Enqueuer:         in.Enqueuer,
		Cipher:           in.Cipher,
		LifecycleHooks:   in.LifecycleHooks,
	})
	in.Router.For(store.OwnerID).OnSwitch(st.PurgeCaches)
	if in.Compliance != nil {
		if err := in.Compliance.AddSectionContributor(compliance.SectionContributor{
			ID:      "shares_and_reviews",
			Section: "shares_and_reviews",
			Collect: st.CollectComplianceSnapshot,
		}); err != nil {
			return StoreOutputs{}, err
		}
	}
	if in.Units != nil {
		if err := in.Units.Add(st.Unit("domains.spaces.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{ShareAuthorizer: st, Store: st, SyncEngine: st, VersionWriter: st}, nil
}

type HTTPInputs struct {
	Routes          transport.Routes
	Store           api.Store
	Guard           httpapi.Guard
	Responder       transport.Responder
	PermCheck       httpapi.PlatformPermCheck
	Audit           audit.Recorder
	Admission       admission.Policy
	Clock           clock.Source
	PeerExtractor   geoip.PeerExtractor
	CookieTransport transport.CookieTransport
	Accounts        httpapi.AccountDirectory
	ProfileCards    httpapi.ProfileCards
	Teams           httpapi.TeamsMembership
	RuntimeCfg      runtimecfg.Reader
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:           in.Store,
		PermCheck:       in.PermCheck,
		Guard:           in.Guard,
		Responder:       in.Responder,
		Audit:           in.Audit,
		Admission:       in.Admission,
		Clock:           in.Clock,
		PeerExtractor:   in.PeerExtractor,
		CookieTransport: in.CookieTransport,
		Accounts:        in.Accounts,
		ProfileCards:    in.ProfileCards,
		Teams:           in.Teams,
		RuntimeCfg:      in.RuntimeCfg,
	}.Register(in.Routes)
}

type ChannelAuthInputs struct {
	ACL         store.ACLEvaluator
	Metadata    api.MetadataReader
	Authorizers realtime.ChannelAuthorizerSink
}

func RegisterChannelAuth(in ChannelAuthInputs) error {
	if in.ACL == nil || in.Authorizers == nil {
		return errors.New("domains.spaces.channel-auth requires acl evaluator and channel authorizer sink")
	}
	if err := in.Authorizers.AddChannelAuthorizer(realtime.ChannelAuthorizer{
		Prefix: "space",
		Authorize: func(ctx context.Context, accountID, channel string, superAdmin bool) (bool, error) {
			spaceID := strings.TrimSpace(strings.TrimPrefix(channel, "space:"))
			if spaceID == "" || accountID == "" {
				return false, nil
			}
			if superAdmin {
				return true, nil
			}
			dec, err := in.ACL.Evaluate(ctx, store.ACLEvaluateInput{
				SpaceID:    spaceID,
				AccountID:  accountID,
				SuperAdmin: false,
			})
			if err != nil {
				return false, err
			}
			if slices.Contains(dec.Capabilities, "browse") {
				return true, nil
			}
			ids, err := in.ACL.AccessibleSpaceIDs(ctx, accountID)
			if err != nil {
				return false, err
			}
			return slices.Contains(ids, spaceID), nil
		},
	}); err != nil {
		return err
	}
	return in.Authorizers.AddChannelAuthorizer(realtime.ChannelAuthorizer{
		Prefix: "doc",
		Authorize: func(ctx context.Context, accountID, channel string, superAdmin bool) (bool, error) {
			raw := strings.TrimSpace(strings.TrimPrefix(channel, "doc:"))
			spaceID, nodeID, ok := strings.Cut(raw, ":")
			spaceID = strings.TrimSpace(spaceID)
			nodeID = strings.TrimSpace(nodeID)
			if !ok || spaceID == "" || nodeID == "" || accountID == "" {
				return false, nil
			}
			if superAdmin {
				return true, nil
			}
			var ancestorIDs []string
			if in.Metadata != nil {
				detail, err := in.Metadata.GetNodeDetail(ctx, spaceID, nodeID)
				if err != nil {
					return false, err
				}
				if !detail.Exists {
					return false, nil
				}
				ancestorIDs = detail.AncestorIDs
			}
			dec, err := in.ACL.Evaluate(ctx, store.ACLEvaluateInput{
				SpaceID:     spaceID,
				NodeID:      nodeID,
				AncestorIDs: ancestorIDs,
				AccountID:   accountID,
				SuperAdmin:  false,
			})
			if err != nil {
				return false, err
			}
			return slices.Contains(dec.Capabilities, "preview") || slices.Contains(dec.Capabilities, "browse"), nil
		},
	})
}

type MaintenanceOpsInputs struct {
	Router        datastore.Router
	ACLLifecycle  store.ACLLifecycle
	Broker        realtime.Broker
	Retention     store.RetentionGuard
	RuntimeCfg    runtimecfg.Reader
	Notifications store.NotificationsDispatcher
	Blobs         store.BlobStore
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

func BindMaintenanceOps(in MaintenanceOpsInputs) (out api.MaintenanceOps, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.spaces.maintenance-ops requires datastore router")
	}
	return store.NewMaintenanceOpsWithEvents(in.Router, in.ACLLifecycle, in.Broker, in.Retention, in.RuntimeCfg, in.Notifications, in.Blobs, in.Events, in.Clock), nil
}

type WorkerInputs struct {
	Ops        api.MaintenanceOps
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
	BlobUses   objectstore.BlobUsageSink
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

type storageScheduleIntervals struct {
	TrashPurgeIntervalHours     int `json:"trashPurgeIntervalHours"`
	UsageReconcileIntervalHours int `json:"usageReconcileIntervalHours"`
}

func loadStorageIntervals(ctx context.Context, cfg runtimecfg.Reader) (trashDur, reconcileDur time.Duration) {
	def := storageScheduleIntervals{
		TrashPurgeIntervalHours:     6,
		UsageReconcileIntervalHours: 12,
	}
	loaded, _, _ := runtimecfg.Load(ctx, cfg, "storage.quotas", def)
	if loaded.TrashPurgeIntervalHours < 1 || loaded.TrashPurgeIntervalHours > 168 {
		loaded.TrashPurgeIntervalHours = def.TrashPurgeIntervalHours
	}
	if loaded.UsageReconcileIntervalHours < 1 || loaded.UsageReconcileIntervalHours > 168 {
		loaded.UsageReconcileIntervalHours = def.UsageReconcileIntervalHours
	}
	return time.Duration(loaded.TrashPurgeIntervalHours) * time.Hour,
		time.Duration(loaded.UsageReconcileIntervalHours) * time.Hour
}

func RegisterWorker(in WorkerInputs) error {
	if err := in.BlobUses.AddBlobUsageScanner(objectstore.BlobUsageScanner{
		ID: "spaces",
		ReferencedHashes: func(ctx context.Context) (map[string]struct{}, error) {
			return in.Ops.ReferencedBlobHashes(ctx)
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "spaces.trash-purge",
		Queue: jobs.QueueHeavy,
		Kind:  "spaces.trash-purge",
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			purged, err := in.Ops.PurgeExpiredTrash(ctx, clock.Now(in.Clock).UnixMilli())
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"purgedNodes": purged})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "spaces.trash-purge-schedule",
		Queue:    jobs.QueueHeavy,
		Kind:     "spaces.trash-purge",
		Interval: 6 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			d, _ := loadStorageIntervals(ctx, in.RuntimeCfg)
			return d
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "spaces.usage-reconcile",
		Queue: jobs.QueueHeavy,
		Kind:  "spaces.usage-reconcile",
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			reconciled, err := in.Ops.ReconcileAllUsage(ctx, clock.Now(in.Clock).UnixMilli())
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"reconciledSpaces": reconciled})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "spaces.usage-reconcile-schedule",
		Queue:    jobs.QueueHeavy,
		Kind:     "spaces.usage-reconcile",
		Interval: 12 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			_, d := loadStorageIntervals(ctx, in.RuntimeCfg)
			return d
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "spaces.review-reminders",
		Queue: jobs.QueueHeavy,
		Kind:  "spaces.review-reminders",
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			type reviewReminderOps interface {
				SendReviewReminders(ctx context.Context, now int64) (int64, error)
			}
			ext, ok := in.Ops.(reviewReminderOps)
			if !ok {
				return nil
			}
			reminded, err := ext.SendReviewReminders(ctx, clock.Now(in.Clock).UnixMilli())
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				// Best-effort job result telemetry.
				_ = job.SetResult(ctx, map[string]any{"reminded": reminded})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "spaces.review-reminders-schedule",
		Queue:    jobs.QueueHeavy,
		Kind:     "spaces.review-reminders",
		Interval: 12 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			cfg := cfgpkg.Load(ctx, in.RuntimeCfg)
			return time.Duration(cfg.ReviewReminderIntervalHours) * time.Hour
		},
	}); err != nil {
		return err
	}
	if err := in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    "spaces.capacity-snapshot",
		Queue: jobs.QueueHeavy,
		Kind:  "spaces.capacity-snapshot",
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			type capacitySnapshotOps interface {
				RecordCapacitySnapshot(ctx context.Context, now int64) (api.StorageCapacitySnapshot, error)
			}
			ext, ok := in.Ops.(capacitySnapshotOps)
			if !ok {
				return nil
			}
			snap, err := ext.RecordCapacitySnapshot(ctx, clock.Now(in.Clock).UnixMilli())
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				// Best-effort job result telemetry.
				_ = job.SetResult(ctx, map[string]any{"date": snap.Date, "logicalUsedBytes": snap.LogicalUsedBytes})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       "spaces.capacity-snapshot-schedule",
		Queue:    jobs.QueueHeavy,
		Kind:     "spaces.capacity-snapshot",
		Interval: 24 * time.Hour,
	}); err != nil {
		return err
	}
	return in.Handlers.AddHandler(jobs.HandlerSpec{
		ID:    store.JobKindKBImport,
		Queue: jobs.QueueHeavy,
		Kind:  store.JobKindKBImport,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			type kbImportOps interface {
				RunImportJob(ctx context.Context, payload []byte, heartbeat func(context.Context, int, string) error) (api.ImportJobReport, error)
			}
			ext, ok := in.Ops.(kbImportOps)
			if !ok {
				return nil
			}
			rep, err := ext.RunImportJob(ctx, job.Payload, job.Heartbeat)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				// Best-effort import job report telemetry.
				_ = job.SetResult(ctx, rep)
			}
			return nil
		},
	})
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.spaces.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(smaint.Inspection(in.Router.For(store.OwnerID)))
}

type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

type PermissionSink interface {
	AddPermission(PermissionSpec) error
}

type PermissionInputs struct {
	Permissions PermissionSink
}

// RegisterPermissions contributes workspace-level space creation permission to RBAC passively.
func RegisterPermissions(in PermissionInputs) error {
	if in.Permissions == nil {
		return errors.New("domains.spaces.permissions requires rbac permission sink")
	}
	return in.Permissions.AddPermission(PermissionSpec{
		Code:        "spaces.create",
		Category:    "workspace",
		Description: "Create new knowledge spaces from the workspace",
	})
}

type CleanupInputs struct {
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
	Out        content.CleanupSink
}

// RegisterCleanup removes user-private bookmarks, recent records, and share receipts on account
// anonymization or purge, optionally revokes user-created shares on soft delete, and exposes
// pre-delete owned space/document/share counts.
func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.spaces.cleanup requires datastore router and cleanup sink")
	}
	handle := in.Router.For(store.OwnerID)
	cleanup := func(ctx context.Context, accountID string) error {
		return store.CleanupAccountPersonalData(ctx, handle, accountID)
	}
	onSoftDelete := func(ctx context.Context, accountID string) error {
		revoke := true
		if in.RuntimeCfg != nil {
			cfg, _, err := runtimecfg.Load(ctx, in.RuntimeCfg, "security.login", struct {
				SoftDeleteRevokeUserShares bool `json:"softDeleteRevokeUserShares"`
			}{SoftDeleteRevokeUserShares: true})
			if err == nil {
				revoke = cfg.SoftDeleteRevokeUserShares
			}
		}
		if !revoke {
			return nil
		}
		_, err := store.RevokeAccountShares(ctx, handle, accountID, clock.Now(nil).UnixMilli())
		return err
	}
	purge := func(ctx context.Context, accountID string) error {
		_, _ = store.RevokeAccountShares(ctx, handle, accountID, clock.Now(nil).UnixMilli())
		return store.CleanupAccountPersonalData(ctx, handle, accountID)
	}
	inspect := func(ctx context.Context, accountID string) (content.AccountImpact, error) {
		sp, indepSp, deptSp, nd, sh, err := store.InspectAccountSpacesImpactDetailed(ctx, handle, accountID, clock.Now(nil).UnixMilli())
		if err != nil {
			return content.AccountImpact{}, err
		}
		return content.AccountImpact{
			Domain: "spaces",
			Counts: map[string]int64{
				"ownedSpaces":            sp,
				"ownedIndependentSpaces": indepSp,
				"ownedDepartmentSpaces":  deptSp,
				"ownedNodes":             nd,
				"activeShares":           sh,
			},
		}, nil
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               "spaces",
		OnSoftDelete:     onSoftDelete,
		AnonymizeAccount: cleanup,
		PurgeAccount:     purge,
		InspectImpact:    inspect,
	})
}

type TeamCleanupInputs struct {
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
	Out        content.TeamCleanupSink
}

// RegisterTeamCleanup hooks into teams.cleanup@1 so team delete-impact surfaces owned & co-owned
// spaces and deleting a department escalates or detaches space ownership without leaving dangling UUIDs.
func RegisterTeamCleanup(in TeamCleanupInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.spaces.team-cleanup requires datastore router and team cleanup sink")
	}
	handle := in.Router.For(store.OwnerID)
	return in.Out.AddTeamCleanupHook(content.TeamCleanupHook{
		ID: "spaces",
		InspectImpact: func(ctx context.Context, teamID string) (content.TeamImpact, error) {
			owned, coOwned, blocked, err := store.InspectTeamSpacesImpact(ctx, handle, in.RuntimeCfg, teamID)
			if err != nil {
				return content.TeamImpact{}, err
			}
			imp := content.TeamImpact{
				Domain: "spaces",
				Counts: map[string]int64{
					"ownedSpaces":   owned,
					"coOwnedSpaces": coOwned,
				},
			}
			if blocked {
				imp.Blocks = []string{"spaces.owner_team_has_spaces"}
			}
			return imp, nil
		},
		PurgeTeam: func(ctx context.Context, teamID string, now int64) error {
			return store.HandleTeamDeleted(ctx, handle, in.RuntimeCfg, teamID, "", now)
		},
		PurgeTeamWithParent: func(ctx context.Context, teamID, parentTeamID string, now int64) error {
			return store.HandleTeamDeleted(ctx, handle, in.RuntimeCfg, teamID, parentTeamID, now)
		},
	})
}

package store

import (
	"context"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	OwnerID         = "domains.invitations"
	accountsOwnerID = "domains.accounts"
	invitations     = "user-invitation-codes"
	PolicyNamespace = "identity.invitations"
)

type Policy struct {
	UserCooldownHours  int
	AdminBatchMaxCount int
}

type rawPolicy struct {
	UserCooldownHours  int `json:"userCooldownHours"`
	AdminBatchMaxCount int `json:"adminBatchMaxCount"`
}

func DefaultPolicy() Policy {
	return Policy{
		UserCooldownHours:  168,
		AdminBatchMaxCount: 50,
	}
}

func LoadPolicy(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, PolicyNamespace, rawPolicy{
		UserCooldownHours:  def.UserCooldownHours,
		AdminBatchMaxCount: def.AdminBatchMaxCount,
	})
	if err != nil {
		return def
	}
	out := Policy{
		UserCooldownHours:  loaded.UserCooldownHours,
		AdminBatchMaxCount: loaded.AdminBatchMaxCount,
	}
	if out.UserCooldownHours < 0 || out.UserCooldownHours > 8760 {
		out.UserCooldownHours = def.UserCooldownHours
	}
	if out.AdminBatchMaxCount < 1 || out.AdminBatchMaxCount > 200 {
		out.AdminBatchMaxCount = def.AdminBatchMaxCount
	}
	return out
}

func SchemaSpec() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minCooldown, maxCooldown := 0.0, 8760.0
	minBatch, maxBatch := 1.0, 200.0
	return runtimecfg.SchemaSpec{
		Namespace: PolicyNamespace,
		Owner:     OwnerID,
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "userCooldownHours",
				Type:           runtimecfg.TypeInt,
				Default:        def.UserCooldownHours,
				Min:            &minCooldown,
				Max:            &maxCooldown,
				HotReload:      true,
				DescriptionKey: "identity.invitations.user_cooldown_hours",
			},
			{
				Key:            "adminBatchMaxCount",
				Type:           runtimecfg.TypeInt,
				Default:        def.AdminBatchMaxCount,
				Min:            &minBatch,
				Max:            &maxBatch,
				HotReload:      true,
				DescriptionKey: "identity.invitations.admin_batch_max_count",
			},
		},
	}
}

type Invitation struct {
	InvitationID string `json:"invitationId,omitempty"`
	CreatorUUID  string `json:"creatorUUID"`
	CreatorUID   int64  `json:"creatorUid"`
	Code         string `json:"invitationCode"`
	Generated    int64  `json:"generationDateTime"`
	Disabled     bool   `json:"disabled"`
	Assignee     *int64 `json:"assignee,omitempty"`
	AssigneeUUID string `json:"assigneeUUID,omitempty"`
	Used         *int64 `json:"usedDateTime,omitempty"`
	Note         string `json:"note,omitempty"`
	Created      int64  `json:"createDateTime"`
	Edited       int64  `json:"editDateTime"`
}

type Issuer interface {
	LockIssuer(context.Context, int64, string) (string, int64, func() error, error)
}

type Store struct {
	Router     datastore.Router
	Handle     datastore.Handle
	Issuer     Issuer
	RuntimeCfg runtimecfg.Reader

	splitIssueMu sync.Mutex
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.Handle.Store()
}

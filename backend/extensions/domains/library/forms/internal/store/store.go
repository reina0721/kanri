package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/config"
	"golang.org/x/crypto/bcrypt"
)

const (
	OwnerID             = "domains.forms"
	colDefinitions      = "forms_definitions"
	colQuestions        = "forms_questions"
	colLogicRules       = "forms_logic_rules"
	colSharePolicies    = "forms_share_policies"
	colSubmissions      = "forms_submissions"
	colGuestUploadGrant = "forms_guest_upload_grants"
	colGuestAttachments = "forms_guest_attachments"
	capPreview          = "preview"
	capEdit             = "edit"
)

// Structural cross-leaf ports (zero cross-leaf Go imports).

type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
}

type definitionDoc struct {
	FormID        string                   `ds:"formId"`
	SpaceID       string                   `ds:"spaceId"`
	NodeID        string                   `ds:"nodeId"`
	Title         string                   `ds:"title"`
	Mode          string                   `ds:"mode"`
	SchemaVersion int                      `ds:"schemaVersion"`
	HeaderConfig  api.FormHeaderConfig     `ds:"headerConfig"`
	Pages         []api.FormPage           `ds:"pages"`
	LinkedBitable *api.LinkedBitableConfig `ds:"linkedBitable,omitempty"`
	UpdatedAt     int64                    `ds:"updatedAt"`
}

type sharePolicyDoc struct {
	FormID                  string             `ds:"formId"`
	SpaceID                 string             `ds:"spaceId"`
	NodeID                  string             `ds:"nodeId"`
	ShareToken              string             `ds:"shareToken"`
	Status                  string             `ds:"status"`
	AccessScope             string             `ds:"accessScope"`
	AccessPasswordHash      string             `ds:"accessPasswordHash,omitempty"`
	MaxSubmissionsTotal     int                `ds:"maxSubmissionsTotal"`
	MaxSubmissionsPerUser   int                `ds:"maxSubmissionsPerUser"`
	OpensAt                 int64              `ds:"opensAt,omitempty"`
	ClosesAt                int64              `ds:"closesAt,omitempty"`
	AllowSubmitterViewOwn   bool               `ds:"allowSubmitterViewOwn"`
	AllowSubmitterEditOwn   bool               `ds:"allowSubmitterEditOwn"`
	RecordSubmitterIdentity bool               `ds:"recordSubmitterIdentity"`
	ThankYouConfig          api.ThankYouConfig `ds:"thankYouConfig"`
	UpdatedAt               int64              `ds:"updatedAt"`
}

type submissionDoc struct {
	SubmissionID       string          `ds:"submissionId"`
	FormID             string          `ds:"formId"`
	SpaceID            string          `ds:"spaceId"`
	NodeID             string          `ds:"nodeId"`
	SubmitterAccountID string         `ds:"submitterAccountId,omitempty"`
	GuestTicket        string         `ds:"guestTicket,omitempty"`
	Answers            map[string]any `ds:"answers"`
	DurationSeconds    int            `ds:"durationSeconds"`
	Version            int64           `ds:"version"`
	SubmittedAt        int64           `ds:"submittedAt"`
	UpdatedAt          int64           `ds:"updatedAt"`
}

type guestUploadGrantDoc struct {
	GrantID      string   `ds:"grantId"`
	FormID       string   `ds:"formId"`
	QuestionID   string   `ds:"questionId"`
	Token        string   `ds:"token"`
	AllowedMIMEs []string `ds:"allowedMimes,omitempty"`
	MaxBytes     int64    `ds:"maxBytes"`
	ExpiresAt    int64    `ds:"expiresAt"`
}

type guestAttachmentDoc struct {
	AttachmentID string `ds:"attachmentId"`
	FormID       string `ds:"formId"`
	QuestionID   string `ds:"questionId"`
	GrantID      string `ds:"grantId"`
	SHA256       string `ds:"sha256"`
	SizeBytes    int64  `ds:"sizeBytes"`
	Name         string `ds:"name"`
	MimeType     string `ds:"mimeType"`
	StorageKey   string `ds:"storageKey"`
	UploadedAt   int64  `ds:"uploadedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colDefinitions, colQuestions, colLogicRules, colSharePolicies, colSubmissions, colGuestUploadGrant, colGuestAttachments},
		Order:       49,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colDefinitions,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_def_id", Keys: []datastore.IndexKey{{Field: "formId"}}, Unique: true},
				{Name: "uniq_forms_def_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
			},
		},
		{
			Collection: colQuestions,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_q_id", Keys: []datastore.IndexKey{{Field: "formId"}, {Field: "questionId"}}, Unique: true},
			},
		},
		{
			Collection: colLogicRules,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_rule_id", Keys: []datastore.IndexKey{{Field: "formId"}, {Field: "ruleId"}}, Unique: true},
			},
		},
		{
			Collection: colSharePolicies,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_policy_form", Keys: []datastore.IndexKey{{Field: "formId"}}, Unique: true},
				{Name: "uniq_forms_policy_token", Keys: []datastore.IndexKey{{Field: "shareToken"}}, Unique: true},
			},
		},
		{
			Collection: colSubmissions,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_sub_id", Keys: []datastore.IndexKey{{Field: "submissionId"}}, Unique: true},
				{Name: "idx_forms_sub_form", Keys: []datastore.IndexKey{{Field: "formId"}, {Field: "submittedAt"}}},
			},
		},
		{
			Collection: colGuestUploadGrant,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_grant_token", Keys: []datastore.IndexKey{{Field: "token"}}, Unique: true},
			},
		},
		{
			Collection: colGuestAttachments,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_forms_att_id", Keys: []datastore.IndexKey{{Field: "attachmentId"}}, Unique: true},
				{Name: "idx_forms_att_form", Keys: []datastore.IndexKey{{Field: "formId"}}},
			},
		},
	}
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func newShareToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type Deps struct {
	Handle       datastore.Handle
	ObjectRouter objectstore.Router
	NodeLookup   NodeLookup
	ACL          ACLEvaluator
	RuntimeCfg   runtimecfg.Reader
	Clock        clock.Source
}

type Store struct {
	handle       datastore.Handle
	objectRouter objectstore.Router
	nodeLookup   NodeLookup
	acl          ACLEvaluator
	runtimeCfg   runtimecfg.Reader
	clock        clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:       d.Handle,
		objectRouter: d.ObjectRouter,
		nodeLookup:   d.NodeLookup,
		acl:          d.ACL,
		runtimeCfg:   d.RuntimeCfg,
		clock:        d.Clock,
	}
}

var _ api.Store = (*Store)(nil)

func (s *Store) PublicRateLimitPerMinute(ctx context.Context) int {
	return cfgpkg.Load(ctx, s.runtimeCfg).PublicRateLimitPerMinute
}

func (s *Store) nowMs(now int64) int64 {
	if now > 0 {
		return now
	}
	if s.clock != nil {
		return s.clock.Now().UTC().UnixMilli()
	}
	return time.Now().UTC().UnixMilli()
}

func (s *Store) authorizeNode(ctx context.Context, spaceID, nodeID string, actor api.Actor, reqCap string) error {
	var ancestors []string
	if s.nodeLookup != nil {
		meta, err := s.nodeLookup.LookupNode(ctx, spaceID, nodeID)
		if err != nil {
			return err
		}
		if !meta.Exists {
			return api.ErrNotFound
		}
		ancestors = meta.AncestorIDs
	}
	if actor.SuperAdmin || s.acl == nil {
		return nil
	}
	dec, err := s.acl.Evaluate(ctx, EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   actor.AccountID,
		SuperAdmin:  false,
	})
	if err != nil {
		return err
	}
	if !slices.Contains(dec.Capabilities, reqCap) {
		return api.ErrForbidden
	}
	return nil
}

func (s *Store) ensureForm(ctx context.Context, st datastore.Store, spaceID, nodeID string, now int64) (definitionDoc, sharePolicyDoc, error) {
	var def definitionDoc
	found, err := st.Collection(colDefinitions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&def,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return definitionDoc{}, sharePolicyDoc{}, err
	}
	if !found {
		def = definitionDoc{
			FormID:        newID("frm"),
			SpaceID:       spaceID,
			NodeID:        nodeID,
			Title:         "Untitled Form",
			Mode:          string(api.FormModeSurvey),
			SchemaVersion: 1,
			Pages:         []api.FormPage{{PageID: "page_1", Title: "Page 1", OrderIndex: 0}},
			UpdatedAt:     now,
		}
		if err := st.Collection(colDefinitions).Insert(ctx, def); err != nil {
			return definitionDoc{}, sharePolicyDoc{}, err
		}
	}
	var pol sharePolicyDoc
	pFound, err := st.Collection(colSharePolicies).FindOne(
		ctx,
		datastore.Eq("formId", def.FormID),
		&pol,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return definitionDoc{}, sharePolicyDoc{}, err
	}
	if !pFound {
		pol = sharePolicyDoc{
			FormID:                  def.FormID,
			SpaceID:                 spaceID,
			NodeID:                  nodeID,
			ShareToken:              newShareToken(),
			Status:                  "draft",
			AccessScope:             "org_authenticated",
			RecordSubmitterIdentity: true,
			UpdatedAt:               now,
		}
		if err := st.Collection(colSharePolicies).Insert(ctx, pol); err != nil {
			return definitionDoc{}, sharePolicyDoc{}, err
		}
	}
	return def, pol, nil
}

func (s *Store) hydrateFormDefinition(ctx context.Context, st datastore.Store, def definitionDoc) api.FormDefinition {
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	rules, _ := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())
	return api.FormDefinition{
		FormID:        def.FormID,
		SpaceID:       def.SpaceID,
		NodeID:        def.NodeID,
		Title:         def.Title,
		Mode:          api.FormMode(def.Mode),
		SchemaVersion: def.SchemaVersion,
		HeaderConfig:  def.HeaderConfig,
		Pages:         def.Pages,
		LinkedBitable: def.LinkedBitable,
		Questions:     qs,
		LogicRules:    rules,
		UpdatedAt:     def.UpdatedAt,
	}
}

func (s *Store) GetForm(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.FormDefinition, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.FormDefinition{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormDefinition{}, err
	}
	def, _, err := s.ensureForm(ctx, st, spaceID, nodeID, s.nowMs(0))
	if err != nil {
		return api.FormDefinition{}, err
	}
	return s.hydrateFormDefinition(ctx, st, def), nil
}

func (s *Store) SaveForm(ctx context.Context, spaceID, nodeID string, in api.FormDefinition, actor api.Actor, now int64) (api.FormDefinition, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.FormDefinition{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(in.Questions) > cfg.MaxQuestionsPerForm {
		return api.FormDefinition{}, api.ErrInvalidInput
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormDefinition{}, err
	}
	ts := s.nowMs(now)
	def, _, err := s.ensureForm(ctx, st, spaceID, nodeID, ts)
	if err != nil {
		return api.FormDefinition{}, err
	}
	if in.BaseSchemaVersion > 0 && def.SchemaVersion > 0 && in.BaseSchemaVersion != int64(def.SchemaVersion) {
		return api.FormDefinition{}, api.VersionConflictError{
			ExpectedSchemaVersion: in.BaseSchemaVersion,
			CurrentSchemaVersion:  int64(def.SchemaVersion),
			CurrentDefinition:     s.hydrateFormDefinition(ctx, st, def),
		}
	}
	mode := in.Mode
	if mode == "" {
		mode = api.FormModeSurvey
	}
	if mode != api.FormModeSurvey && mode != api.FormModeIntake {
		return api.FormDefinition{}, api.ErrInvalidInput
	}
	pages := in.Pages
	if len(pages) == 0 {
		pages = []api.FormPage{{PageID: "page_1", Title: "Page 1", OrderIndex: 0}}
	}
	casConflict := false
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		filter := datastore.Eq("formId", def.FormID)
		if in.BaseSchemaVersion > 0 {
			filter = datastore.And(filter, datastore.Eq("schemaVersion", def.SchemaVersion))
		}
		matched, err := st.Collection(colDefinitions).UpdateOne(
			txCtx,
			filter,
			datastore.NewUpdate().
				Set("title", strings.TrimSpace(in.Title)).
				Set("mode", string(mode)).
				Set("schemaVersion", def.SchemaVersion+1).
				Set("headerConfig", in.HeaderConfig).
				Set("pages", pages).
				Set("linkedBitable", in.LinkedBitable).
				Set("updatedAt", ts),
		)
		if err != nil {
			return err
		}
		if matched == 0 && in.BaseSchemaVersion > 0 {
			casConflict = true
			return api.ErrConflict
		}
		if _, err := st.Collection(colQuestions).DeleteMany(txCtx, datastore.Eq("formId", def.FormID)); err != nil {
			return err
		}
		for i, q := range in.Questions {
			q.FormID = def.FormID
			if strings.TrimSpace(q.QuestionID) == "" {
				q.QuestionID = newID("q")
			}
			q.OrderIndex = i
			if err := st.Collection(colQuestions).Insert(txCtx, q); err != nil {
				return err
			}
		}
		if _, err := st.Collection(colLogicRules).DeleteMany(txCtx, datastore.Eq("formId", def.FormID)); err != nil {
			return err
		}
		for _, r := range in.LogicRules {
			r.FormID = def.FormID
			if strings.TrimSpace(r.RuleID) == "" {
				r.RuleID = newID("rule")
			}
			if err := st.Collection(colLogicRules).Insert(txCtx, r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if casConflict {
			var cur definitionDoc
			if found, fErr := st.Collection(colDefinitions).FindOne(ctx, datastore.Eq("formId", def.FormID), &cur, datastore.WithOnePrimaryRead()); fErr == nil && found {
				return api.FormDefinition{}, api.VersionConflictError{
					ExpectedSchemaVersion: in.BaseSchemaVersion,
					CurrentSchemaVersion:  int64(cur.SchemaVersion),
					CurrentDefinition:     s.hydrateFormDefinition(ctx, st, cur),
				}
			}
		}
		return api.FormDefinition{}, err
	}
	return s.GetForm(ctx, spaceID, nodeID, actor)
}

func toPolicyView(p sharePolicyDoc) api.FormSharePolicy {
	return api.FormSharePolicy{
		FormID:                  p.FormID,
		SpaceID:                 p.SpaceID,
		NodeID:                  p.NodeID,
		ShareToken:              p.ShareToken,
		Status:                  p.Status,
		AccessScope:             p.AccessScope,
		HasPassword:             p.AccessPasswordHash != "",
		MaxSubmissionsTotal:     p.MaxSubmissionsTotal,
		MaxSubmissionsPerUser:   p.MaxSubmissionsPerUser,
		OpensAt:                 p.OpensAt,
		ClosesAt:                p.ClosesAt,
		AllowSubmitterViewOwn:   p.AllowSubmitterViewOwn,
		AllowSubmitterEditOwn:   p.AllowSubmitterEditOwn,
		RecordSubmitterIdentity: p.RecordSubmitterIdentity,
		ThankYouConfig:          p.ThankYouConfig,
		UpdatedAt:               p.UpdatedAt,
	}
}

func (s *Store) GetPolicy(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.FormSharePolicy, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.FormSharePolicy{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	_, pol, err := s.ensureForm(ctx, st, spaceID, nodeID, s.nowMs(0))
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	return toPolicyView(pol), nil
}

func (s *Store) UpdatePolicy(ctx context.Context, spaceID, nodeID string, patch api.UpdatePolicyInput, actor api.Actor, now int64) (api.FormSharePolicy, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.FormSharePolicy{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	ts := s.nowMs(now)
	_, pol, err := s.ensureForm(ctx, st, spaceID, nodeID, ts)
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	upd := datastore.NewUpdate().Set("updatedAt", ts)
	if patch.Status != nil {
		switch *patch.Status {
		case "draft", "collecting", "paused", "closed":
			upd = upd.Set("status", *patch.Status)
		default:
			return api.FormSharePolicy{}, api.ErrInvalidInput
		}
	}
	if patch.AccessScope != nil {
		switch *patch.AccessScope {
		case "org_authenticated", "org_scoped_teams_roles":
			upd = upd.Set("accessScope", *patch.AccessScope)
		case "public_anonymous":
			cfg := cfgpkg.Load(ctx, s.runtimeCfg)
			if !cfg.AllowPublicAnonymous {
				return api.FormSharePolicy{}, api.ErrForbidden
			}
			upd = upd.Set("accessScope", *patch.AccessScope)
		default:
			return api.FormSharePolicy{}, api.ErrInvalidInput
		}
	}
	effectiveOpensAt := pol.OpensAt
	if patch.OpensAt != nil {
		effectiveOpensAt = *patch.OpensAt
	}
	effectiveClosesAt := pol.ClosesAt
	if patch.ClosesAt != nil {
		effectiveClosesAt = *patch.ClosesAt
	}
	if effectiveOpensAt > 0 && effectiveClosesAt > 0 && effectiveClosesAt <= effectiveOpensAt {
		return api.FormSharePolicy{}, api.ErrInvalidInput
	}
	if patch.ClearPassword {
		upd = upd.Set("accessPasswordHash", "")
	} else if patch.AccessPassword != nil && strings.TrimSpace(*patch.AccessPassword) != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(*patch.AccessPassword), bcrypt.DefaultCost)
		if err != nil {
			return api.FormSharePolicy{}, err
		}
		upd = upd.Set("accessPasswordHash", string(hash))
	}
	if patch.MaxSubmissionsTotal != nil {
		upd = upd.Set("maxSubmissionsTotal", max(*patch.MaxSubmissionsTotal, 0))
	}
	if patch.MaxSubmissionsPerUser != nil {
		upd = upd.Set("maxSubmissionsPerUser", max(*patch.MaxSubmissionsPerUser, 0))
	}
	if patch.OpensAt != nil {
		upd = upd.Set("opensAt", *patch.OpensAt)
	}
	if patch.ClosesAt != nil {
		upd = upd.Set("closesAt", *patch.ClosesAt)
	}
	if patch.AllowSubmitterViewOwn != nil {
		upd = upd.Set("allowSubmitterViewOwn", *patch.AllowSubmitterViewOwn)
	}
	if patch.AllowSubmitterEditOwn != nil {
		upd = upd.Set("allowSubmitterEditOwn", *patch.AllowSubmitterEditOwn)
	}
	if patch.RecordSubmitterIdentity != nil {
		upd = upd.Set("recordSubmitterIdentity", *patch.RecordSubmitterIdentity)
	}
	if patch.ThankYouConfig != nil {
		upd = upd.Set("thankYouConfig", *patch.ThankYouConfig)
	}
	var updated sharePolicyDoc
	found, err := st.Collection(colSharePolicies).FindOneAndUpdate(ctx, datastore.Eq("formId", pol.FormID), upd, &updated, datastore.WithReturnAfter(true))
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	if !found {
		return api.FormSharePolicy{}, api.ErrNotFound
	}
	return toPolicyView(updated), nil
}

func (s *Store) RegenerateShareToken(ctx context.Context, spaceID, nodeID string, actor api.Actor, now int64) (api.FormSharePolicy, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.FormSharePolicy{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	ts := s.nowMs(now)
	_, pol, err := s.ensureForm(ctx, st, spaceID, nodeID, ts)
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	var updated sharePolicyDoc
	found, err := st.Collection(colSharePolicies).FindOneAndUpdate(
		ctx,
		datastore.Eq("formId", pol.FormID),
		datastore.NewUpdate().Set("shareToken", newShareToken()).Set("updatedAt", ts),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil || !found {
		return api.FormSharePolicy{}, api.ErrNotFound
	}
	return toPolicyView(updated), nil
}

func (s *Store) computeEffectiveState(ctx context.Context, st datastore.Store, pol sharePolicyDoc, now int64) (string, error) {
	switch pol.Status {
	case "draft":
		return "draft", nil
	case "paused":
		return "paused", nil
	case "closed":
		return "closed", nil
	case "collecting":
		if pol.OpensAt > 0 && now < pol.OpensAt {
			return "scheduled", nil
		}
		if pol.ClosesAt > 0 && now > pol.ClosesAt {
			return "expired", nil
		}
		if pol.MaxSubmissionsTotal > 0 {
			total, err := st.Collection(colSubmissions).Count(ctx, datastore.Eq("formId", pol.FormID))
			if err != nil {
				return "", err
			}
			if int(total) >= pol.MaxSubmissionsTotal {
				return "quota_full", nil
			}
		}
		return "accepting", nil
	default:
		return "closed", nil
	}
}

func (s *Store) enforcePublicAccessScope(ctx context.Context, pol sharePolicyDoc, actor *api.Actor) error {
	if pol.AccessScope == "public_anonymous" {
		return nil
	}
	if actor == nil || actor.AccountID == "" {
		return api.ErrForbidden
	}
	if pol.AccessScope == "org_scoped_teams_roles" {
		return s.authorizeNode(ctx, pol.SpaceID, pol.NodeID, *actor, capPreview)
	}
	return nil
}

func (s *Store) loadPublicPolicyAndDef(ctx context.Context, shareToken, password string, actor *api.Actor, requireCollecting bool, now int64) (definitionDoc, sharePolicyDoc, error) {
	st, err := s.handle.Store()
	if err != nil {
		return definitionDoc{}, sharePolicyDoc{}, err
	}
	var pol sharePolicyDoc
	found, err := st.Collection(colSharePolicies).FindOne(ctx, datastore.Eq("shareToken", strings.TrimSpace(shareToken)), &pol, datastore.WithOnePrimaryRead())
	if err != nil {
		return definitionDoc{}, sharePolicyDoc{}, err
	}
	if !found {
		return definitionDoc{}, sharePolicyDoc{}, api.ErrNotFound
	}
	if err := s.enforcePublicAccessScope(ctx, pol, actor); err != nil {
		return definitionDoc{}, sharePolicyDoc{}, err
	}
	if requireCollecting {
		if pol.Status != "collecting" {
			return definitionDoc{}, sharePolicyDoc{}, api.ErrFormClosed
		}
		if pol.OpensAt > 0 && now < pol.OpensAt {
			return definitionDoc{}, sharePolicyDoc{}, api.ErrFormClosed
		}
		if pol.ClosesAt > 0 && now > pol.ClosesAt {
			return definitionDoc{}, sharePolicyDoc{}, api.ErrFormClosed
		}
	}
	if pol.AccessPasswordHash != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(pol.AccessPasswordHash), []byte(password)); err != nil {
			return definitionDoc{}, sharePolicyDoc{}, api.ErrInvalidPassword
		}
	}
	var def definitionDoc
	dFound, err := st.Collection(colDefinitions).FindOne(ctx, datastore.Eq("formId", pol.FormID), &def, datastore.WithOnePrimaryRead())
	if err != nil || !dFound {
		return definitionDoc{}, sharePolicyDoc{}, api.ErrNotFound
	}
	return def, pol, nil
}

func (s *Store) GetPublicForm(ctx context.Context, shareToken, password string, preview bool, actor *api.Actor) (api.PublicFormView, error) {
	st, err := s.handle.Store()
	if err != nil {
		return api.PublicFormView{}, err
	}
	var pol sharePolicyDoc
	found, err := st.Collection(colSharePolicies).FindOne(ctx, datastore.Eq("shareToken", strings.TrimSpace(shareToken)), &pol, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.PublicFormView{}, err
	}
	if !found {
		return api.PublicFormView{}, api.ErrNotFound
	}
	var def definitionDoc
	dFound, err := st.Collection(colDefinitions).FindOne(ctx, datastore.Eq("formId", pol.FormID), &def, datastore.WithOnePrimaryRead())
	if err != nil || !dFound {
		return api.PublicFormView{}, api.ErrNotFound
	}
	now := s.nowMs(0)
	effectiveState, err := s.computeEffectiveState(ctx, st, pol, now)
	if err != nil {
		return api.PublicFormView{}, err
	}

	if preview {
		if actor == nil || actor.AccountID == "" {
			return api.PublicFormView{}, api.ErrForbidden
		}
		if err := s.authorizeNode(ctx, pol.SpaceID, pol.NodeID, *actor, capPreview); err != nil {
			return api.PublicFormView{}, err
		}
		qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
		rules, _ := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())
		return api.PublicFormView{
			FormID:                def.FormID,
			Title:                 def.Title,
			Mode:                  api.FormMode(def.Mode),
			Status:                pol.Status,
			EffectiveState:        effectiveState,
			IsPreview:             true,
			AccessScope:           pol.AccessScope,
			RequiresPass:          pol.AccessPasswordHash != "",
			OpensAt:               pol.OpensAt,
			ClosesAt:              pol.ClosesAt,
			AllowSubmitterViewOwn: pol.AllowSubmitterViewOwn,
			AllowSubmitterEditOwn: pol.AllowSubmitterEditOwn,
			MaxSubmissionsTotal:   pol.MaxSubmissionsTotal,
			MaxSubmissionsPerUser: pol.MaxSubmissionsPerUser,
			HeaderConfig:          def.HeaderConfig,
			Pages:                 def.Pages,
			Questions:             qs,
			LogicRules:            rules,
			ThankYou:              pol.ThankYouConfig,
		}, nil
	}

	if err := s.enforcePublicAccessScope(ctx, pol, actor); err != nil {
		return api.PublicFormView{}, err
	}
	if effectiveState != "accepting" {
		return api.PublicFormView{
			FormID:                def.FormID,
			Title:                 def.Title,
			Mode:                  api.FormMode(def.Mode),
			Status:                pol.Status,
			EffectiveState:        effectiveState,
			IsPreview:             false,
			AccessScope:           pol.AccessScope,
			RequiresPass:          pol.AccessPasswordHash != "",
			OpensAt:               pol.OpensAt,
			ClosesAt:              pol.ClosesAt,
			AllowSubmitterViewOwn: pol.AllowSubmitterViewOwn,
			AllowSubmitterEditOwn: pol.AllowSubmitterEditOwn,
			MaxSubmissionsTotal:   pol.MaxSubmissionsTotal,
			MaxSubmissionsPerUser: pol.MaxSubmissionsPerUser,
			HeaderConfig:          def.HeaderConfig,
			Pages:                 []api.FormPage{},
			Questions:             []api.FormQuestion{},
			LogicRules:            []api.FormLogicRule{},
			ThankYou:              pol.ThankYouConfig,
		}, nil
	}
	if pol.AccessPasswordHash != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(pol.AccessPasswordHash), []byte(password)); err != nil {
			return api.PublicFormView{}, api.ErrInvalidPassword
		}
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	rules, _ := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())
	return api.PublicFormView{
		FormID:                def.FormID,
		Title:                 def.Title,
		Mode:                  api.FormMode(def.Mode),
		Status:                pol.Status,
		EffectiveState:        effectiveState,
		IsPreview:             false,
		AccessScope:           pol.AccessScope,
		RequiresPass:          pol.AccessPasswordHash != "",
		OpensAt:               pol.OpensAt,
		ClosesAt:              pol.ClosesAt,
		AllowSubmitterViewOwn: pol.AllowSubmitterViewOwn,
		AllowSubmitterEditOwn: pol.AllowSubmitterEditOwn,
		MaxSubmissionsTotal:   pol.MaxSubmissionsTotal,
		MaxSubmissionsPerUser: pol.MaxSubmissionsPerUser,
		HeaderConfig:          def.HeaderConfig,
		Pages:                 def.Pages,
		Questions:             qs,
		LogicRules:            rules,
		ThankYou:              pol.ThankYouConfig,
	}, nil
}

func isAnswerEmpty(val any) bool {
	if val == nil {
		return true
	}
	switch tv := val.(type) {
	case string:
		return strings.TrimSpace(tv) == ""
	case []any:
		return len(tv) == 0
	case []string:
		return len(tv) == 0
	case map[string]any:
		return len(tv) == 0
	default:
		return false
	}
}

func (s *Store) validateRequiredAnswers(ctx context.Context, st datastore.Store, formID string, answers map[string]any) error {
	qs, err := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", formID), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	rules, err := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", formID), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	conditionallyShown := make(map[string]struct{})
	for _, r := range rules {
		for _, a := range r.Actions {
			if a.Type == "show_question" && a.TargetID != "" {
				conditionallyShown[a.TargetID] = struct{}{}
			}
		}
	}
	for _, q := range qs {
		if !q.Required || q.Type == api.QSectionDivider {
			continue
		}
		if _, conditional := conditionallyShown[q.QuestionID]; conditional {
			continue
		}
		if isAnswerEmpty(answers[q.QuestionID]) {
			return api.ErrInvalidInput
		}
	}
	return nil
}

func (s *Store) SubmitPublicForm(ctx context.Context, shareToken, password, guestTicket string, answers map[string]any, durationSec int, actor *api.Actor, now int64) (api.FormSubmission, error) {
	ts := s.nowMs(now)
	def, pol, err := s.loadPublicPolicyAndDef(ctx, shareToken, password, actor, true, ts)
	if err != nil {
		return api.FormSubmission{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSubmission{}, err
	}
	if pol.MaxSubmissionsTotal > 0 {
		total, err := st.Collection(colSubmissions).Count(ctx, datastore.Eq("formId", def.FormID))
		if err != nil {
			return api.FormSubmission{}, err
		}
		if int(total) >= pol.MaxSubmissionsTotal {
			return api.FormSubmission{}, api.ErrSubmissionLimit
		}
	}
	submitterID := ""
	if actor != nil && actor.AccountID != "" && pol.RecordSubmitterIdentity && pol.AccessScope != "public_anonymous" {
		submitterID = actor.AccountID
	}
	if pol.MaxSubmissionsPerUser > 0 {
		if submitterID != "" {
			cnt, err := st.Collection(colSubmissions).Count(ctx, datastore.And(datastore.Eq("formId", def.FormID), datastore.Eq("submitterAccountId", submitterID)))
			if err != nil {
				return api.FormSubmission{}, err
			}
			if int(cnt) >= pol.MaxSubmissionsPerUser {
				return api.FormSubmission{}, api.ErrSubmissionLimit
			}
		} else if strings.TrimSpace(guestTicket) != "" {
			cnt, err := st.Collection(colSubmissions).Count(ctx, datastore.And(datastore.Eq("formId", def.FormID), datastore.Eq("guestTicket", guestTicket)))
			if err != nil {
				return api.FormSubmission{}, err
			}
			if int(cnt) >= pol.MaxSubmissionsPerUser {
				return api.FormSubmission{}, api.ErrSubmissionLimit
			}
		}
	}
	if answers == nil {
		answers = map[string]any{}
	}
	if err := s.validateRequiredAnswers(ctx, st, def.FormID, answers); err != nil {
		return api.FormSubmission{}, err
	}
	doc := submissionDoc{
		SubmissionID:       newID("sub"),
		FormID:             def.FormID,
		SpaceID:            def.SpaceID,
		NodeID:             def.NodeID,
		SubmitterAccountID: submitterID,
		GuestTicket:        strings.TrimSpace(guestTicket),
		Answers:            answers,
		DurationSeconds:    max(durationSec, 0),
		Version:            1,
		SubmittedAt:        ts,
		UpdatedAt:          ts,
	}
	if err := st.Collection(colSubmissions).Insert(ctx, doc); err != nil {
		return api.FormSubmission{}, err
	}
	return toSubmissionView(doc), nil
}

func toSubmissionView(d submissionDoc) api.FormSubmission {
	return api.FormSubmission{
		SubmissionID:       d.SubmissionID,
		FormID:             d.FormID,
		SpaceID:            d.SpaceID,
		NodeID:             d.NodeID,
		SubmitterAccountID: d.SubmitterAccountID,
		Answers:            d.Answers,
		DurationSeconds:    d.DurationSeconds,
		Version:            d.Version,
		SubmittedAt:        d.SubmittedAt,
		UpdatedAt:          d.UpdatedAt,
	}
}

func (s *Store) ListMyPublicSubmissions(ctx context.Context, shareToken, password string, actor api.Actor) ([]api.FormSubmission, error) {
	if actor.AccountID == "" {
		return nil, api.ErrForbidden
	}
	def, pol, err := s.loadPublicPolicyAndDef(ctx, shareToken, password, &actor, false, s.nowMs(0))
	if err != nil {
		return nil, err
	}
	if !pol.AllowSubmitterViewOwn {
		return nil, api.ErrForbidden
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[submissionDoc](
		ctx,
		st.Collection(colSubmissions),
		datastore.And(datastore.Eq("formId", def.FormID), datastore.Eq("submitterAccountId", actor.AccountID)),
		datastore.WithSort(datastore.Desc("submittedAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.FormSubmission, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSubmissionView(r))
	}
	return out, nil
}

func (s *Store) IssueGuestUploadGrant(ctx context.Context, shareToken, password, questionID string, actor *api.Actor, now int64) (api.GuestUploadGrant, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.GuestAttachmentsEnabled {
		return api.GuestUploadGrant{}, api.ErrUploadGrantDenied
	}
	ts := s.nowMs(now)
	def, _, err := s.loadPublicPolicyAndDef(ctx, shareToken, password, actor, true, ts)
	if err != nil {
		return api.GuestUploadGrant{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.GuestUploadGrant{}, err
	}
	var q api.FormQuestion
	found, err := st.Collection(colQuestions).FindOne(
		ctx,
		datastore.And(datastore.Eq("formId", def.FormID), datastore.Eq("questionId", strings.TrimSpace(questionID))),
		&q,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found || q.Type != api.QAttachment {
		return api.GuestUploadGrant{}, api.ErrUploadGrantDenied
	}
	maxBytes := cfg.GuestMaxAttachmentBytes
	if q.Validation.MaxFileBytes > 0 && q.Validation.MaxFileBytes < maxBytes {
		maxBytes = q.Validation.MaxFileBytes
	}
	doc := guestUploadGrantDoc{
		GrantID:      newID("gug"),
		FormID:       def.FormID,
		QuestionID:   q.QuestionID,
		Token:        newShareToken(),
		AllowedMIMEs: q.Validation.AllowedMIMEs,
		MaxBytes:     maxBytes,
		ExpiresAt:    ts + int64(15*time.Minute/time.Millisecond),
	}
	if err := st.Collection(colGuestUploadGrant).Insert(ctx, doc); err != nil {
		return api.GuestUploadGrant{}, err
	}
	return api.GuestUploadGrant{
		GrantID:      doc.GrantID,
		FormID:       doc.FormID,
		QuestionID:   doc.QuestionID,
		Token:        doc.Token,
		AllowedMIMEs: doc.AllowedMIMEs,
		MaxBytes:     doc.MaxBytes,
		ExpiresAt:    doc.ExpiresAt,
	}, nil
}

func mimeAllowed(mimeType string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	normalized := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	for _, pat := range allowed {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" || p == "*/*" {
			return true
		}
		if strings.HasSuffix(p, "/*") {
			if strings.HasPrefix(normalized, strings.TrimSuffix(p, "*")) {
				return true
			}
		} else if normalized == p {
			return true
		}
	}
	return false
}

func (s *Store) UploadGuestAttachment(ctx context.Context, shareToken, grantToken, fileName, mimeType string, body io.Reader, sizeBytes int64, now int64) (api.GuestAttachmentUploadResult, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.GuestAttachmentsEnabled {
		return api.GuestAttachmentUploadResult{}, api.ErrUploadGrantDenied
	}
	if strings.TrimSpace(grantToken) == "" || body == nil {
		return api.GuestAttachmentUploadResult{}, api.ErrUploadGrantDenied
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.GuestAttachmentUploadResult{}, err
	}
	var pol sharePolicyDoc
	pFound, err := st.Collection(colSharePolicies).FindOne(ctx, datastore.Eq("shareToken", strings.TrimSpace(shareToken)), &pol, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.GuestAttachmentUploadResult{}, err
	}
	if !pFound {
		return api.GuestAttachmentUploadResult{}, api.ErrNotFound
	}
	var grant guestUploadGrantDoc
	gFound, err := st.Collection(colGuestUploadGrant).FindOne(
		ctx,
		datastore.And(datastore.Eq("formId", pol.FormID), datastore.Eq("token", strings.TrimSpace(grantToken))),
		&grant,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.GuestAttachmentUploadResult{}, err
	}
	if !gFound {
		return api.GuestAttachmentUploadResult{}, api.ErrUploadGrantDenied
	}
	ts := s.nowMs(now)
	if grant.ExpiresAt > 0 && ts > grant.ExpiresAt {
		return api.GuestAttachmentUploadResult{}, api.ErrUploadGrantDenied
	}
	maxBytes := grant.MaxBytes
	if maxBytes <= 0 || maxBytes > cfg.GuestMaxAttachmentBytes {
		maxBytes = cfg.GuestMaxAttachmentBytes
	}
	if sizeBytes > 0 && sizeBytes > maxBytes {
		return api.GuestAttachmentUploadResult{}, api.ErrInvalidInput
	}
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return api.GuestAttachmentUploadResult{}, err
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return api.GuestAttachmentUploadResult{}, api.ErrInvalidInput
	}
	resolvedMime := strings.TrimSpace(mimeType)
	if resolvedMime == "" || resolvedMime == "application/octet-stream" {
		resolvedMime = http.DetectContentType(data)
	}
	if !mimeAllowed(resolvedMime, grant.AllowedMIMEs) {
		return api.GuestAttachmentUploadResult{}, api.ErrUploadGrantDenied
	}
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	storageKey := fmt.Sprintf("forms/%s/%s/%s", pol.FormID, grant.QuestionID, shaHex)
	if s.objectRouter != nil {
		if objStore, oErr := s.objectRouter.For(OwnerID); oErr == nil && objStore != nil {
			if _, pErr := objStore.PutObject(ctx, objectstore.PutInput{
				Key:         storageKey,
				Body:        bytes.NewReader(data),
				Size:        int64(len(data)),
				ContentType: resolvedMime,
			}); pErr != nil {
				return api.GuestAttachmentUploadResult{}, pErr
			}
		}
	}
	cleanName := filepath.Base(strings.TrimSpace(fileName))
	if cleanName == "" || cleanName == "." || cleanName == string(filepath.Separator) {
		cleanName = shaHex[:12]
	}
	attDoc := guestAttachmentDoc{
		AttachmentID: newID("att"),
		FormID:       pol.FormID,
		QuestionID:   grant.QuestionID,
		GrantID:      grant.GrantID,
		SHA256:       shaHex,
		SizeBytes:    int64(len(data)),
		Name:         cleanName,
		MimeType:     resolvedMime,
		StorageKey:   storageKey,
		UploadedAt:   ts,
	}
	if err := st.Collection(colGuestAttachments).Insert(ctx, attDoc); err != nil {
		return api.GuestAttachmentUploadResult{}, err
	}
	return api.GuestAttachmentUploadResult{
		SHA256:     shaHex,
		SizeBytes:  int64(len(data)),
		Name:       cleanName,
		MimeType:   resolvedMime,
		StorageKey: storageKey,
	}, nil
}

func (s *Store) ListSubmissions(ctx context.Context, spaceID, nodeID string, actor api.Actor, page, pageSize int) ([]api.FormSubmission, int64, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, 0, err
	}
	def, _, err := s.ensureForm(ctx, st, spaceID, nodeID, s.nowMs(0))
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.Eq("formId", def.FormID)
	total, err := st.Collection(colSubmissions).Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	rows, err := datastore.FindAll[submissionDoc](
		ctx,
		st.Collection(colSubmissions),
		filter,
		datastore.WithSort(datastore.Desc("submittedAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.FormSubmission, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSubmissionView(r))
	}
	return out, total, nil
}

func escapeCSVFormula(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

func (s *Store) ExportSubmissionsCSV(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]byte, string, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, "", err
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, "", err
	}
	def, _, err := s.ensureForm(ctx, st, spaceID, nodeID, s.nowMs(0))
	if err != nil {
		return nil, "", err
	}
	qs, err := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	if err != nil {
		return nil, "", err
	}
	subs, err := datastore.FindAll[submissionDoc](ctx, st.Collection(colSubmissions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Desc("submittedAt")), datastore.WithPrimaryRead())
	if err != nil {
		return nil, "", err
	}

	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	header := []string{"submissionId", "submittedAt"}
	for _, q := range qs {
		header = append(header, escapeCSVFormula(q.Title))
	}
	if err := cw.Write(header); err != nil {
		return nil, "", err
	}
	for _, sub := range subs {
		row := []string{sub.SubmissionID, fmt.Sprintf("%d", sub.SubmittedAt)}
		for _, q := range qs {
			val := sub.Answers[q.QuestionID]
			switch tv := val.(type) {
			case string:
				row = append(row, escapeCSVFormula(tv))
			case nil:
				row = append(row, "")
			default:
				raw, _ := json.Marshal(tv)
				row = append(row, escapeCSVFormula(string(raw)))
			}
		}
		if err := cw.Write(row); err != nil {
			return nil, "", err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, "", err
	}
	fileName := strings.TrimSpace(def.Title)
	if fileName == "" {
		fileName = def.FormID
	}
	fileName = strings.ReplaceAll(fileName, "/", "_") + "_submissions.csv"
	return csvBuf.Bytes(), fileName, nil
}

func (s *Store) DeleteSubmission(ctx context.Context, spaceID, nodeID, submissionID string, actor api.Actor) error {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.handle.Store()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colSubmissions).DeleteOne(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("submissionId", submissionID)))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) GetAnalytics(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.FormAnalytics, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.FormAnalytics{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormAnalytics{}, err
	}
	def, _, err := s.ensureForm(ctx, st, spaceID, nodeID, s.nowMs(0))
	if err != nil {
		return api.FormAnalytics{}, err
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	subs, _ := datastore.FindAll[submissionDoc](ctx, st.Collection(colSubmissions), datastore.Eq("formId", def.FormID), datastore.WithLimit(2000), datastore.WithPrimaryRead())
	out := api.FormAnalytics{
		FormID:           def.FormID,
		TotalSubmissions: int64(len(subs)),
		Questions:        make([]api.QuestionAnalytics, 0, len(qs)),
	}
	var totalDur int64
	for _, sub := range subs {
		totalDur += int64(sub.DurationSeconds)
	}
	if len(subs) > 0 {
		out.AverageDurationSec = float64(totalDur) / float64(len(subs))
	}
	for _, q := range qs {
		qa := api.QuestionAnalytics{
			QuestionID:   q.QuestionID,
			Title:        q.Title,
			Type:         q.Type,
			OptionCounts: map[string]int{},
		}
		var numSum float64
		var numCnt, promoters, detractors int64
		for _, sub := range subs {
			val, ok := sub.Answers[q.QuestionID]
			if !ok || val == nil || val == "" {
				continue
			}
			qa.AnsweredCount++
			switch tv := val.(type) {
			case string:
				qa.OptionCounts[tv]++
			case []any:
				for _, item := range tv {
					if str, ok := item.(string); ok {
						qa.OptionCounts[str]++
					}
				}
			case float64:
				numSum += tv
				numCnt++
				if q.Type == api.QNPS {
					if tv >= 9 {
						promoters++
					} else if tv <= 6 {
						detractors++
					}
				}
			}
		}
		if numCnt > 0 {
			avg := numSum / float64(numCnt)
			qa.AverageNumber = &avg
			if q.Type == api.QNPS {
				nps := (float64(promoters-detractors) / float64(numCnt)) * 100
				qa.NPSScore = &nps
			}
		}
		out.Questions = append(out.Questions, qa)
	}
	return out, nil
}

func loadDefinitionsByFormID(ctx context.Context, st datastore.Store, pols []sharePolicyDoc) (map[string]definitionDoc, error) {
	byID := make(map[string]definitionDoc, len(pols))
	if len(pols) == 0 {
		return byID, nil
	}
	formIDs := make([]string, 0, len(pols))
	for _, p := range pols {
		formIDs = append(formIDs, p.FormID)
	}
	defs, err := datastore.FindAll[definitionDoc](
		ctx,
		st.Collection(colDefinitions),
		datastore.In("formId", formIDs...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		byID[d.FormID] = d
	}
	return byID, nil
}

func matchesAdminFormQuery(needle string, p sharePolicyDoc, def definitionDoc) bool {
	if strings.Contains(strings.ToLower(def.Title), needle) ||
		strings.Contains(strings.ToLower(def.HeaderConfig.Intro), needle) ||
		strings.Contains(strings.ToLower(p.ShareToken), needle) ||
		strings.Contains(strings.ToLower(p.FormID), needle) ||
		strings.Contains(strings.ToLower(p.NodeID), needle) {
		return true
	}
	for _, pg := range def.Pages {
		if strings.Contains(strings.ToLower(pg.Description), needle) {
			return true
		}
	}
	return false
}

func (s *Store) AdminListForms(ctx context.Context, in api.AdminListFormsFilter) (api.AdminListFormsResult, error) {
	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = 50
	} else if pageSize > 200 {
		pageSize = 200
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.AdminListFormsResult{}, err
	}
	var filters []datastore.Filter
	if spaceID := strings.TrimSpace(in.SpaceID); spaceID != "" {
		filters = append(filters, datastore.Eq("spaceId", spaceID))
	}
	if status := strings.TrimSpace(in.Status); status != "" {
		filters = append(filters, datastore.Eq("status", status))
	}
	if scope := strings.TrimSpace(in.AccessScope); scope != "" {
		filters = append(filters, datastore.Eq("accessScope", scope))
	}
	var filter datastore.Filter
	if len(filters) > 0 {
		filter = datastore.And(filters...)
	}

	needle := strings.ToLower(strings.TrimSpace(in.Query))
	var (
		total  int64
		pols   []sharePolicyDoc
		defMap map[string]definitionDoc
	)

	if needle == "" {
		total, err = st.Collection(colSharePolicies).Count(ctx, filter)
		if err != nil {
			return api.AdminListFormsResult{}, err
		}
		pols, err = datastore.FindAll[sharePolicyDoc](
			ctx,
			st.Collection(colSharePolicies),
			filter,
			datastore.WithSort(datastore.Desc("updatedAt")),
			datastore.WithSkip(int64((page-1)*pageSize)),
			datastore.WithLimit(int64(pageSize)),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return api.AdminListFormsResult{}, err
		}
		defMap, err = loadDefinitionsByFormID(ctx, st, pols)
		if err != nil {
			return api.AdminListFormsResult{}, err
		}
	} else {
		allPols, err := datastore.FindAll[sharePolicyDoc](
			ctx,
			st.Collection(colSharePolicies),
			filter,
			datastore.WithSort(datastore.Desc("updatedAt")),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return api.AdminListFormsResult{}, err
		}
		defMap, err = loadDefinitionsByFormID(ctx, st, allPols)
		if err != nil {
			return api.AdminListFormsResult{}, err
		}
		matched := make([]sharePolicyDoc, 0, len(allPols))
		for _, p := range allPols {
			if matchesAdminFormQuery(needle, p, defMap[p.FormID]) {
				matched = append(matched, p)
			}
		}
		total = int64(len(matched))
		start := (page - 1) * pageSize
		if start < len(matched) {
			end := min(start+pageSize, len(matched))
			pols = matched[start:end]
		}
	}

	out := make([]api.AdminFormSummary, 0, len(pols))
	for _, p := range pols {
		def := defMap[p.FormID]
		cnt, _ := st.Collection(colSubmissions).Count(ctx, datastore.Eq("formId", p.FormID))
		atts, _ := datastore.FindAll[guestAttachmentDoc](ctx, st.Collection(colGuestAttachments), datastore.Eq("formId", p.FormID), datastore.WithPrimaryRead())
		var attBytes int64
		for _, a := range atts {
			attBytes += a.SizeBytes
		}
		out = append(out, api.AdminFormSummary{
			FormID:               p.FormID,
			SpaceID:              p.SpaceID,
			NodeID:               p.NodeID,
			Title:                def.Title,
			Mode:                 def.Mode,
			Status:               p.Status,
			AccessScope:          p.AccessScope,
			SubmissionCount:      cnt,
			GuestAttachmentCount: int64(len(atts)),
			GuestAttachmentBytes: attBytes,
			UpdatedAt:            p.UpdatedAt,
		})
	}
	return api.AdminListFormsResult{
		Items:    out,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (s *Store) AdminSetFormStatus(ctx context.Context, formID, status string, now int64) (api.FormSharePolicy, error) {
	switch status {
	case "draft", "collecting", "paused", "closed":
	default:
		return api.FormSharePolicy{}, api.ErrInvalidInput
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	var updated sharePolicyDoc
	found, err := st.Collection(colSharePolicies).FindOneAndUpdate(
		ctx,
		datastore.Eq("formId", strings.TrimSpace(formID)),
		datastore.NewUpdate().Set("status", status).Set("updatedAt", s.nowMs(now)),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.FormSharePolicy{}, err
	}
	if !found {
		return api.FormSharePolicy{}, api.ErrNotFound
	}
	return toPolicyView(updated), nil
}

func (s *Store) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	hashes := map[string]struct{}{}
	st, err := s.handle.Store()
	if err != nil {
		return hashes, nil
	}
	defs, _ := datastore.FindAll[definitionDoc](ctx, st.Collection(colDefinitions), datastore.Filter{})
	for _, d := range defs {
		if d.HeaderConfig.CoverSource == "cas_blob" && d.HeaderConfig.CoverValue != "" {
			hashes[d.HeaderConfig.CoverValue] = struct{}{}
		}
		if d.HeaderConfig.LogoHash != "" {
			hashes[d.HeaderConfig.LogoHash] = struct{}{}
		}
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Filter{})
	for _, q := range qs {
		for _, o := range q.Options {
			if o.ImageHash != "" {
				hashes[o.ImageHash] = struct{}{}
			}
		}
	}
	atts, _ := datastore.FindAll[guestAttachmentDoc](ctx, st.Collection(colGuestAttachments), datastore.Filter{})
	for _, a := range atts {
		if a.SHA256 != "" {
			hashes[a.SHA256] = struct{}{}
		}
	}
	return hashes, nil
}

// NewNodeLifecycleHook integrates .kform nodes into spaces.node-lifecycle-hooks@1.
func NewNodeLifecycleHook(handle datastore.Handle) content.NodeLifecycleHook {
	return content.NodeLifecycleHook{
		ID:           "forms",
		PreviewKinds: []string{"form"},
		Extensions:   []string{".kform"},
		CloneNodeData: func(ctx context.Context, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, _ string, now int64) error {
			return cloneFormNodeData(ctx, handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, now)
		},
		MoveNodeSpace: func(ctx context.Context, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
			return moveFormNodeSpace(ctx, handle, srcSpaceID, dstSpaceID, nodeID, now)
		},
		OnSoftDelete: func(ctx context.Context, spaceID string, nodeIDs []string, now int64) error {
			return setFormNodesStatus(ctx, handle, spaceID, nodeIDs, "paused", now)
		},
		PurgeNodes: func(ctx context.Context, spaceID string, nodeIDs []string) error {
			return purgeFormNodes(ctx, handle, spaceID, nodeIDs)
		},
		ExtractIndexableText: func(ctx context.Context, spaceID, nodeID string) (string, error) {
			return extractFormText(ctx, handle, spaceID, nodeID)
		},
		ExportReadableFiles: func(ctx context.Context, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
			return exportFormReadableFiles(ctx, handle, spaceID, nodeID, baseName)
		},
	}
}

func cloneFormNodeData(ctx context.Context, handle datastore.Handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID string, now int64) error {
	if handle == nil {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	var srcDef definitionDoc
	found, err := st.Collection(colDefinitions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", srcNodeID)),
		&srcDef,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return err
	}
	qs, err := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", srcDef.FormID), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	rules, err := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", srcDef.FormID), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	newFormID := newID("frm")
	// Cloned form ALWAYS starts with a fresh empty submission pool and a brand-new draft share token.
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		cp := srcDef
		cp.FormID = newFormID
		cp.SpaceID = dstSpaceID
		cp.NodeID = dstNodeID
		cp.SchemaVersion = 1
		cp.LinkedBitable = nil
		cp.UpdatedAt = now
		if err := st.Collection(colDefinitions).Insert(txCtx, cp); err != nil {
			return err
		}
		for _, q := range qs {
			qcp := q
			qcp.FormID = newFormID
			if err := st.Collection(colQuestions).Insert(txCtx, qcp); err != nil {
				return err
			}
		}
		for _, r := range rules {
			rcp := r
			rcp.FormID = newFormID
			rcp.RuleID = newID("rule")
			if err := st.Collection(colLogicRules).Insert(txCtx, rcp); err != nil {
				return err
			}
		}
		pol := sharePolicyDoc{
			FormID:                  newFormID,
			SpaceID:                 dstSpaceID,
			NodeID:                  dstNodeID,
			ShareToken:              newShareToken(),
			Status:                  "draft",
			AccessScope:             "org_authenticated",
			RecordSubmitterIdentity: true,
			UpdatedAt:               now,
		}
		return st.Collection(colSharePolicies).Insert(txCtx, pol)
	})
}

func moveFormNodeSpace(ctx context.Context, handle datastore.Handle, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
	if handle == nil || srcSpaceID == dstSpaceID {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", nodeID))
	upd := datastore.NewUpdate().Set("spaceId", dstSpaceID).Set("updatedAt", now)
	for _, col := range []string{colDefinitions, colSharePolicies, colSubmissions} {
		if _, err := st.Collection(col).UpdateMany(ctx, filter, upd); err != nil {
			return err
		}
	}
	return nil
}

func setFormNodesStatus(ctx context.Context, handle datastore.Handle, spaceID string, nodeIDs []string, status string, now int64) error {
	if handle == nil || len(nodeIDs) == 0 {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	_, err = st.Collection(colSharePolicies).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...)),
		datastore.NewUpdate().Set("status", status).Set("updatedAt", now),
	)
	return err
}

func purgeFormNodes(ctx context.Context, handle datastore.Handle, spaceID string, nodeIDs []string) error {
	if handle == nil || len(nodeIDs) == 0 {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	defs, err := datastore.FindAll[definitionDoc](
		ctx,
		st.Collection(colDefinitions),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...)),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(defs) == 0 {
		return err
	}
	formIDs := make([]string, 0, len(defs))
	for _, d := range defs {
		formIDs = append(formIDs, d.FormID)
	}
	filter := datastore.In("formId", formIDs...)
	for _, col := range []string{colDefinitions, colQuestions, colLogicRules, colSharePolicies, colSubmissions, colGuestUploadGrant, colGuestAttachments} {
		if _, err := st.Collection(col).DeleteMany(ctx, filter); err != nil {
			return err
		}
	}
	return nil
}

func extractFormText(ctx context.Context, handle datastore.Handle, spaceID, nodeID string) (string, error) {
	if handle == nil {
		return "", nil
	}
	st, err := handle.Store()
	if err != nil {
		return "", err
	}
	var def definitionDoc
	found, err := st.Collection(colDefinitions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&def,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return "", err
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())
	parts := []string{def.Title, def.HeaderConfig.Intro}
	for _, q := range qs {
		parts = append(parts, q.Title, q.Description)
		for _, o := range q.Options {
			parts = append(parts, o.Label)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " ")), nil
}

func exportFormReadableFiles(ctx context.Context, handle datastore.Handle, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
	if handle == nil {
		return nil, nil
	}
	st, err := handle.Store()
	if err != nil {
		return nil, err
	}
	var def definitionDoc
	found, err := st.Collection(colDefinitions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&def,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return nil, err
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	subs, _ := datastore.FindAll[submissionDoc](ctx, st.Collection(colSubmissions), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())

	var md bytes.Buffer
	fmt.Fprintf(&md, "# %s\n\n", def.Title)
	for i, q := range qs {
		fmt.Fprintf(&md, "%d. %s (%s)\n", i+1, q.Title, q.Type)
	}

	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	header := []string{"submissionId", "submittedAt"}
	for _, q := range qs {
		header = append(header, escapeCSVFormula(q.Title))
	}
	_ = cw.Write(header)
	for _, sub := range subs {
		row := []string{sub.SubmissionID, fmt.Sprintf("%d", sub.SubmittedAt)}
		for _, q := range qs {
			val := sub.Answers[q.QuestionID]
			switch tv := val.(type) {
			case string:
				row = append(row, escapeCSVFormula(tv))
			case nil:
				row = append(row, "")
			default:
				raw, _ := json.Marshal(tv)
				row = append(row, escapeCSVFormula(string(raw)))
			}
		}
		_ = cw.Write(row)
	}
	cw.Flush()

	return []content.ExportedFile{
		{RelName: baseName + ".md", Data: md.Bytes()},
		{RelName: baseName + "_responses.csv", Data: csvBuf.Bytes()},
	}, nil
}

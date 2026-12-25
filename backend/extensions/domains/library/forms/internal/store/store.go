package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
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
	ScoringConfig api.ScoringConfig        `ds:"scoringConfig"`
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
	SubmitterAccountID string          `ds:"submitterAccountId,omitempty"`
	GuestTicket        string          `ds:"guestTicket,omitempty"`
	Answers            map[string]any  `ds:"answers"`
	QuizResult         *api.QuizResult `ds:"quizResult,omitempty"`
	DurationSeconds    int             `ds:"durationSeconds"`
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

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colDefinitions, colQuestions, colLogicRules, colSharePolicies, colSubmissions, colGuestUploadGrant},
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
	Handle     datastore.Handle
	NodeLookup NodeLookup
	ACL        ACLEvaluator
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	nodeLookup NodeLookup
	acl        ACLEvaluator
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		nodeLookup: d.NodeLookup,
		acl:        d.ACL,
		runtimeCfg: d.RuntimeCfg,
		clock:      d.Clock,
	}
}

var _ api.Store = (*Store)(nil)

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
		ScoringConfig: def.ScoringConfig,
		LinkedBitable: def.LinkedBitable,
		Questions:     qs,
		LogicRules:    rules,
		UpdatedAt:     def.UpdatedAt,
	}, nil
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
	mode := in.Mode
	if mode == "" {
		mode = api.FormModeSurvey
	}
	pages := in.Pages
	if len(pages) == 0 {
		pages = []api.FormPage{{PageID: "page_1", Title: "Page 1", OrderIndex: 0}}
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := st.Collection(colDefinitions).UpdateOne(
			txCtx,
			datastore.Eq("formId", def.FormID),
			datastore.NewUpdate().
				Set("title", strings.TrimSpace(in.Title)).
				Set("mode", string(mode)).
				Set("schemaVersion", def.SchemaVersion+1).
				Set("headerConfig", in.HeaderConfig).
				Set("pages", pages).
				Set("scoringConfig", in.ScoringConfig).
				Set("linkedBitable", in.LinkedBitable).
				Set("updatedAt", ts),
		); err != nil {
			return err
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
		case "org_authenticated", "org_scoped_teams_roles", "public_anonymous":
			upd = upd.Set("accessScope", *patch.AccessScope)
		default:
			return api.FormSharePolicy{}, api.ErrInvalidInput
		}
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

// sanitizePublicQuestions strictly strips exam answer keys, points, weights, and explanations
// before a respondent submits, preventing answer leakage in quiz_exam / weighted_assessment modes.
func sanitizePublicQuestions(qs []api.FormQuestion) []api.FormQuestion {
	out := make([]api.FormQuestion, len(qs))
	for i, q := range qs {
		cp := q
		cp.AnswerExplanation = ""
		if len(q.Options) > 0 {
			cp.Options = make([]api.QuestionOption, len(q.Options))
			for j, opt := range q.Options {
				ocp := opt
				ocp.IsCorrect = false
				ocp.Points = 0
				ocp.Weight = 0
				ocp.Dimension = ""
				cp.Options[j] = ocp
			}
		}
		out[i] = cp
	}
	return out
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
	if pol.AccessScope != "public_anonymous" && (actor == nil || actor.AccountID == "") {
		return definitionDoc{}, sharePolicyDoc{}, api.ErrForbidden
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

func (s *Store) GetPublicForm(ctx context.Context, shareToken, password string, actor *api.Actor) (api.PublicFormView, error) {
	def, pol, err := s.loadPublicPolicyAndDef(ctx, shareToken, password, actor, false, s.nowMs(0))
	if err != nil {
		return api.PublicFormView{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.PublicFormView{}, err
	}
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	rules, _ := datastore.FindAll[api.FormLogicRule](ctx, st.Collection(colLogicRules), datastore.Eq("formId", def.FormID), datastore.WithPrimaryRead())
	return api.PublicFormView{
		FormID:       def.FormID,
		Title:        def.Title,
		Mode:         api.FormMode(def.Mode),
		Status:       pol.Status,
		AccessScope:  pol.AccessScope,
		RequiresPass: pol.AccessPasswordHash != "",
		HeaderConfig: def.HeaderConfig,
		Pages:        def.Pages,
		Questions:    sanitizePublicQuestions(qs),
		LogicRules:   rules,
		ThankYou:     pol.ThankYouConfig,
	}, nil
}

func evaluateQuizScore(def definitionDoc, qs []api.FormQuestion, answers map[string]any) *api.QuizResult {
	if !def.ScoringConfig.Enabled && def.Mode != string(api.FormModeQuizExam) && def.Mode != string(api.FormModeWeightedAssessment) {
		return nil
	}
	res := &api.QuizResult{
		Dimensions: map[string]int{},
		Details:    make([]api.QuestionScoreDetail, 0, len(qs)),
	}
	for _, q := range qs {
		if len(q.Options) == 0 && q.Points == 0 {
			continue
		}
		maxPts := q.Points
		if maxPts == 0 {
			for _, o := range q.Options {
				if o.IsCorrect && o.Points > 0 {
					maxPts += o.Points
				}
			}
		}
		res.TotalMax += maxPts
		ans := answers[q.QuestionID]
		selected := map[string]bool{}
		switch tv := ans.(type) {
		case string:
			if tv != "" {
				selected[tv] = true
			}
		case []any:
			for _, item := range tv {
				if str, ok := item.(string); ok {
					selected[str] = true
				}
			}
		case []string:
			for _, str := range tv {
				selected[str] = true
			}
		}
		earned := 0
		allCorrect := true
		hasCorrectKey := false
		for _, o := range q.Options {
			if o.IsCorrect {
				hasCorrectKey = true
			}
			if selected[o.OptionID] || selected[o.Label] {
				if o.Dimension != "" {
					res.Dimensions[o.Dimension] += o.Weight
				}
				if o.Points > 0 {
					earned += o.Points
				}
			}
			if o.IsCorrect != (selected[o.OptionID] || selected[o.Label]) {
				allCorrect = false
			}
		}
		if hasCorrectKey && allCorrect && earned == 0 && q.Points > 0 {
			earned = q.Points
		}
		res.TotalEarned += earned
		detail := api.QuestionScoreDetail{
			QuestionID: q.QuestionID,
			Earned:     earned,
			MaxPoints:  maxPts,
			Correct:    hasCorrectKey && allCorrect,
		}
		if def.ScoringConfig.RevealAnswers {
			detail.Explanation = q.AnswerExplanation
		}
		res.Details = append(res.Details, detail)
	}
	if def.ScoringConfig.TotalPoints > 0 {
		res.TotalMax = def.ScoringConfig.TotalPoints
	}
	res.Passed = res.TotalEarned >= def.ScoringConfig.PassingScore
	for _, b := range def.ScoringConfig.Bands {
		if res.TotalEarned >= b.MinScore && res.TotalEarned <= b.MaxScore {
			res.BandLabel = b.Label
			res.BandFeedback = b.Feedback
			break
		}
	}
	return res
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
	qs, _ := datastore.FindAll[api.FormQuestion](ctx, st.Collection(colQuestions), datastore.Eq("formId", def.FormID), datastore.WithSort(datastore.Asc("orderIndex")), datastore.WithPrimaryRead())
	if answers == nil {
		answers = map[string]any{}
	}
	quizRes := evaluateQuizScore(def, qs, answers)
	doc := submissionDoc{
		SubmissionID:       newID("sub"),
		FormID:             def.FormID,
		SpaceID:            def.SpaceID,
		NodeID:             def.NodeID,
		SubmitterAccountID: submitterID,
		GuestTicket:        strings.TrimSpace(guestTicket),
		Answers:            answers,
		QuizResult:         quizRes,
		DurationSeconds:    max(durationSec, 0),
		Version:            1,
		SubmittedAt:        ts,
		UpdatedAt:          ts,
	}
	if err := st.Collection(colSubmissions).Insert(ctx, doc); err != nil {
		return api.FormSubmission{}, err
	}
	out := toSubmissionView(doc)
	if !def.ScoringConfig.RevealScoreOnSubmit {
		out.QuizResult = nil
	}
	return out, nil
}

func toSubmissionView(d submissionDoc) api.FormSubmission {
	return api.FormSubmission{
		SubmissionID:       d.SubmissionID,
		FormID:             d.FormID,
		SpaceID:            d.SpaceID,
		NodeID:             d.NodeID,
		SubmitterAccountID: d.SubmitterAccountID,
		Answers:            d.Answers,
		QuizResult:         d.QuizResult,
		DurationSeconds:    d.DurationSeconds,
		Version:            d.Version,
		SubmittedAt:        d.SubmittedAt,
		UpdatedAt:          d.UpdatedAt,
	}
}

func (s *Store) ListMyPublicSubmissions(ctx context.Context, shareToken string, actor api.Actor) ([]api.FormSubmission, error) {
	if actor.AccountID == "" {
		return nil, api.ErrForbidden
	}
	def, pol, err := s.loadPublicPolicyAndDef(ctx, shareToken, "", &actor, false, s.nowMs(0))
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
		view := toSubmissionView(r)
		if !def.ScoringConfig.RevealScoreOnSubmit {
			view.QuizResult = nil
		}
		out = append(out, view)
	}
	return out, nil
}

func (s *Store) IssueGuestUploadGrant(ctx context.Context, shareToken, questionID string, actor *api.Actor, now int64) (api.GuestUploadGrant, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.GuestAttachmentsEnabled {
		return api.GuestUploadGrant{}, api.ErrUploadGrantDenied
	}
	ts := s.nowMs(now)
	def, _, err := s.loadPublicPolicyAndDef(ctx, shareToken, "", actor, true, ts)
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

func (s *Store) UpdateSubmissionScore(ctx context.Context, spaceID, nodeID, submissionID string, result api.QuizResult, actor api.Actor, now int64) (api.FormSubmission, error) {
	if err := s.authorizeNode(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.FormSubmission{}, err
	}
	st, err := s.handle.Store()
	if err != nil {
		return api.FormSubmission{}, err
	}
	var updated submissionDoc
	found, err := st.Collection(colSubmissions).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("submissionId", submissionID)),
		datastore.NewUpdate().Set("quizResult", &result).Set("updatedAt", s.nowMs(now)),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.FormSubmission{}, err
	}
	if !found {
		return api.FormSubmission{}, api.ErrNotFound
	}
	return toSubmissionView(updated), nil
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
	var totalDur, scoreCount, passCount int64
	var scoreSum float64
	for _, sub := range subs {
		totalDur += int64(sub.DurationSeconds)
		if sub.QuizResult != nil {
			scoreCount++
			scoreSum += float64(sub.QuizResult.TotalEarned)
			if sub.QuizResult.Passed {
				passCount++
			}
		}
	}
	if len(subs) > 0 {
		out.AverageDurationSec = float64(totalDur) / float64(len(subs))
	}
	if scoreCount > 0 {
		avg := scoreSum / float64(scoreCount)
		pr := float64(passCount) / float64(scoreCount)
		out.AverageScore = &avg
		out.PassRate = &pr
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

func (s *Store) AdminListForms(ctx context.Context, statusFilter, scopeFilter string, page, pageSize int) ([]api.AdminFormSummary, int64, error) {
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
	var filters []datastore.Filter
	if strings.TrimSpace(statusFilter) != "" {
		filters = append(filters, datastore.Eq("status", strings.TrimSpace(statusFilter)))
	}
	if strings.TrimSpace(scopeFilter) != "" {
		filters = append(filters, datastore.Eq("accessScope", strings.TrimSpace(scopeFilter)))
	}
	var filter datastore.Filter
	if len(filters) > 0 {
		filter = datastore.And(filters...)
	}
	total, err := st.Collection(colSharePolicies).Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	pols, err := datastore.FindAll[sharePolicyDoc](
		ctx,
		st.Collection(colSharePolicies),
		filter,
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.AdminFormSummary, 0, len(pols))
	for _, p := range pols {
		var def definitionDoc
		_, _ = st.Collection(colDefinitions).FindOne(ctx, datastore.Eq("formId", p.FormID), &def)
		cnt, _ := st.Collection(colSubmissions).Count(ctx, datastore.Eq("formId", p.FormID))
		out = append(out, api.AdminFormSummary{
			FormID:          p.FormID,
			SpaceID:         p.SpaceID,
			NodeID:          p.NodeID,
			Title:           def.Title,
			Mode:            def.Mode,
			Status:          p.Status,
			AccessScope:     p.AccessScope,
			SubmissionCount: cnt,
			UpdatedAt:       p.UpdatedAt,
		})
	}
	return out, total, nil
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
	for _, col := range []string{colDefinitions, colQuestions, colLogicRules, colSharePolicies, colSubmissions, colGuestUploadGrant} {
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
		header = append(header, q.Title)
	}
	_ = cw.Write(header)
	for _, sub := range subs {
		row := []string{sub.SubmissionID, fmt.Sprintf("%d", sub.SubmittedAt)}
		for _, q := range qs {
			val := sub.Answers[q.QuestionID]
			switch tv := val.(type) {
			case string:
				row = append(row, tv)
			case nil:
				row = append(row, "")
			default:
				raw, _ := json.Marshal(tv)
				row = append(row, string(raw))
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

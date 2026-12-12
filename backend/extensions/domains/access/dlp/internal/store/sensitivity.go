package store

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

var (
	labelKeyExpr   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)
	labelColorExpr = regexp.MustCompile(`^[#a-zA-Z0-9_-]{1,32}$`)
)

type sensitivityLabelDoc struct {
	LabelID           string   `ds:"labelId"`
	Key               string   `ds:"key"`
	Name              string   `ds:"name"`
	Description       string   `ds:"description,omitempty"`
	Color             string   `ds:"color"`
	Rank              int      `ds:"rank"`
	Enabled           bool     `ds:"enabled"`
	ForceWatermark     bool     `ds:"forceWatermark"`
	ForceRasterPreview bool     `ds:"forceRasterPreview,omitempty"`
	ForbidPublicShare  bool     `ds:"forbidPublicShare"`
	ForbidAnyShare    bool     `ds:"forbidAnyShare"`
	RequireStepUp2FA  bool     `ds:"requireStepUp2FA"`
	DisableDownload   bool     `ds:"disableDownload"`
	AllowedCIDRs      []string `ds:"allowedCidrs"`
	CreatedBy         string   `ds:"createdBy,omitempty"`
	CreatedAt         int64    `ds:"createdAt"`
	UpdatedAt         int64    `ds:"updatedAt"`
}

func toSensitivityLabel(d sensitivityLabelDoc) api.SensitivityLabel {
	cidrs := d.AllowedCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	return api.SensitivityLabel{
		LabelID:           d.LabelID,
		Key:               d.Key,
		Name:              d.Name,
		Description:       d.Description,
		Color:             d.Color,
		Rank:              d.Rank,
		Enabled:           d.Enabled,
		ForceWatermark:     d.ForceWatermark,
		ForceRasterPreview: d.ForceRasterPreview,
		ForbidPublicShare:  d.ForbidPublicShare,
		ForbidAnyShare:    d.ForbidAnyShare,
		RequireStepUp2FA:  d.RequireStepUp2FA,
		DisableDownload:   d.DisableDownload,
		AllowedCIDRs:      cidrs,
		CreatedBy:         d.CreatedBy,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func normalizeLabelColor(raw string) (string, bool) {
	c := strings.TrimSpace(raw)
	if c == "" {
		return "slate", true
	}
	if !labelColorExpr.MatchString(c) {
		return "", false
	}
	return c, true
}

func (s *Store) ListSensitivityLabels(ctx context.Context, enabledOnly bool) ([]api.SensitivityLabel, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	filter := datastore.All()
	if enabledOnly {
		filter = datastore.Eq("enabled", true)
	}
	docs, err := datastore.FindAll[sensitivityLabelDoc](
		ctx,
		st.Collection(colSensitivityLabels),
		filter,
		datastore.WithSort(datastore.Desc("rank"), datastore.Asc("key"), datastore.Asc("labelId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.SensitivityLabel, 0, len(docs))
	for _, d := range docs {
		out = append(out, toSensitivityLabel(d))
	}
	return out, nil
}

func (s *Store) CreateSensitivityLabel(ctx context.Context, in api.CreateSensitivityLabelInput) (api.SensitivityLabel, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	name := strings.TrimSpace(in.Name)
	desc := strings.TrimSpace(in.Description)
	if !labelKeyExpr.MatchString(key) || name == "" || utf8.RuneCountInString(name) > 120 || utf8.RuneCountInString(desc) > 500 {
		return api.SensitivityLabel{}, api.ErrInvalidInput
	}
	if in.Rank < 0 || in.Rank > 1000 {
		return api.SensitivityLabel{}, api.ErrInvalidInput
	}
	color, ok := normalizeLabelColor(in.Color)
	if !ok {
		return api.SensitivityLabel{}, api.ErrInvalidInput
	}
	cidrs, ok := policy.NormalizeCIDRs(in.AllowedCIDRs)
	if !ok {
		return api.SensitivityLabel{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.SensitivityLabel{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return api.SensitivityLabel{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	forbidPublic := in.ForbidPublicShare || in.ForbidAnyShare
	doc := sensitivityLabelDoc{
		LabelID:           id.String(),
		Key:               key,
		Name:              name,
		Description:       desc,
		Color:             color,
		Rank:              in.Rank,
		Enabled:           enabled,
		ForceWatermark:     in.ForceWatermark,
		ForceRasterPreview: in.ForceRasterPreview,
		ForbidPublicShare:  forbidPublic,
		ForbidAnyShare:    in.ForbidAnyShare,
		RequireStepUp2FA:  in.RequireStepUp2FA,
		DisableDownload:   in.DisableDownload,
		AllowedCIDRs:      cidrs,
		CreatedBy:         strings.TrimSpace(in.ActorAccountID),
		CreatedAt:         in.Now,
		UpdatedAt:         in.Now,
	}
	if err := st.Collection(colSensitivityLabels).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.SensitivityLabel{}, api.ErrLabelKeyTaken
		}
		return api.SensitivityLabel{}, err
	}
	return toSensitivityLabel(doc), nil
}

func (s *Store) UpdateSensitivityLabel(ctx context.Context, in api.UpdateSensitivityLabelInput) (api.SensitivityLabel, error) {
	labelID := strings.TrimSpace(in.LabelID)
	if labelID == "" {
		return api.SensitivityLabel{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.SensitivityLabel{}, err
	}
	col := st.Collection(colSensitivityLabels)
	var existing sensitivityLabelDoc
	found, err := col.FindOne(ctx, datastore.Eq("labelId", labelID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.SensitivityLabel{}, err
	}
	if !found {
		return api.SensitivityLabel{}, api.ErrNotFound
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > 120 {
			return api.SensitivityLabel{}, api.ErrInvalidInput
		}
		existing.Name = n
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(d) > 500 {
			return api.SensitivityLabel{}, api.ErrInvalidInput
		}
		existing.Description = d
	}
	if in.Color != nil {
		c, ok := normalizeLabelColor(*in.Color)
		if !ok {
			return api.SensitivityLabel{}, api.ErrInvalidInput
		}
		existing.Color = c
	}
	if in.Rank != nil {
		if *in.Rank < 0 || *in.Rank > 1000 {
			return api.SensitivityLabel{}, api.ErrInvalidInput
		}
		existing.Rank = *in.Rank
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.ForceWatermark != nil {
		existing.ForceWatermark = *in.ForceWatermark
	}
	if in.ForceRasterPreview != nil {
		existing.ForceRasterPreview = *in.ForceRasterPreview
	}
	if in.ForbidPublicShare != nil {
		existing.ForbidPublicShare = *in.ForbidPublicShare
	}
	if in.ForbidAnyShare != nil {
		existing.ForbidAnyShare = *in.ForbidAnyShare
	}
	if existing.ForbidAnyShare {
		existing.ForbidPublicShare = true
	}
	if in.RequireStepUp2FA != nil {
		existing.RequireStepUp2FA = *in.RequireStepUp2FA
	}
	if in.DisableDownload != nil {
		existing.DisableDownload = *in.DisableDownload
	}
	if in.HasAllowedCIDRs {
		cidrs, ok := policy.NormalizeCIDRs(in.AllowedCIDRs)
		if !ok {
			return api.SensitivityLabel{}, api.ErrInvalidInput
		}
		existing.AllowedCIDRs = cidrs
	}
	if existing.AllowedCIDRs == nil {
		existing.AllowedCIDRs = []string{}
	}
	existing.UpdatedAt = in.Now
	if _, err := col.Replace(ctx, datastore.Eq("labelId", labelID), existing); err != nil {
		return api.SensitivityLabel{}, err
	}
	return toSensitivityLabel(existing), nil
}

func (s *Store) DeleteSensitivityLabel(ctx context.Context, labelID string) error {
	labelID = strings.TrimSpace(labelID)
	if labelID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colSensitivityLabels).DeleteOne(ctx, datastore.Eq("labelId", labelID))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	return nil
}

// ResolveEffectivePolicy implements dlp.sensitivity@1 by merging all matching enabled
// sensitivity labels: highest rank determines the primary label metadata, boolean
// restrictions are defensively OR-ed, and non-empty CIDR allowlists are intersected
// (failing closed with DisableDownload=true if non-empty allowlists are disjoint).
func (s *Store) ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (api.SensitivityPolicy, error) {
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return api.SensitivityPolicy{}, err
	}
	if !cfg.SensitivityLabelsEnabled {
		return api.SensitivityPolicy{}, nil
	}
	clean := make([]string, 0, len(labelIDs))
	for _, raw := range labelIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return api.SensitivityPolicy{}, nil
	}
	st, err := s.store()
	if err != nil {
		return api.SensitivityPolicy{}, err
	}
	lowerKeys := make([]string, 0, len(clean))
	for _, id := range clean {
		lowerKeys = append(lowerKeys, strings.ToLower(id))
	}
	docs, err := datastore.FindAll[sensitivityLabelDoc](
		ctx,
		st.Collection(colSensitivityLabels),
		datastore.And(
			datastore.Eq("enabled", true),
			datastore.Or(
				datastore.In("labelId", clean...),
				datastore.In("key", lowerKeys...),
			),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.SensitivityPolicy{}, err
	}
	if len(docs) == 0 {
		return api.SensitivityPolicy{}, nil
	}

	slices.SortFunc(docs, func(a, b sensitivityLabelDoc) int {
		if c := cmp.Compare(b.Rank, a.Rank); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return cmp.Compare(a.LabelID, b.LabelID)
	})

	primary := docs[0]
	out := api.SensitivityPolicy{
		LabelID:      primary.LabelID,
		Key:          primary.Key,
		Name:         primary.Name,
		Color:        primary.Color,
		Rank:         primary.Rank,
		AllowedCidrs: []string{},
	}

	cidrGroups := make([][]string, 0, len(docs))
	for _, d := range docs {
		out.ForceWatermark = out.ForceWatermark || d.ForceWatermark
		out.ForbidPublicShare = out.ForbidPublicShare || d.ForbidPublicShare
		out.ForbidAnyShare = out.ForbidAnyShare || d.ForbidAnyShare
		out.RequireStepUp2FA = out.RequireStepUp2FA || d.RequireStepUp2FA
		out.DisableDownload = out.DisableDownload || d.DisableDownload
		if len(d.AllowedCIDRs) > 0 {
			cidrGroups = append(cidrGroups, d.AllowedCIDRs)
		}
	}
	if out.ForbidAnyShare {
		out.ForbidPublicShare = true
	}
	if len(cidrGroups) > 0 {
		merged, disjoint := policy.IntersectCIDRs(cidrGroups)
		if disjoint {
			out.DisableDownload = true
			out.AllowedCidrs = []string{}
		} else {
			out.AllowedCidrs = merged
		}
	}
	return out, nil
}

// RequiresRasterPreview reports whether any matching enabled sensitivity label
// enforces high-security rasterized page preview when sensitivity labels are enabled.
func (s *Store) RequiresRasterPreview(ctx context.Context, labelIDs []string) (bool, error) {
	cfg, err := policy.Read(ctx, s.runtimeCfg)
	if err != nil {
		return false, err
	}
	if !cfg.SensitivityLabelsEnabled {
		return false, nil
	}
	clean := make([]string, 0, len(labelIDs))
	for _, raw := range labelIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return false, nil
	}
	st, err := s.store()
	if err != nil {
		return false, err
	}
	lowerKeys := make([]string, 0, len(clean))
	for _, id := range clean {
		lowerKeys = append(lowerKeys, strings.ToLower(id))
	}
	docs, err := datastore.FindAll[sensitivityLabelDoc](
		ctx,
		st.Collection(colSensitivityLabels),
		datastore.And(
			datastore.Eq("enabled", true),
			datastore.Or(
				datastore.In("labelId", clean...),
				datastore.In("key", lowerKeys...),
			),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return false, err
	}
	for _, d := range docs {
		if d.ForceRasterPreview {
			return true, nil
		}
	}
	return false, nil
}

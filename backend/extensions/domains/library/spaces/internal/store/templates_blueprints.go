package store

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

const (
	colDocTemplates    = "kb_doc_templates"
	colSpaceBlueprints = "kb_space_blueprints"
)

type docTemplateDoc struct {
	TemplateID              string         `ds:"templateId"`
	Scope                   string         `ds:"scope"`
	SpaceID                 string         `ds:"spaceId,omitempty"`
	Name                    string         `ds:"name"`
	Description             string         `ds:"description,omitempty"`
	Category                string         `ds:"category,omitempty"`
	DefaultFilename         string         `ds:"defaultFilename,omitempty"`
	Content                 string         `ds:"content"`
	DefaultTags             []string       `ds:"defaultTags,omitempty"`
	DefaultLifecycleStatus  string         `ds:"defaultLifecycleStatus,omitempty"`
	DefaultCustomProperties map[string]any `ds:"defaultCustomProperties,omitempty"`
	CreatedBy               string         `ds:"createdBy"`
	CreatedAt               int64          `ds:"createdAt"`
	UpdatedAt               int64          `ds:"updatedAt"`
}

type spaceBlueprintDoc struct {
	BlueprintID                string                 `ds:"blueprintId"`
	Name                       string                 `ds:"name"`
	Description                string                 `ds:"description,omitempty"`
	Icon                       string                 `ds:"icon,omitempty"`
	DefaultTrashRetentionDays  int                    `ds:"defaultTrashRetentionDays"`
	DefaultQuotaBytes          int64                  `ds:"defaultQuotaBytes,omitempty"`
	DefaultWatermarkEnabled    bool                   `ds:"defaultWatermarkEnabled"`
	DefaultWatermarkOnDownload bool                   `ds:"defaultWatermarkOnDownload"`
	DefaultWatermarkTemplate   string                 `ds:"defaultWatermarkTemplate,omitempty"`
	Folders                    []string               `ds:"folders,omitempty"`
	SeedDocs                   []api.BlueprintSeedDoc `ds:"seedDocs,omitempty"`
	PropertyFields             []api.PropertyFieldDef `ds:"propertyFields,omitempty"`
	CreatedBy                  string                 `ds:"createdBy"`
	CreatedAt                  int64                  `ds:"createdAt"`
	UpdatedAt                  int64                  `ds:"updatedAt"`
}

func toDocTemplate(d docTemplateDoc) api.DocTemplate {
	tags := d.DefaultTags
	if tags == nil {
		tags = []string{}
	}
	return api.DocTemplate{
		TemplateID:              d.TemplateID,
		Scope:                   d.Scope,
		SpaceID:                 d.SpaceID,
		Name:                    d.Name,
		Description:             d.Description,
		Category:                d.Category,
		DefaultFilename:         d.DefaultFilename,
		Content:                 d.Content,
		DefaultTags:             tags,
		DefaultLifecycleStatus:  d.DefaultLifecycleStatus,
		DefaultCustomProperties: d.DefaultCustomProperties,
		CreatedBy:               d.CreatedBy,
		CreatedAt:               d.CreatedAt,
		UpdatedAt:               d.UpdatedAt,
	}
}

func toSpaceBlueprint(d spaceBlueprintDoc) api.SpaceBlueprint {
	folders := d.Folders
	if folders == nil {
		folders = []string{}
	}
	seeds := d.SeedDocs
	if seeds == nil {
		seeds = []api.BlueprintSeedDoc{}
	}
	props := d.PropertyFields
	if props == nil {
		props = []api.PropertyFieldDef{}
	}
	return api.SpaceBlueprint{
		BlueprintID:                d.BlueprintID,
		Name:                       d.Name,
		Description:                d.Description,
		Icon:                       d.Icon,
		DefaultTrashRetentionDays:  d.DefaultTrashRetentionDays,
		DefaultQuotaBytes:          d.DefaultQuotaBytes,
		DefaultWatermarkEnabled:    d.DefaultWatermarkEnabled,
		DefaultWatermarkOnDownload: d.DefaultWatermarkOnDownload,
		DefaultWatermarkTemplate:   d.DefaultWatermarkTemplate,
		Folders:                    folders,
		SeedDocs:                   seeds,
		PropertyFields:             props,
		CreatedBy:                  d.CreatedBy,
		CreatedAt:                  d.CreatedAt,
		UpdatedAt:                  d.UpdatedAt,
	}
}

func (s *Store) ListTemplates(ctx context.Context, scope, spaceID string, actor api.Actor) ([]api.DocTemplate, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	spaceID = strings.TrimSpace(spaceID)
	scope = strings.ToLower(strings.TrimSpace(scope))
	if spaceID != "" {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capBrowse); err != nil {
			return nil, err
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	var filter datastore.Filter
	switch {
	case scope == api.TemplateScopeGlobal:
		filter = datastore.Eq("scope", api.TemplateScopeGlobal)
	case scope == api.TemplateScopeSpace && spaceID != "":
		filter = datastore.And(datastore.Eq("scope", api.TemplateScopeSpace), datastore.Eq("spaceId", spaceID))
	case spaceID != "":
		// Combined view: space templates + global templates available inside this space.
		filter = datastore.Or(
			datastore.Eq("scope", api.TemplateScopeGlobal),
			datastore.And(datastore.Eq("scope", api.TemplateScopeSpace), datastore.Eq("spaceId", spaceID)),
		)
	default:
		filter = datastore.Eq("scope", api.TemplateScopeGlobal)
	}
	docs, err := datastore.FindAll[docTemplateDoc](ctx, st.Collection(colDocTemplates), filter,
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithLimit(200),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.DocTemplate, 0, len(docs))
	for _, d := range docs {
		out = append(out, toDocTemplate(d))
	}
	return out, nil
}

func (s *Store) CreateTemplate(ctx context.Context, in api.CreateTemplateInput) (api.DocTemplate, error) {
	name := strings.TrimSpace(in.Name)
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	spaceID := strings.TrimSpace(in.SpaceID)
	if name == "" || len(name) > 120 || len(in.Content) > int(defaultMaxInlineTextBytes) {
		return api.DocTemplate{}, api.ErrInvalidInput
	}
	if scope == "" {
		if spaceID != "" {
			scope = api.TemplateScopeSpace
		} else {
			scope = api.TemplateScopeGlobal
		}
	}
	if scope == api.TemplateScopeSpace {
		if spaceID == "" {
			return api.DocTemplate{}, api.ErrInvalidInput
		}
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, in.Actor, capManageACL); err != nil {
			return api.DocTemplate{}, err
		}
	} else if scope != api.TemplateScopeGlobal {
		return api.DocTemplate{}, api.ErrInvalidInput
	}
	if in.DefaultLifecycleStatus != "" && !validLifecycleStatus(in.DefaultLifecycleStatus) {
		return api.DocTemplate{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.DocTemplate{}, err
	}
	id, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.DocTemplate{}, err
	}
	doc := docTemplateDoc{
		TemplateID:              id,
		Scope:                   scope,
		SpaceID:                 spaceID,
		Name:                    name,
		Description:             strings.TrimSpace(in.Description),
		Category:                strings.TrimSpace(in.Category),
		DefaultFilename:         strings.TrimSpace(in.DefaultFilename),
		Content:                 in.Content,
		DefaultTags:             spaces.NormalizeTags(in.DefaultTags),
		DefaultLifecycleStatus:  strings.TrimSpace(in.DefaultLifecycleStatus),
		DefaultCustomProperties: in.DefaultCustomProperties,
		CreatedBy:               in.Actor.AccountID,
		CreatedAt:               in.Now,
		UpdatedAt:               in.Now,
	}
	if err := st.Collection(colDocTemplates).Insert(ctx, doc); err != nil {
		return api.DocTemplate{}, err
	}
	return toDocTemplate(doc), nil
}

func (s *Store) UpdateTemplate(ctx context.Context, in api.UpdateTemplateInput) (api.DocTemplate, error) {
	templateID := strings.TrimSpace(in.TemplateID)
	if templateID == "" {
		return api.DocTemplate{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.DocTemplate{}, err
	}
	var doc docTemplateDoc
	found, err := st.Collection(colDocTemplates).FindOne(ctx, datastore.Eq("templateId", templateID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.DocTemplate{}, err
	}
	if !found {
		return api.DocTemplate{}, api.ErrNotFound
	}
	if doc.Scope == api.TemplateScopeSpace {
		if in.SpaceID != "" && doc.SpaceID != in.SpaceID {
			return api.DocTemplate{}, api.ErrNotFound
		}
		if _, err := s.requireVisibleAndCap(ctx, doc.SpaceID, "", nil, in.Actor, capManageACL); err != nil {
			return api.DocTemplate{}, err
		}
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			return api.DocTemplate{}, api.ErrInvalidInput
		}
		doc.Name = n
	}
	if in.Description != nil {
		doc.Description = strings.TrimSpace(*in.Description)
	}
	if in.Category != nil {
		doc.Category = strings.TrimSpace(*in.Category)
	}
	if in.DefaultFilename != nil {
		doc.DefaultFilename = strings.TrimSpace(*in.DefaultFilename)
	}
	if in.Content != nil {
		if len(*in.Content) > int(defaultMaxInlineTextBytes) {
			return api.DocTemplate{}, api.ErrContentTooLarge
		}
		doc.Content = *in.Content
	}
	if in.HasDefaultTags {
		doc.DefaultTags = spaces.NormalizeTags(in.DefaultTags)
	}
	if in.DefaultLifecycleStatus != nil {
		ls := strings.TrimSpace(*in.DefaultLifecycleStatus)
		if ls != "" && !validLifecycleStatus(ls) {
			return api.DocTemplate{}, api.ErrInvalidInput
		}
		doc.DefaultLifecycleStatus = ls
	}
	if in.HasCustomProperties {
		doc.DefaultCustomProperties = in.DefaultCustomProperties
	}
	doc.UpdatedAt = in.Now
	if _, err := st.Collection(colDocTemplates).Replace(ctx, datastore.Eq("templateId", templateID), doc); err != nil {
		return api.DocTemplate{}, err
	}
	return toDocTemplate(doc), nil
}

func (s *Store) DeleteTemplate(ctx context.Context, spaceID, templateID string, actor api.Actor) error {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var doc docTemplateDoc
	found, err := st.Collection(colDocTemplates).FindOne(ctx, datastore.Eq("templateId", templateID), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if doc.Scope == api.TemplateScopeSpace {
		if spaceID != "" && doc.SpaceID != spaceID {
			return api.ErrNotFound
		}
		if _, err := s.requireVisibleAndCap(ctx, doc.SpaceID, "", nil, actor, capManageACL); err != nil {
			return err
		}
	}
	_, err = st.Collection(colDocTemplates).DeleteOne(ctx, datastore.Eq("templateId", templateID))
	return err
}

func renderTemplateVars(raw string, vars map[string]string) string {
	out := raw
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

func (s *Store) CreateNodeFromTemplate(ctx context.Context, in api.CreateFromTemplateInput) (api.Node, error) {
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	var tpl docTemplateDoc
	found, err := st.Collection(colDocTemplates).FindOne(ctx, datastore.Eq("templateId", strings.TrimSpace(in.TemplateID)), &tpl, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Node{}, err
	}
	if !found || (tpl.Scope == api.TemplateScopeSpace && tpl.SpaceID != in.SpaceID) {
		return api.Node{}, api.ErrNotFound
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.Node{}, err
	}
	nowTime := time.UnixMilli(in.Now).UTC()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = tpl.Name
	}
	author := strings.TrimSpace(in.Actor.DisplayName)
	if author == "" {
		author = in.Actor.Email
	}
	if author == "" {
		author = in.Actor.AccountID
	}
	vars := map[string]string{
		"title":    title,
		"date":     nowTime.Format("2006-01-02"),
		"datetime": nowTime.Format(time.RFC3339),
		"author":   author,
		"space":    sp.Name,
	}
	for k, v := range in.Variables {
		if strings.TrimSpace(k) != "" {
			vars[strings.TrimSpace(k)] = v
		}
	}
	filename := strings.TrimSpace(in.Filename)
	if filename == "" {
		if tpl.DefaultFilename != "" {
			filename = renderTemplateVars(tpl.DefaultFilename, vars)
		} else {
			filename = title + ".md"
		}
	}
	if !strings.Contains(filename, ".") {
		filename += ".md"
	}
	rendered := renderTemplateVars(tpl.Content, vars)
	ls := tpl.DefaultLifecycleStatus
	if ls == "" {
		ls = api.LifecycleDraft
	}
	return s.CreateFile(ctx, api.CreateFileInput{
		SpaceID:          in.SpaceID,
		ParentID:         in.ParentID,
		Name:             filename,
		InlineText:       &rendered,
		MIMEType:         spaces.DefaultMIMEForName(filename),
		ChangeNote:       "Created from template " + tpl.Name,
		Tags:             tpl.DefaultTags,
		OwnerAccountID:   in.Actor.AccountID,
		LifecycleStatus:  ls,
		CustomProperties: tpl.DefaultCustomProperties,
		Actor:            in.Actor,
		Now:              in.Now,
	})
}

// --- Space Blueprints ---

func (s *Store) ListBlueprints(ctx context.Context) ([]api.SpaceBlueprint, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[spaceBlueprintDoc](ctx, st.Collection(colSpaceBlueprints), datastore.All(),
		datastore.WithSort(datastore.Asc("name")),
		datastore.WithLimit(100),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.SpaceBlueprint, 0, len(docs))
	for _, d := range docs {
		out = append(out, toSpaceBlueprint(d))
	}
	return out, nil
}

func (s *Store) CreateBlueprint(ctx context.Context, in api.CreateBlueprintInput) (api.SpaceBlueprint, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return api.SpaceBlueprint{}, api.ErrInvalidInput
	}
	if err := validatePropertyFieldDefs(in.PropertyFields); err != nil {
		return api.SpaceBlueprint{}, err
	}
	retention := in.DefaultTrashRetentionDays
	if retention <= 0 {
		retention = defaultTrashRetentionDays
	}
	if retention > 3650 || in.DefaultQuotaBytes < 0 {
		return api.SpaceBlueprint{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.SpaceBlueprint{}, err
	}
	id, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.SpaceBlueprint{}, err
	}
	doc := spaceBlueprintDoc{
		BlueprintID:                id,
		Name:                       name,
		Description:                strings.TrimSpace(in.Description),
		Icon:                       strings.TrimSpace(in.Icon),
		DefaultTrashRetentionDays:  retention,
		DefaultQuotaBytes:          in.DefaultQuotaBytes,
		DefaultWatermarkEnabled:    in.DefaultWatermarkEnabled,
		DefaultWatermarkOnDownload: in.DefaultWatermarkOnDownload,
		DefaultWatermarkTemplate:   spaces.NormalizeWatermarkTemplate(in.DefaultWatermarkTemplate),
		Folders:                    cleanBlueprintFolders(in.Folders),
		SeedDocs:                   in.SeedDocs,
		PropertyFields:             in.PropertyFields,
		CreatedBy:                  in.Actor.AccountID,
		CreatedAt:                  in.Now,
		UpdatedAt:                  in.Now,
	}
	if err := st.Collection(colSpaceBlueprints).Insert(ctx, doc); err != nil {
		return api.SpaceBlueprint{}, err
	}
	return toSpaceBlueprint(doc), nil
}

func (s *Store) UpdateBlueprint(ctx context.Context, in api.UpdateBlueprintInput) (api.SpaceBlueprint, error) {
	id := strings.TrimSpace(in.BlueprintID)
	if id == "" {
		return api.SpaceBlueprint{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.SpaceBlueprint{}, err
	}
	var doc spaceBlueprintDoc
	found, err := st.Collection(colSpaceBlueprints).FindOne(ctx, datastore.Eq("blueprintId", id), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.SpaceBlueprint{}, err
	}
	if !found {
		return api.SpaceBlueprint{}, api.ErrNotFound
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			return api.SpaceBlueprint{}, api.ErrInvalidInput
		}
		doc.Name = n
	}
	if in.Description != nil {
		doc.Description = strings.TrimSpace(*in.Description)
	}
	if in.Icon != nil {
		doc.Icon = strings.TrimSpace(*in.Icon)
	}
	if in.DefaultTrashRetentionDays != nil {
		if *in.DefaultTrashRetentionDays < 1 || *in.DefaultTrashRetentionDays > 3650 {
			return api.SpaceBlueprint{}, api.ErrInvalidInput
		}
		doc.DefaultTrashRetentionDays = *in.DefaultTrashRetentionDays
	}
	if in.DefaultQuotaBytes != nil {
		if *in.DefaultQuotaBytes < 0 {
			return api.SpaceBlueprint{}, api.ErrInvalidInput
		}
		doc.DefaultQuotaBytes = *in.DefaultQuotaBytes
	}
	if in.DefaultWatermarkEnabled != nil {
		doc.DefaultWatermarkEnabled = *in.DefaultWatermarkEnabled
	}
	if in.DefaultWatermarkOnDownload != nil {
		doc.DefaultWatermarkOnDownload = *in.DefaultWatermarkOnDownload
	}
	if in.DefaultWatermarkTemplate != nil {
		doc.DefaultWatermarkTemplate = spaces.NormalizeWatermarkTemplate(*in.DefaultWatermarkTemplate)
	}
	if in.HasFolders {
		doc.Folders = cleanBlueprintFolders(in.Folders)
	}
	if in.HasSeedDocs {
		doc.SeedDocs = in.SeedDocs
	}
	if in.HasPropertyFields {
		if err := validatePropertyFieldDefs(in.PropertyFields); err != nil {
			return api.SpaceBlueprint{}, err
		}
		doc.PropertyFields = in.PropertyFields
	}
	doc.UpdatedAt = in.Now
	if _, err := st.Collection(colSpaceBlueprints).Replace(ctx, datastore.Eq("blueprintId", id), doc); err != nil {
		return api.SpaceBlueprint{}, err
	}
	return toSpaceBlueprint(doc), nil
}

func (s *Store) DeleteBlueprint(ctx context.Context, blueprintID string) error {
	blueprintID = strings.TrimSpace(blueprintID)
	if blueprintID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colSpaceBlueprints).DeleteOne(ctx, datastore.Eq("blueprintId", blueprintID))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	return nil
}

func cleanBlueprintFolders(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, f := range raw {
		p := strings.Trim(path.Clean("/"+strings.TrimSpace(strings.ReplaceAll(f, "\\", "/"))), "/")
		if p == "" || p == "." {
			continue
		}
		key := strings.ToLower(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

func (s *Store) loadBlueprint(ctx context.Context, blueprintID string) (spaceBlueprintDoc, bool, error) {
	blueprintID = strings.TrimSpace(blueprintID)
	if blueprintID == "" {
		return spaceBlueprintDoc{}, false, nil
	}
	st, err := s.store()
	if err != nil {
		return spaceBlueprintDoc{}, false, err
	}
	var bp spaceBlueprintDoc
	found, err := st.Collection(colSpaceBlueprints).FindOne(ctx, datastore.Eq("blueprintId", blueprintID), &bp, datastore.WithOnePrimaryRead())
	return bp, found, err
}

// scaffoldSpaceFromBlueprint creates preset folders, seed documents, and property schema
// inside a freshly provisioned space.
func (s *Store) scaffoldSpaceFromBlueprint(ctx context.Context, spaceID string, spaceName string, bp spaceBlueprintDoc, actor api.Actor, now int64) {
	folderIDByPath := make(map[string]string)
	ensureFolder := func(relPath string) string {
		clean := strings.Trim(path.Clean("/"+strings.TrimSpace(strings.ReplaceAll(relPath, "\\", "/"))), "/")
		if clean == "" || clean == "." {
			return ""
		}
		if id, ok := folderIDByPath[strings.ToLower(clean)]; ok {
			return id
		}
		parts := strings.Split(clean, "/")
		parentID := ""
		curPath := ""
		for _, seg := range parts {
			if curPath == "" {
				curPath = seg
			} else {
				curPath = curPath + "/" + seg
			}
			key := strings.ToLower(curPath)
			if existing, ok := folderIDByPath[key]; ok {
				parentID = existing
				continue
			}
			node, err := s.CreateFolder(ctx, api.CreateFolderInput{
				SpaceID:  spaceID,
				ParentID: parentID,
				Name:     seg,
				Actor:    actor,
				Now:      now,
			})
			if err != nil {
				return parentID
			}
			folderIDByPath[key] = node.NodeID
			parentID = node.NodeID
		}
		return parentID
	}

	for _, f := range bp.Folders {
		ensureFolder(f)
	}
	nowTime := time.UnixMilli(now).UTC()
	vars := map[string]string{
		"date":     nowTime.Format("2006-01-02"),
		"datetime": nowTime.Format(time.RFC3339),
		"space":    spaceName,
		"author":   actor.DisplayName,
	}
	for _, seed := range bp.SeedDocs {
		clean := strings.Trim(path.Clean("/"+strings.TrimSpace(strings.ReplaceAll(seed.Path, "\\", "/"))), "/")
		if clean == "" || clean == "." {
			continue
		}
		dir := path.Dir(clean)
		fileName := path.Base(clean)
		parentID := ""
		if dir != "." && dir != "/" {
			parentID = ensureFolder(dir)
		}
		vars["title"] = strings.TrimSpace(seed.Title)
		if vars["title"] == "" {
			vars["title"] = trimMDExt(fileName)
		}
		rendered := renderTemplateVars(seed.Content, vars)
		_, _ = s.CreateFile(ctx, api.CreateFileInput{ // Best-effort seed doc creation during space scaffolding.
			SpaceID:          spaceID,
			ParentID:         parentID,
			Name:             fileName,
			InlineText:       &rendered,
			MIMEType:         spaces.DefaultMIMEForName(fileName),
			ChangeNote:       "Seeded from blueprint " + bp.Name,
			Tags:             seed.Tags,
			OwnerAccountID:   actor.AccountID,
			LifecycleStatus:  api.LifecyclePublished,
			CustomProperties: seed.Properties,
			Actor:            actor,
			Now:              now,
		})
	}
	if len(bp.PropertyFields) > 0 {
		_, _ = s.PutPropertySchema(ctx, spaceID, bp.PropertyFields, actor, now) // Best-effort property schema install during blueprint scaffolding.
	}
}

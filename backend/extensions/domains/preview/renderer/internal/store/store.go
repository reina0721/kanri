package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

const (
	OwnerID          = "domains.preview"
	colArtifacts     = "preview_artifacts"
	maxSourceReadLen = 64 << 20 // 64 MiB bounded conversion limit
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type artifactDoc struct {
	SourceSHA256  string `ds:"sourceSha256"`
	Status        string `ds:"status"`
	PDFBlobHash   string `ds:"pdfBlobHash,omitempty"`
	ThumbBlobHash string `ds:"thumbBlobHash,omitempty"`
	PageCount     int    `ds:"pageCount"`
	ErrorCode     string `ds:"errorCode,omitempty"`
	UpdatedAt     int64  `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colArtifacts},
		Order:       48,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colArtifacts,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "uniq_preview_source_sha256",
					Keys:   []datastore.IndexKey{{Field: "sourceSha256"}},
					Unique: true,
				},
				{
					Name: "idx_preview_updated",
					Keys: []datastore.IndexKey{{Field: "updatedAt", Desc: true}},
				},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	Engine     docpreview.Engine
	Blobs      BlobStore
	Metadata   MetadataReader
	ACL        ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type Service struct {
	handle     datastore.Handle
	engine     docpreview.Engine
	blobs      BlobStore
	metadata   MetadataReader
	acl        ACLEvaluator
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
}

func New(d Deps) *Service {
	return &Service{
		handle:     d.Handle,
		engine:     d.Engine,
		blobs:      d.Blobs,
		metadata:   d.Metadata,
		acl:        d.ACL,
		enqueuer:   d.Enqueuer,
		runtimeCfg: d.RuntimeCfg,
		clock:      d.Clock,
	}
}

func (s *Service) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Service) Supports(mimeType, filename string) bool {
	if s == nil || s.engine == nil {
		return false
	}
	return s.engine.SupportsConvert(mimeType, filename)
}

func isPDF(mimeType, filename string) bool {
	return strings.EqualFold(strings.TrimSpace(mimeType), "application/pdf") ||
		strings.EqualFold(path.Ext(filename), ".pdf")
}

// Render implements docpreview.Converter for inline preview streaming in domains/storage/blobs.
func (s *Service) Render(ctx context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error) {
	if s == nil || s.engine == nil || s.blobs == nil {
		return docpreview.RenderOutput{}, docpreview.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return docpreview.RenderOutput{}, docpreview.ErrUnavailable
	}
	if !s.engine.SupportsConvert(in.MIMEType, in.Filename) {
		return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
	}

	var pdfBytes []byte
	var pageCount int
	if isPDF(in.MIMEType, in.Filename) {
		// If no dynamic watermark is needed for native PDF, let caller stream directly with Range support.
		if strings.TrimSpace(in.WatermarkText) == "" || !cfg.WatermarkEnabled {
			return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
		}
		raw, _, err := s.blobs.ReadBounded(ctx, in.SHA256, maxSourceReadLen)
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		pdfBytes = raw
		if n, pErr := s.engine.PageCount(ctx, pdfBytes); pErr == nil {
			pageCount = n
		}
	} else {
		st, err := s.ensureRendered(ctx, in.SHA256, in.Filename, in.MIMEType, false)
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		if st.PDFBlobHash == "" {
			return docpreview.RenderOutput{}, docpreview.ErrUnavailable
		}
		raw, _, err := s.blobs.ReadBounded(ctx, st.PDFBlobHash, maxSourceReadLen)
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		pdfBytes = raw
		pageCount = st.PageCount
	}

	watermarked := false
	if strings.TrimSpace(in.WatermarkText) != "" && cfg.WatermarkEnabled {
		wmBytes, err := s.engine.WatermarkPDF(ctx, docpreview.WatermarkRequest{
			PDF:      pdfBytes,
			Text:     in.WatermarkText,
			Opacity:  cfg.WatermarkOpacity,
			Rotation: cfg.WatermarkRotation,
			FontSize: cfg.WatermarkFontSize,
		})
		if err == nil && len(wmBytes) > 0 {
			pdfBytes = wmBytes
			watermarked = true
		}
	}

	return docpreview.RenderOutput{
		Body:        io.NopCloser(bytes.NewReader(pdfBytes)),
		MIMEType:    "application/pdf",
		SizeBytes:   int64(len(pdfBytes)),
		PageCount:   pageCount,
		Watermarked: watermarked,
	}, nil
}

func (s *Service) requireNodeCap(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, capName string) (NodeDetail, error) {
	if s.metadata == nil {
		return NodeDetail{}, api.ErrUnavailable
	}
	node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		return NodeDetail{}, err
	}
	if !node.Exists || node.Kind != "file" || node.BlobHash == "" {
		return NodeDetail{}, api.ErrNotFound
	}
	if !superAdmin {
		if s.acl == nil {
			return NodeDetail{}, api.ErrForbidden
		}
		dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
			SpaceID:     spaceID,
			NodeID:      nodeID,
			AncestorIDs: node.AncestorIDs,
			AccountID:   accountID,
			SuperAdmin:  false,
		})
		if err != nil {
			return NodeDetail{}, api.ErrForbidden
		}
		if !slices.Contains(dec.Capabilities, capName) {
			return NodeDetail{}, api.ErrForbidden
		}
	}
	return node, nil
}

func (s *Service) GetNodePreviewStatus(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (api.ArtifactStatus, error) {
	node, err := s.requireNodeCap(ctx, spaceID, nodeID, accountID, superAdmin, "preview")
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	art, found, err := s.getArtifact(ctx, node.BlobHash)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	if found {
		return toArtifactStatus(art), nil
	}
	if s.engine != nil && !s.engine.SupportsConvert(node.MIMEType, node.Name) {
		return api.ArtifactStatus{
			SourceSHA256: node.BlobHash,
			Status:       api.StatusUnsupported,
		}, nil
	}
	return api.ArtifactStatus{
		SourceSHA256: node.BlobHash,
		Status:       api.StatusPending,
	}, nil
}

func (s *Service) TriggerNodeRender(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool) (api.ArtifactStatus, error) {
	node, err := s.requireNodeCap(ctx, spaceID, nodeID, accountID, superAdmin, "preview")
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	if !s.engine.SupportsConvert(node.MIMEType, node.Name) && !strings.HasPrefix(strings.ToLower(node.MIMEType), "image/") {
		return api.ArtifactStatus{
			SourceSHA256: node.BlobHash,
			Status:       api.StatusUnsupported,
		}, nil
	}
	if !force {
		if art, found, err := s.getArtifact(ctx, node.BlobHash); err == nil && found && art.Status == api.StatusReady {
			return toArtifactStatus(art), nil
		}
	}
	// If job enqueuer is available and caller isn't forcing sync, enqueue background rendering and record pending.
	if s.enqueuer != nil && !force {
		if err := s.EnqueueRender(ctx, node.BlobHash, node.Name, node.MIMEType); err == nil {
			now := clock.Now(s.clock).UnixMilli()
			_ = s.upsertArtifact(ctx, artifactDoc{
				SourceSHA256: node.BlobHash,
				Status:       api.StatusPending,
				UpdatedAt:    now,
			})
			return api.ArtifactStatus{
				SourceSHA256: node.BlobHash,
				Status:       api.StatusPending,
				UpdatedAt:    now,
			}, nil
		}
	}
	return s.RenderBlob(ctx, node.BlobHash, node.Name, node.MIMEType, force)
}

func (s *Service) GetNodeThumbnail(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) ([]byte, string, error) {
	node, err := s.requireNodeCap(ctx, spaceID, nodeID, accountID, superAdmin, "browse")
	if err != nil {
		return nil, "", err
	}
	if s.engine == nil || s.blobs == nil {
		return nil, "", api.ErrUnavailable
	}
	if art, found, err := s.getArtifact(ctx, node.BlobHash); err == nil && found && art.ThumbBlobHash != "" {
		raw, info, rErr := s.blobs.ReadBounded(ctx, art.ThumbBlobHash, 8<<20)
		if rErr == nil && len(raw) > 0 {
			mt := info.MIMEType
			if mt == "" {
				mt = "image/png"
			}
			return raw, mt, nil
		}
	}
	st, err := s.RenderBlob(ctx, node.BlobHash, node.Name, node.MIMEType, false)
	if err != nil {
		return nil, "", err
	}
	if st.ThumbBlobHash == "" {
		return nil, "", api.ErrNotFound
	}
	raw, info, err := s.blobs.ReadBounded(ctx, st.ThumbBlobHash, 8<<20)
	if err != nil {
		return nil, "", err
	}
	mt := info.MIMEType
	if mt == "" {
		mt = "image/png"
	}
	return raw, mt, nil
}

func (s *Service) GetNodePreviewPage(ctx context.Context, spaceID, nodeID string, actor api.WatermarkActor, superAdmin bool, page int) ([]byte, bool, error) {
	if page < 1 {
		return nil, false, api.ErrInvalidInput
	}
	node, err := s.requireNodeCap(ctx, spaceID, nodeID, actor.AccountID, superAdmin, "preview")
	if err != nil {
		return nil, false, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return nil, false, api.ErrUnavailable
	}
	var pdfBytes []byte
	if isPDF(node.MIMEType, node.Name) {
		raw, _, err := s.blobs.ReadBounded(ctx, node.BlobHash, maxSourceReadLen)
		if err != nil {
			return nil, false, err
		}
		pdfBytes = raw
	} else {
		if !s.engine.SupportsConvert(node.MIMEType, node.Name) {
			return nil, false, api.ErrUnsupportedFormat
		}
		st, err := s.ensureRendered(ctx, node.BlobHash, node.Name, node.MIMEType, false)
		if err != nil {
			return nil, false, err
		}
		if st.PDFBlobHash == "" {
			return nil, false, api.ErrUnavailable
		}
		raw, _, err := s.blobs.ReadBounded(ctx, st.PDFBlobHash, maxSourceReadLen)
		if err != nil {
			return nil, false, err
		}
		pdfBytes = raw
	}

	pageBytes, err := s.engine.ExtractPagePDF(ctx, pdfBytes, page)
	if err != nil {
		return nil, false, api.ErrNotFound
	}

	watermarked := false
	if cfg.WatermarkEnabled && s.metadata != nil {
		if spaceBrief, bErr := s.metadata.GetSpaceBrief(ctx, spaceID); bErr == nil && spaceBrief.Exists && spaceBrief.WatermarkEnabled {
			wmText := formatWatermark(spaceBrief.WatermarkTemplate, actor, spaceBrief.Name, node.Name, clock.Now(s.clock))
			if wmText != "" {
				if wm, wErr := s.engine.WatermarkPDF(ctx, docpreview.WatermarkRequest{
					PDF:      pageBytes,
					Text:     wmText,
					Opacity:  cfg.WatermarkOpacity,
					Rotation: cfg.WatermarkRotation,
					FontSize: cfg.WatermarkFontSize,
				}); wErr == nil && len(wm) > 0 {
					pageBytes = wm
					watermarked = true
				}
			}
		}
	}
	return pageBytes, watermarked, nil
}

func (s *Service) ensureRendered(ctx context.Context, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	if !force {
		if art, found, err := s.getArtifact(ctx, sha256); err == nil && found && art.Status == api.StatusReady && art.PDFBlobHash != "" {
			return toArtifactStatus(art), nil
		}
	}
	return s.RenderBlob(ctx, sha256, filename, mimeType, force)
}

func (s *Service) RenderBlob(ctx context.Context, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	if strings.TrimSpace(sha256) == "" {
		return api.ArtifactStatus{}, api.ErrInvalidInput
	}
	if s.engine == nil || s.blobs == nil {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	if !force {
		if art, found, err := s.getArtifact(ctx, sha256); err == nil && found && art.Status == api.StatusReady {
			return toArtifactStatus(art), nil
		}
	}
	raw, info, err := s.blobs.ReadBounded(ctx, sha256, maxSourceReadLen)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	if mimeType == "" {
		mimeType = info.MIMEType
	}
	now := clock.Now(s.clock).UnixMilli()
	doc := artifactDoc{
		SourceSHA256: sha256,
		Status:       api.StatusReady,
		UpdatedAt:    now,
	}

	if s.engine.SupportsConvert(mimeType, filename) {
		if isPDF(mimeType, filename) {
			doc.PDFBlobHash = sha256
			if pages, pErr := s.engine.PageCount(ctx, raw); pErr == nil {
				doc.PageCount = pages
			} else {
				doc.PageCount = 1
			}
		} else {
			res, convErr := s.engine.ConvertToPDF(ctx, docpreview.ConvertRequest{
				Data:     raw,
				Filename: filename,
				MIMEType: mimeType,
				MaxPages: cfg.MaxPages,
			})
			if convErr != nil {
				doc.Status = api.StatusFailed
				doc.ErrorCode = "conversion_failed"
				_ = s.upsertArtifact(ctx, doc)
				return toArtifactStatus(doc), convErr
			}
			pdfBlob, putErr := s.blobs.PutBytes(ctx, res.PDF, "application/pdf", "system:preview", now)
			if putErr != nil {
				return api.ArtifactStatus{}, putErr
			}
			doc.PDFBlobHash = pdfBlob.SHA256
			doc.PageCount = res.PageCount
		}
	}

	// Always generate thumbnail (image resize or document cover card).
	thumbRes, tErr := s.engine.GenerateThumbnail(ctx, docpreview.ThumbnailRequest{
		Data:      raw,
		Filename:  filename,
		MIMEType:  mimeType,
		MaxWidth:  cfg.ThumbnailMaxSize,
		MaxHeight: cfg.ThumbnailMaxSize,
	})
	if tErr == nil && len(thumbRes.Data) > 0 {
		mt := thumbRes.MIMEType
		if mt == "" {
			mt = "image/png"
		}
		if tb, pErr := s.blobs.PutBytes(ctx, thumbRes.Data, mt, "system:preview", now); pErr == nil {
			doc.ThumbBlobHash = tb.SHA256
		}
	}

	if doc.PDFBlobHash == "" && doc.ThumbBlobHash == "" {
		doc.Status = api.StatusUnsupported
	}
	if err := s.upsertArtifact(ctx, doc); err != nil {
		return api.ArtifactStatus{}, err
	}
	return toArtifactStatus(doc), nil
}

type renderJobPayload struct {
	SHA256   string `json:"sha256"`
	Filename string `json:"filename"`
	MIMEType string `json:"mimeType"`
}

func (s *Service) EnqueueRender(ctx context.Context, sha256, filename, mimeType string) error {
	if s.enqueuer == nil || strings.TrimSpace(sha256) == "" {
		return nil
	}
	raw, err := json.Marshal(renderJobPayload{
		SHA256:   sha256,
		Filename: filename,
		MIMEType: mimeType,
	})
	if err != nil {
		return err
	}
	_, err = s.enqueuer.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "preview.render",
		Payload:     raw,
		DedupeKey:   "preview.render:" + sha256,
		MaxAttempts: 3,
	})
	return err
}

func (s *Service) HandleRenderJob(ctx context.Context, payload []byte) error {
	var p renderJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if p.SHA256 == "" {
		return nil
	}
	_, err := s.RenderBlob(ctx, p.SHA256, p.Filename, p.MIMEType, false)
	return err
}

func (s *Service) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	cur, err := st.Collection(colArtifacts).Find(ctx, datastore.All())
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release preview artifact cursor after blob-GC usage scan completes.
		_ = cur.Close(ctx)
	}()
	out := make(map[string]struct{})
	for cur.Next(ctx) {
		var doc artifactDoc
		if err := cur.Decode(&doc); err != nil {
			continue
		}
		if doc.PDFBlobHash != "" {
			out[doc.PDFBlobHash] = struct{}{}
		}
		if doc.ThumbBlobHash != "" {
			out[doc.ThumbBlobHash] = struct{}{}
		}
	}
	return out, cur.Err()
}

func (s *Service) getArtifact(ctx context.Context, sha256 string) (artifactDoc, bool, error) {
	st, err := s.ds()
	if err != nil {
		return artifactDoc{}, false, err
	}
	var doc artifactDoc
	found, err := st.Collection(colArtifacts).FindOne(ctx, datastore.Eq("sourceSha256", sha256), &doc)
	if err != nil {
		return artifactDoc{}, false, err
	}
	return doc, found, nil
}

func (s *Service) upsertArtifact(ctx context.Context, doc artifactDoc) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, err = st.Collection(colArtifacts).UpdateOne(
		ctx,
		datastore.Eq("sourceSha256", doc.SourceSHA256),
		datastore.NewUpdate().
			Set("sourceSha256", doc.SourceSHA256).
			Set("status", doc.Status).
			Set("pdfBlobHash", doc.PDFBlobHash).
			Set("thumbBlobHash", doc.ThumbBlobHash).
			Set("pageCount", doc.PageCount).
			Set("errorCode", doc.ErrorCode).
			Set("updatedAt", doc.UpdatedAt),
		datastore.WithUpsert(true),
	)
	return err
}

func toArtifactStatus(doc artifactDoc) api.ArtifactStatus {
	return api.ArtifactStatus{
		SourceSHA256:  doc.SourceSHA256,
		Status:        doc.Status,
		PDFBlobHash:   doc.PDFBlobHash,
		ThumbBlobHash: doc.ThumbBlobHash,
		PageCount:     doc.PageCount,
		ErrorCode:     doc.ErrorCode,
		UpdatedAt:     doc.UpdatedAt,
	}
}

func formatWatermark(tmpl string, actor api.WatermarkActor, spaceName, fileName string, now time.Time) string {
	t := strings.TrimSpace(tmpl)
	if t == "" {
		t = "{userName} ({uid}) {date}"
	}
	userName := strings.TrimSpace(actor.UserName)
	if userName == "" {
		userName = strings.TrimSpace(actor.Email)
	}
	if userName == "" {
		userName = actor.AccountID
	}
	uidStr := ""
	if actor.UID > 0 {
		uidStr = strconv.FormatInt(actor.UID, 10)
	} else {
		uidStr = actor.AccountID
	}
	utc := now.UTC()
	rep := strings.NewReplacer(
		"{userName}", userName,
		"{uid}", uidStr,
		"{email}", actor.Email,
		"{date}", utc.Format("2006-01-02"),
		"{timestamp}", utc.Format(time.RFC3339),
		"{spaceName}", spaceName,
		"{fileName}", fileName,
	)
	out := strings.TrimSpace(rep.Replace(t))
	if out == "" {
		return fmt.Sprintf("%s %s", userName, utc.Format("2006-01-02"))
	}
	return out
}

// Keep errors import used for clear sentinel wrapping if needed.
var _ = errors.Is

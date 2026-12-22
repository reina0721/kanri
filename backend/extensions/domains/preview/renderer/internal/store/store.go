package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

const (
	OwnerID      = "domains.preview"
	colArtifacts = "preview_artifacts"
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

type blobRangeOpener interface {
	OpenBlobRange(ctx context.Context, sha256 string, offset, length int64) (io.ReadCloser, BlobInfo, error)
}

type linearizerReporter interface {
	LinearizerAvailable() bool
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

type WatermarkRenderer interface {
	RenderViewerWatermark(ctx context.Context, template, spaceName, fileName, accountID string, uid int64, clientIP string, now time.Time) string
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

type SensitivityPolicy = struct {
	LabelID           string
	Key               string
	Name              string
	Color             string
	Rank              int
	ForceWatermark    bool
	ForbidPublicShare bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCidrs      []string
}

type SensitivityResolver interface {
	ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (SensitivityPolicy, error)
}

type rasterPolicyResolver interface {
	RequiresRasterPreview(ctx context.Context, labelIDs []string) (bool, error)
}

type NodeVersionDetail = struct {
	Exists    bool
	VersionNo int64
	BlobHash  string
	SizeBytes int64
	MIMEType  string
	Name      string
}

type versionDetailReader interface {
	GetNodeVersionDetail(ctx context.Context, spaceID, nodeID string, versionNo int64) (NodeVersionDetail, error)
}

type sensitivityLabelIDsReader interface {
	GetNodeSensitivityLabelIDs(ctx context.Context, spaceID, nodeID string) ([]string, error)
}

type artifactDoc struct {
	SourceSHA256          string `ds:"sourceSha256"`
	Status                string `ds:"status"`
	PDFBlobHash           string `ds:"pdfBlobHash,omitempty"`
	ThumbBlobHash         string `ds:"thumbBlobHash,omitempty"`
	SheetSnapshotBlobHash string `ds:"sheetSnapshotBlobHash,omitempty"`
	SlidesMetaJSON        string `ds:"slidesMetaJson,omitempty"`
	RasterPagesJSON       string `ds:"rasterPagesJson,omitempty"`
	PageCount             int    `ds:"pageCount"`
	ArtifactSizeBytes     int64  `ds:"artifactSizeBytes,omitempty"`
	ConverterEngine       string `ds:"converterEngine,omitempty"`
	EngineVersion         string `ds:"engineVersion,omitempty"`
	RenderProfileHash     string `ds:"renderProfileHash,omitempty"`
	ErrorCode             string `ds:"errorCode,omitempty"`
	ErrorDetail           string `ds:"errorDetail,omitempty"`
	SourceFilename        string `ds:"sourceFilename,omitempty"`
	SourceMIMEType        string `ds:"sourceMimeType,omitempty"`
	DocMetaJSON           string `ds:"docMetaJson,omitempty"`
	OCRText               string `ds:"ocrText,omitempty"`
	OCRStatus             string `ds:"ocrStatus,omitempty"`
	OCREngine             string `ds:"ocrEngine,omitempty"`
	OCRUpdatedAt          int64  `ds:"ocrUpdatedAt,omitempty"`
	LastAccessedAt        int64  `ds:"lastAccessedAt,omitempty"`
	UpdatedAt             int64  `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colArtifacts},
		Order:       48,
	}.WithSchemas(Schemas(), nil)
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
				{
					Name: "idx_preview_last_accessed",
					Keys: []datastore.IndexKey{{Field: "lastAccessedAt"}},
				},
			},
		},
	}
}

type Deps struct {
	Handle      datastore.Handle
	Engine      docpreview.Engine
	Blobs       BlobStore
	Metadata    MetadataReader
	Watermarks  WatermarkRenderer
	ACL         ACLEvaluator
	Sensitivity SensitivityResolver
	Enqueuer    jobs.Enqueuer
	Events      domainevents.Dispatcher
	RuntimeCfg  runtimecfg.Reader
	Cache       hotcache.Factory
	Clock       clock.Source
}

type Service struct {
	handle      datastore.Handle
	engine      docpreview.Engine
	blobs       BlobStore
	metadata    MetadataReader
	watermarks  WatermarkRenderer
	acl         ACLEvaluator
	sensitivity SensitivityResolver
	enqueuer    jobs.Enqueuer
	eventsMu    sync.RWMutex
	events      domainevents.Dispatcher
	runtimeCfg  runtimecfg.Reader
	clock       clock.Source

	sheetCache     hotcache.Namespace
	metaCache      hotcache.Namespace
	pageCache      hotcache.Namespace
	rasterCache    hotcache.Namespace
	renderCoalesce hotcache.Namespace
}

func New(d Deps) *Service {
	s := &Service{
		handle:      d.Handle,
		engine:      d.Engine,
		blobs:       d.Blobs,
		metadata:    d.Metadata,
		watermarks:  d.Watermarks,
		acl:         d.ACL,
		sensitivity: d.Sensitivity,
		enqueuer:    d.Enqueuer,
		events:      d.Events,
		runtimeCfg:  d.RuntimeCfg,
		clock:       d.Clock,
	}
	if d.Cache != nil {
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:          "preview.sheets",
			MaxEntries:    64,
			MaxBytes:      64 << 20,
			MaxEntryBytes: 16 << 20,
			DefaultTTL:    10 * time.Minute,
			LoadTimeout:   20 * time.Second,
		}); err == nil {
			s.sheetCache = ns
		}
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:        "preview.meta",
			MaxEntries:  512,
			DefaultTTL:  5 * time.Minute,
			LoadTimeout: 10 * time.Second,
		}); err == nil {
			s.metaCache = ns
		}
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:          "preview.pages",
			MaxEntries:    256,
			MaxBytes:      48 << 20,
			MaxEntryBytes: 4 << 20,
			DefaultTTL:    5 * time.Minute,
			LoadTimeout:   15 * time.Second,
		}); err == nil {
			s.pageCache = ns
		}
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:          "preview.raster",
			MaxEntries:    128,
			MaxBytes:      32 << 20,
			MaxEntryBytes: 4 << 20,
			DefaultTTL:    5 * time.Minute,
			LoadTimeout:   45 * time.Second,
		}); err == nil {
			s.rasterCache = ns
		}
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:        "preview.render",
			MaxEntries:  128,
			DefaultTTL:  0,
			LoadTimeout: 120 * time.Second,
		}); err == nil {
			s.renderCoalesce = ns
		}
	}
	return s
}

func (s *Service) purgeL1Caches() {
	if s == nil {
		return
	}
	if s.sheetCache != nil {
		s.sheetCache.Purge()
	}
	if s.metaCache != nil {
		s.metaCache.Purge()
	}
	if s.pageCache != nil {
		s.pageCache.Purge()
	}
	if s.rasterCache != nil {
		s.rasterCache.Purge()
	}
}

// SetEvents attaches an optional domainevents.Dispatcher after platform.domainevents.bus
// finishes collecting passive domainevents.listeners@1 contributions (breaking assembly cycles).
func (s *Service) SetEvents(d domainevents.Dispatcher) {
	if s == nil {
		return
	}
	s.eventsMu.Lock()
	s.events = d
	s.eventsMu.Unlock()
}

func (s *Service) eventDispatcher() domainevents.Dispatcher {
	if s == nil {
		return nil
	}
	s.eventsMu.RLock()
	d := s.events
	s.eventsMu.RUnlock()
	return d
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

func isWatermarkableImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif", "image/bmp", "image/x-ms-bmp", "image/tiff":
		return true
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".png", ".jpg", ".jpeg", ".jfif", ".webp", ".gif", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

func isTranscodeRequiredImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if mt == "image/tiff" {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	return ext == ".tif" || ext == ".tiff"
}

func isOCRImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/tiff", "image/bmp":
		return true
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff", ".bmp":
		return true
	}
	return false
}

// CacheMaxAgeSeconds returns the configured browser private cache TTL (seconds) for previews/thumbnails.
func (s *Service) CacheMaxAgeSeconds(ctx context.Context) int {
	if s == nil {
		return cfgpkg.Defaults().CacheMaxAgeSeconds
	}
	return cfgpkg.Load(ctx, s.runtimeCfg).CacheMaxAgeSeconds
}

// WatermarkedCacheMaxAgeSeconds returns the configured browser private cache TTL (seconds) for watermarked media.
func (s *Service) WatermarkedCacheMaxAgeSeconds(ctx context.Context) int {
	if s == nil {
		return cfgpkg.Defaults().WatermarkedCacheMaxAgeSeconds
	}
	return cfgpkg.Load(ctx, s.runtimeCfg).WatermarkedCacheMaxAgeSeconds
}

// Render implements docpreview.Converter for inline preview and controlled download watermarking
// in domains/storage/blobs.
func (s *Service) Render(ctx context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error) {
	if s == nil {
		return docpreview.RenderOutput{}, docpreview.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	nativePDF := isPDF(in.MIMEType, in.Filename)
	nativeImage := isWatermarkableImage(in.MIMEType, in.Filename)
	hasWatermarkText := strings.TrimSpace(in.WatermarkText) != ""
	needsWatermark := hasWatermarkText && cfg.WatermarkEnabled
	tieredClientOverlay := cfg.WatermarkDeliveryMode != docpreview.WatermarkDeliveryServerAlways &&
		in.AllowClientWatermark && !in.ForDownload && !in.EnforceWatermarkPolicy
	if tieredClientOverlay {
		needsWatermark = false
	}

	// Raster image watermarking & non-browser format transcoding path (PNG/JPEG/WebP/GIF/BMP/TIFF).
	if nativeImage {
		needsImageWatermark := needsWatermark && cfg.ImageWatermarkEnabled
		needsImageTranscode := isTranscodeRequiredImage(in.MIMEType, in.Filename)
		if !needsImageWatermark && !needsImageTranscode {
			return docpreview.RenderOutput{UseOriginalPDF: true}, nil
		}
		if !cfg.Enabled || s.engine == nil || s.blobs == nil {
			return docpreview.RenderOutput{}, docpreview.ErrUnavailable
		}
		imgEng, ok := s.engine.(docpreview.ImageWatermarker)
		if !ok || !imgEng.SupportsImageWatermark(in.MIMEType, in.Filename) {
			return docpreview.RenderOutput{}, docpreview.ErrUnavailable
		}
		raw, _, err := s.blobs.ReadBounded(ctx, in.SHA256, cfg.MaxSourceBytes())
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		wmText := ""
		if needsImageWatermark {
			wmText = in.WatermarkText
		}
		wmRes, err := imgEng.WatermarkImage(ctx, docpreview.ImageWatermarkRequest{
			Data:     raw,
			MIMEType: in.MIMEType,
			Filename: in.Filename,
			Text:     wmText,
			Opacity:  cfg.WatermarkOpacity,
			Rotation: cfg.WatermarkRotation,
			FontSize: cfg.WatermarkFontSize,
			Tiled:    cfg.WatermarkTiled,
		})
		if err != nil || len(wmRes.Data) == 0 {
			if needsImageTranscode {
				if errors.Is(err, docpreview.ErrFontUnavailable) {
					return docpreview.RenderOutput{}, docpreview.ErrFontUnavailable
				}
				return docpreview.RenderOutput{}, docpreview.ErrUnavailable
			}
			if cfg.FailClosedOnWatermarkError || in.EnforceWatermarkPolicy {
				if errors.Is(err, docpreview.ErrFontUnavailable) {
					return docpreview.RenderOutput{}, docpreview.ErrFontUnavailable
				}
				return docpreview.RenderOutput{}, docpreview.ErrUnavailable
			}
			return docpreview.RenderOutput{UseOriginalPDF: true}, nil
		}
		outMIME := wmRes.MIMEType
		if outMIME == "" {
			outMIME = "image/png"
		}
		return docpreview.RenderOutput{
			Body:        io.NopCloser(bytes.NewReader(wmRes.Data)),
			MIMEType:    outMIME,
			SizeBytes:   int64(len(wmRes.Data)),
			Watermarked: needsImageWatermark,
		}, nil
	}

	if nativePDF && !needsWatermark {
		return docpreview.RenderOutput{UseOriginalPDF: true}, nil
	}
	if in.ForDownload && !nativePDF && !in.ExportPDF {
		return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
	}
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return docpreview.RenderOutput{}, docpreview.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(in.Filename) {
		return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
	}
	if !s.engine.SupportsConvert(in.MIMEType, in.Filename) {
		return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
	}

	var pdfBytes []byte
	var pageCount int
	if nativePDF {
		// If no dynamic watermark is needed for native PDF, let caller stream directly with Range support.
		if !needsWatermark {
			return docpreview.RenderOutput{UseOriginalPDF: true}, nil
		}
		raw, _, err := s.blobs.ReadBounded(ctx, in.SHA256, cfg.MaxSourceBytes())
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		pdfBytes = raw
		if n, pErr := s.engine.PageCount(ctx, pdfBytes); pErr == nil {
			pageCount = n
		}
	} else {
		if cfg.ConversionStrategy == docpreview.StrategyClientOnly {
			return docpreview.RenderOutput{}, docpreview.ErrUnsupportedFormat
		}
		st, err := s.ensureRendered(ctx, "", "", in.SHA256, in.Filename, in.MIMEType, false)
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		if st.PDFBlobHash == "" {
			return docpreview.RenderOutput{}, docpreview.ErrUnavailable
		}
		// Zero-copy CAS Range pass-through when server-side watermarking is not required
		// (or delegated to hardened client WatermarkShield in tiered mode).
		if !needsWatermark && !in.ForDownload {
			return docpreview.RenderOutput{
				BlobSHA256: st.PDFBlobHash,
				MIMEType:   "application/pdf",
				PageCount:  st.PageCount,
			}, nil
		}
		raw, _, err := s.blobs.ReadBounded(ctx, st.PDFBlobHash, max(cfg.MaxSourceBytes(), 128<<20))
		if err != nil {
			return docpreview.RenderOutput{}, err
		}
		pdfBytes = raw
		pageCount = st.PageCount
	}

	watermarked := false
	useOriginalOnSkip := false
	if needsWatermark {
		wmBytes, err := s.engine.WatermarkPDF(ctx, docpreview.WatermarkRequest{
			PDF:      pdfBytes,
			Text:     in.WatermarkText,
			Opacity:  cfg.WatermarkOpacity,
			Rotation: cfg.WatermarkRotation,
			FontSize: cfg.WatermarkFontSize,
			Tiled:    cfg.WatermarkTiled,
		})
		if err == nil && len(wmBytes) > 0 {
			pdfBytes = wmBytes
			watermarked = true
		} else if cfg.FailClosedOnWatermarkError || in.EnforceWatermarkPolicy {
			if errors.Is(err, docpreview.ErrFontUnavailable) {
				return docpreview.RenderOutput{}, docpreview.ErrFontUnavailable
			}
			return docpreview.RenderOutput{}, docpreview.ErrUnavailable
		} else {
			useOriginalOnSkip = nativePDF
		}
	}

	return docpreview.RenderOutput{
		Body:           io.NopCloser(bytes.NewReader(pdfBytes)),
		MIMEType:       "application/pdf",
		SizeBytes:      int64(len(pdfBytes)),
		PageCount:      pageCount,
		Watermarked:    watermarked,
		UseOriginalPDF: useOriginalOnSkip,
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
	return s.GetNodePreviewStatusVersion(ctx, spaceID, nodeID, accountID, superAdmin, 0)
}

func (s *Service) TriggerNodeRender(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool) (api.ArtifactStatus, error) {
	return s.TriggerNodeRenderVersion(ctx, spaceID, nodeID, accountID, superAdmin, force, 0)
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
		s.touchArtifactAccess(ctx, art)
		raw, info, rErr := s.blobs.ReadBounded(ctx, art.ThumbBlobHash, 8<<20)
		if rErr == nil && len(raw) > 0 {
			mt := info.MIMEType
			if mt == "" {
				mt = "image/png"
			}
			return raw, mt, nil
		}
	}
	st, err := s.renderBlob(ctx, spaceID, nodeID, node.BlobHash, node.Name, node.MIMEType, false)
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
	res, err := s.GetNodePreviewPageEx(ctx, spaceID, nodeID, actor, superAdmin, page, api.PreviewPageOptions{Format: "pdf"})
	if err != nil {
		return nil, false, err
	}
	return res.Data, res.Watermarked, nil
}

func (s *Service) ensureRendered(ctx context.Context, spaceID, nodeID, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !force {
		if art, found, err := s.getArtifact(ctx, sha256); err == nil && found && art.Status == api.StatusReady && art.PDFBlobHash != "" {
			if !shouldUpgradeBuiltinArtifact(art, cfg, mimeType, filename) {
				s.touchArtifactAccess(ctx, art)
				return toArtifactStatus(art), nil
			}
			force = true
		}
	}
	return s.renderBlob(ctx, spaceID, nodeID, sha256, filename, mimeType, force)
}

func shouldUpgradeBuiltinArtifact(art artifactDoc, cfg cfgpkg.Settings, mimeType, filename string) bool {
	if isPDF(mimeType, filename) {
		return false
	}
	if art.ConverterEngine != "" && art.ConverterEngine != docpreview.EngineBuiltin {
		return false
	}
	if cfg.ConversionStrategy == docpreview.StrategyBuiltinOnly {
		return false
	}
	hasHigherFidelity := (cfg.ExternalServiceURL != "" && (cfg.EnableExternalFallback ||
		cfg.ConversionStrategy == docpreview.StrategyExternalPreferred ||
		cfg.ConversionStrategy == docpreview.StrategyExternalRequired)) ||
		strings.TrimSpace(cfg.LibreOfficeBinPath) != "" ||
		cfg.ConversionStrategy == docpreview.StrategyLibreOfficeCLI
	if !hasHigherFidelity {
		return false
	}
	return art.RenderProfileHash != cfg.RenderProfileHash()
}

func (s *Service) RenderBlob(ctx context.Context, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	return s.renderBlob(ctx, "", "", sha256, filename, mimeType, force)
}

func (s *Service) renderBlob(ctx context.Context, spaceID, nodeID, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	if strings.TrimSpace(sha256) == "" {
		return api.ArtifactStatus{}, api.ErrInvalidInput
	}
	if force {
		s.purgeL1Caches()
		return s.renderBlobDirect(ctx, spaceID, nodeID, sha256, filename, mimeType, true)
	}
	// Coalesce concurrent conversion requests for the same content-addressed blob via hotcache.
	// Returning TTL < 0 bypasses L1 storage while coalescing concurrent in-flight callers.
	return hotcache.Load(ctx, s.renderCoalesce, sha256, func(loadCtx context.Context) (api.ArtifactStatus, int64, time.Duration, error) {
		cfg := cfgpkg.Load(loadCtx, s.runtimeCfg)
		timeout := time.Duration(max(cfg.ExternalTimeoutSeconds*2, 120)) * time.Second
		workCtx, cancel := context.WithTimeout(context.WithoutCancel(loadCtx), timeout)
		defer cancel()
		st, err := s.renderBlobDirect(workCtx, spaceID, nodeID, sha256, filename, mimeType, false)
		return st, 0, -1, err
	})
}

func (s *Service) renderBlobDirect(ctx context.Context, spaceID, nodeID, sha256, filename, mimeType string, force bool) (api.ArtifactStatus, error) {
	if s.engine == nil || s.blobs == nil {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	if cfg.ConversionStrategy == docpreview.StrategyClientOnly && !isPDF(mimeType, filename) && !isOCRImage(mimeType, filename) {
		return api.ArtifactStatus{
			SourceSHA256:   sha256,
			Status:         api.StatusUnsupported,
			ErrorCode:      docpreview.ErrorCodeClientOnly,
			SourceFilename: filename,
			SourceMIMEType: mimeType,
		}, nil
	}
	if !cfg.IsFormatAllowed(filename) {
		return api.ArtifactStatus{
			SourceSHA256:   sha256,
			Status:         api.StatusUnsupported,
			ErrorCode:      "format_disabled",
			SourceFilename: filename,
			SourceMIMEType: mimeType,
		}, api.ErrFormatDisabled
	}
	existing, existingFound, _ := s.getArtifact(ctx, sha256)
	if !force && existingFound && existing.Status == api.StatusReady && !shouldUpgradeBuiltinArtifact(existing, cfg, mimeType, filename) {
		if !s.needsOCRForArtifact(ctx, mimeType, filename, existing) {
			return toArtifactStatus(existing), nil
		}
		raw, info, err := s.blobs.ReadBounded(ctx, sha256, cfg.MaxSourceBytes())
		if err != nil {
			return api.ArtifactStatus{}, err
		}
		if mimeType == "" {
			mimeType = info.MIMEType
		}
		now := clock.Now(s.clock).UnixMilli()
		ocrCompleted := s.populateOCR(ctx, &existing, raw, mimeType, filename, now)
		existing.UpdatedAt = now
		if err := s.upsertArtifact(ctx, existing); err != nil {
			return api.ArtifactStatus{}, err
		}
		if ocrCompleted {
			s.publishOCRCompleted(ctx, spaceID, nodeID, existing, now)
		}
		return toArtifactStatus(existing), nil
	}
	maxBytes := cfg.MaxSourceBytes()
	raw, info, err := s.blobs.ReadBounded(ctx, sha256, maxBytes+1)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	if mimeType == "" {
		mimeType = info.MIMEType
	}
	now := clock.Now(s.clock).UnixMilli()
	doc := artifactDoc{
		SourceSHA256:      sha256,
		Status:            api.StatusReady,
		RenderProfileHash: cfg.RenderProfileHash(),
		SourceFilename:    filename,
		SourceMIMEType:    mimeType,
		LastAccessedAt:    now,
		UpdatedAt:         now,
	}
	if int64(len(raw)) > maxBytes {
		doc.Status = api.StatusFailed
		doc.ErrorCode = docpreview.ErrorCodeFileTooLarge
		doc.ErrorDetail = "source file exceeds configured preview maxSourceSizeMB"
		// Best-effort status persistence; size limit error is returned to caller.
		_ = s.upsertArtifact(ctx, doc)
		return toArtifactStatus(doc), api.ErrFileTooLarge
	}
	if !force && existingFound {
		if existing.OCRStatus == "done" {
			doc.OCRText = existing.OCRText
			doc.OCRStatus = existing.OCRStatus
			doc.OCREngine = existing.OCREngine
			doc.OCRUpdatedAt = existing.OCRUpdatedAt
		}
		if existing.SheetSnapshotBlobHash != "" {
			doc.SheetSnapshotBlobHash = existing.SheetSnapshotBlobHash
		}
		if existing.SlidesMetaJSON != "" {
			doc.SlidesMetaJSON = existing.SlidesMetaJSON
		}
	}

	var renderedPDF []byte
	if s.engine.SupportsConvert(mimeType, filename) {
		if isPDF(mimeType, filename) {
			doc.PDFBlobHash = sha256
			doc.ConverterEngine = docpreview.EngineBuiltin
			doc.EngineVersion = "native-pdf"
			renderedPDF = raw
			if pages, pErr := s.engine.PageCount(ctx, raw); pErr == nil {
				doc.PageCount = pages
			} else {
				doc.PageCount = 1
			}
			if inspector, ok := s.engine.(docpreview.DocumentMetadataInspector); ok {
				if meta, mErr := inspector.InspectDocumentMeta(ctx, raw, mimeType, filename); mErr == nil {
					meta.PageCount = doc.PageCount
					if rawMeta, jErr := json.Marshal(meta); jErr == nil {
						doc.DocMetaJSON = string(rawMeta)
					}
				}
			}
		} else {
			res, convErr := s.engine.ConvertToPDF(ctx, docpreview.ConvertRequest{
				Data:           raw,
				Filename:       filename,
				MIMEType:       mimeType,
				MaxPages:       cfg.MaxPages,
				MaxSourceBytes: maxBytes,
			})
			if convErr != nil {
				doc.Status = api.StatusFailed
				doc.ErrorCode = res.ErrorCode
				if doc.ErrorCode == "" {
					doc.ErrorCode = docpreview.ClassifyErrorCode(convErr)
				}
				doc.ErrorDetail = truncateDetail(convErr.Error(), 300)
				// Best-effort status persistence; mapped conversion error is returned to caller.
				_ = s.upsertArtifact(ctx, doc)
				return toArtifactStatus(doc), mapEngineError(convErr)
			}
			pdfBlob, putErr := s.blobs.PutBytes(ctx, res.PDF, "application/pdf", "system:preview", now)
			if putErr != nil {
				return api.ArtifactStatus{}, putErr
			}
			renderedPDF = res.PDF
			doc.PDFBlobHash = pdfBlob.SHA256
			doc.ArtifactSizeBytes += pdfBlob.SizeBytes
			doc.PageCount = res.PageCount
			doc.ConverterEngine = res.Engine
			doc.EngineVersion = res.EngineVersion
			if res.RenderProfileHash != "" {
				doc.RenderProfileHash = res.RenderProfileHash
			}
			if rawMeta, jErr := json.Marshal(res.Metadata); jErr == nil {
				doc.DocMetaJSON = string(rawMeta)
			}
		}
	}

	// Generate thumbnail (real first-page PDF raster when rasterizer is configured, OOXML thumbnail, or card).
	thumbRes, tErr := s.engine.GenerateThumbnail(ctx, docpreview.ThumbnailRequest{
		Data:        raw,
		Filename:    filename,
		MIMEType:    mimeType,
		MaxWidth:    cfg.ThumbnailMaxSize,
		MaxHeight:   cfg.ThumbnailMaxSize,
		RenderedPDF: renderedPDF,
	})
	if tErr == nil && len(thumbRes.Data) > 0 {
		mt := thumbRes.MIMEType
		if mt == "" {
			mt = "image/png"
		}
		if tb, pErr := s.blobs.PutBytes(ctx, thumbRes.Data, mt, "system:preview", now); pErr == nil {
			doc.ThumbBlobHash = tb.SHA256
			doc.ArtifactSizeBytes += tb.SizeBytes
		}
	}

	ocrCompleted := false
	if force || doc.OCRStatus != "done" {
		ocrCompleted = s.populateOCR(ctx, &doc, raw, mimeType, filename, now)
	}

	if doc.PDFBlobHash == "" && doc.ThumbBlobHash == "" && doc.OCRStatus != "done" {
		doc.Status = api.StatusUnsupported
	}
	if err := s.upsertArtifact(ctx, doc); err != nil {
		return api.ArtifactStatus{}, err
	}
	if ocrCompleted {
		s.publishOCRCompleted(ctx, spaceID, nodeID, doc, now)
	}
	return toArtifactStatus(doc), nil
}

func (s *Service) ocrEligible(ctx context.Context, mimeType, filename string) (cfgpkg.OCRSettings, docpreview.OCRCapability, bool) {
	if s == nil || s.engine == nil {
		return cfgpkg.OCRSettings{}, nil, false
	}
	ocrCap, ok := s.engine.(docpreview.OCRCapability)
	if !ok {
		return cfgpkg.OCRSettings{}, nil, false
	}
	ocrCfg := cfgpkg.LoadOCR(ctx, s.runtimeCfg)
	if !ocrCfg.Enabled || ocrCfg.Driver == "disabled" {
		return ocrCfg, nil, false
	}
	if isPDF(mimeType, filename) && ocrCfg.AutoFallbackScannedPDF {
		return ocrCfg, ocrCap, true
	}
	if isOCRImage(mimeType, filename) && ocrCfg.AutoIndexImages {
		return ocrCfg, ocrCap, true
	}
	return ocrCfg, nil, false
}

func (s *Service) needsOCRForArtifact(ctx context.Context, mimeType, filename string, art artifactDoc) bool {
	if art.OCRStatus == "done" || art.OCRStatus == "skipped" {
		return false
	}
	_, _, ok := s.ocrEligible(ctx, mimeType, filename)
	return ok
}

func (s *Service) populateOCR(ctx context.Context, doc *artifactDoc, raw []byte, mimeType, filename string, now int64) bool {
	ocrCfg, ocrCap, ok := s.ocrEligible(ctx, mimeType, filename)
	if !ok {
		return false
	}
	maxBytes := int64(ocrCfg.MaxFileSizeMB) * 1024 * 1024
	if maxBytes > 0 && int64(len(raw)) > maxBytes {
		doc.OCRStatus = "skipped"
		doc.OCRUpdatedAt = now
		return false
	}
	res, err := ocrCap.ExtractTextWithOCR(ctx, raw, mimeType, filename)
	if err != nil {
		doc.OCRStatus = "failed"
		doc.OCREngine = ocrCfg.Driver
		doc.OCRUpdatedAt = now
		return false
	}
	if res.UsedOCR || strings.TrimSpace(res.Engine) != "" {
		engName := strings.TrimSpace(res.Engine)
		if engName == "" {
			engName = ocrCfg.Driver
		}
		doc.OCRText = res.Text
		doc.OCRStatus = "done"
		doc.OCREngine = engName
		doc.OCRUpdatedAt = now
		return true
	}
	doc.OCRStatus = "skipped"
	doc.OCRUpdatedAt = now
	return false
}

func (s *Service) publishOCRCompleted(ctx context.Context, spaceID, nodeID string, doc artifactDoc, now int64) {
	d := s.eventDispatcher()
	if d == nil {
		return
	}
	if err := domainevents.Publish(ctx, d, domainevents.Event{
		Type:       "preview.ocr_completed",
		SpaceID:    spaceID,
		NodeID:     nodeID,
		OccurredAt: now,
		Payload: map[string]any{
			"spaceId":      spaceID,
			"nodeId":       nodeID,
			"sourceSha256": doc.SourceSHA256,
			"engine":       doc.OCREngine,
			"chars":        utf8.RuneCountInString(doc.OCRText),
		},
	}); err != nil {
		// Non-fatal: OCR artifact is already durably cached on preview_artifacts.
		return
	}
}

type renderJobPayload struct {
	SHA256   string `json:"sha256"`
	Filename string `json:"filename"`
	MIMEType string `json:"mimeType"`
	SpaceID  string `json:"spaceId,omitempty"`
	NodeID   string `json:"nodeId,omitempty"`
}

func (s *Service) EnqueueRender(ctx context.Context, sha256, filename, mimeType string) error {
	return s.EnqueueRenderForNode(ctx, "", "", sha256, filename, mimeType)
}

func (s *Service) EnqueueRenderForNode(ctx context.Context, spaceID, nodeID, sha256, filename, mimeType string) error {
	if s.enqueuer == nil || strings.TrimSpace(sha256) == "" {
		return nil
	}
	raw, err := json.Marshal(renderJobPayload{
		SHA256:   sha256,
		Filename: filename,
		MIMEType: mimeType,
		SpaceID:  strings.TrimSpace(spaceID),
		NodeID:   strings.TrimSpace(nodeID),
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
	if errors.Is(err, jobs.ErrDuplicateJob) {
		// Already queued/in-flight via prewarm or a concurrent viewer; treat as idempotent success.
		return nil
	}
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
	_, err := s.renderBlob(ctx, p.SpaceID, p.NodeID, p.SHA256, p.Filename, p.MIMEType, false)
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
		if doc.SheetSnapshotBlobHash != "" {
			out[doc.SheetSnapshotBlobHash] = struct{}{}
		}
		for _, rHash := range decodeRasterPagesMap(doc.RasterPagesJSON) {
			if rHash != "" {
				out[rHash] = struct{}{}
			}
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

func (s *Service) touchArtifactAccess(ctx context.Context, art artifactDoc) {
	now := clock.Now(s.clock).UnixMilli()
	if art.LastAccessedAt > 0 && now-art.LastAccessedAt < int64(time.Hour/time.Millisecond) {
		return
	}
	st, err := s.ds()
	if err != nil {
		return
	}
	// Best-effort LRU timestamp refresh; a missed write only delays eviction by one sweep cycle.
	_, _ = st.Collection(colArtifacts).UpdateOne(
		ctx,
		datastore.Eq("sourceSha256", art.SourceSHA256),
		datastore.NewUpdate().Set("lastAccessedAt", now),
	)
}

// PurgeBySourceSHA removes a preview artifact entry so subsequent blob GC can reclaim derived blobs.
func (s *Service) PurgeBySourceSHA(ctx context.Context, sha256 string) error {
	sha256 = strings.TrimSpace(sha256)
	if sha256 == "" {
		return nil
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, err = st.Collection(colArtifacts).DeleteMany(ctx, datastore.Eq("sourceSha256", sha256))
	return err
}

// EvictStaleArtifacts removes preview artifacts past ArtifactRetentionDays and enforces
// optional LRU byte budget (ArtifactMaxBytes) so derived preview blobs are unpinned for GC.
func (s *Service) EvictStaleArtifacts(ctx context.Context) (int, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	st, err := s.ds()
	if err != nil {
		return 0, err
	}
	col := st.Collection(colArtifacts)
	now := clock.Now(s.clock).UnixMilli()
	cutoff := now - int64(cfg.ArtifactRetentionDays)*int64(24*time.Hour/time.Millisecond)

	type lruEntry struct {
		sha       string
		lastTouch int64
		sizeBytes int64
	}
	const pageSize = 500
	toDelete := make([]string, 0)
	remaining := make([]lruEntry, 0)
	var totalBytes int64
	lastKey := ""
	// rtt-guard:bounded keyset-paginated 500-item scan for stale preview artifact eviction
	for {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		filter := datastore.All()
		if lastKey != "" {
			filter = datastore.Gt("sourceSha256", lastKey)
		}
		batch, qErr := datastore.FindAll[artifactDoc](
			ctx,
			col,
			filter,
			datastore.WithSort(datastore.Asc("sourceSha256")),
			datastore.WithLimit(pageSize),
			datastore.WithPrimaryRead(),
		)
		if qErr != nil {
			return 0, qErr
		}
		if len(batch) == 0 {
			break
		}
		for _, doc := range batch {
			lastKey = doc.SourceSHA256
			lastTouch := doc.LastAccessedAt
			if lastTouch <= 0 {
				lastTouch = doc.UpdatedAt
			}
			if lastTouch > 0 && lastTouch < cutoff {
				toDelete = append(toDelete, doc.SourceSHA256)
				continue
			}
			totalBytes += doc.ArtifactSizeBytes
			if cfg.ArtifactMaxBytes > 0 {
				remaining = append(remaining, lruEntry{
					sha:       doc.SourceSHA256,
					lastTouch: lastTouch,
					sizeBytes: doc.ArtifactSizeBytes,
				})
			}
		}
		if len(batch) < pageSize {
			break
		}
	}

	if cfg.ArtifactMaxBytes > 0 && totalBytes > cfg.ArtifactMaxBytes {
		slices.SortFunc(remaining, func(a, b lruEntry) int {
			if a.lastTouch < b.lastTouch {
				return -1
			}
			if a.lastTouch > b.lastTouch {
				return 1
			}
			return strings.Compare(a.sha, b.sha)
		})
		for _, entry := range remaining {
			if totalBytes <= cfg.ArtifactMaxBytes {
				break
			}
			toDelete = append(toDelete, entry.sha)
			totalBytes -= entry.sizeBytes
		}
	}
	if len(toDelete) == 0 {
		return 0, nil
	}
	const chunkSize = 500
	evicted := 0
	// rtt-guard:bounded chunked 500-item batch delete for preview artifact eviction
	for start := 0; start < len(toDelete); start += chunkSize {
		chunk := toDelete[start:min(start+chunkSize, len(toDelete))]
		n, dErr := col.DeleteMany(ctx, datastore.In("sourceSha256", chunk...))
		if dErr != nil {
			return evicted, dErr
		}
		evicted += int(n)
	}
	return evicted, nil
}

func (s *Service) upsertArtifact(ctx context.Context, doc artifactDoc) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	lastAcc := doc.LastAccessedAt
	if lastAcc <= 0 {
		lastAcc = doc.UpdatedAt
	}
	upd := datastore.NewUpdate().
		Set("sourceSha256", doc.SourceSHA256).
		Set("status", doc.Status).
		Set("pdfBlobHash", doc.PDFBlobHash).
		Set("thumbBlobHash", doc.ThumbBlobHash).
		Set("pageCount", doc.PageCount).
		Set("artifactSizeBytes", doc.ArtifactSizeBytes).
		Set("converterEngine", doc.ConverterEngine).
		Set("engineVersion", doc.EngineVersion).
		Set("renderProfileHash", doc.RenderProfileHash).
		Set("errorCode", doc.ErrorCode).
		Set("errorDetail", doc.ErrorDetail).
		Set("sourceFilename", doc.SourceFilename).
		Set("sourceMimeType", doc.SourceMIMEType).
		Set("docMetaJson", doc.DocMetaJSON).
		Set("lastAccessedAt", lastAcc).
		Set("updatedAt", doc.UpdatedAt)
	if doc.OCRStatus != "" || doc.OCRText != "" || doc.OCREngine != "" || doc.OCRUpdatedAt > 0 {
		upd = upd.
			Set("ocrText", doc.OCRText).
			Set("ocrStatus", doc.OCRStatus).
			Set("ocrEngine", doc.OCREngine).
			Set("ocrUpdatedAt", doc.OCRUpdatedAt)
	}
	if doc.SheetSnapshotBlobHash != "" {
		upd = upd.Set("sheetSnapshotBlobHash", doc.SheetSnapshotBlobHash)
	}
	if doc.SlidesMetaJSON != "" {
		upd = upd.Set("slidesMetaJson", doc.SlidesMetaJSON)
	}
	if doc.RasterPagesJSON != "" {
		upd = upd.Set("rasterPagesJson", doc.RasterPagesJSON)
	}
	_, err = st.Collection(colArtifacts).UpdateOne(
		ctx,
		datastore.Eq("sourceSha256", doc.SourceSHA256),
		upd,
		datastore.WithUpsert(true),
	)
	return err
}

// markArtifactPending records pending status without wiping existing PDF/thumbnail/snapshot hashes.
func (s *Service) markArtifactPending(ctx context.Context, sha256, filename, mimeType string, now int64) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	upd := datastore.NewUpdate().
		Set("sourceSha256", sha256).
		Set("status", api.StatusPending).
		Set("sourceFilename", filename).
		Set("sourceMimeType", mimeType).
		Set("errorCode", "").
		Set("errorDetail", "").
		Set("lastAccessedAt", now).
		Set("updatedAt", now)
	_, err = st.Collection(colArtifacts).UpdateOne(
		ctx,
		datastore.Eq("sourceSha256", sha256),
		upd,
		datastore.WithUpsert(true),
	)
	return err
}

func decodeRasterPagesMap(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

func encodeRasterPagesMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func gzipJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gz).Encode(v); err != nil {
		// Encoding already failed and buf is discarded; closing releases writer buffers.
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gunzipJSON(raw []byte, dst any) error {
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer func() {
		// In-memory gzip reader over raw slice; Decode already validated CRC/EOF.
		_ = gr.Close()
	}()
	return json.NewDecoder(io.LimitReader(gr, 64<<20)).Decode(dst)
}

func shortHashString(s string) string {
	if s == "" {
		return "none"
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func estimateSnapshotBytes(snap *docpreview.SpreadsheetSnapshot) int64 {
	if snap == nil {
		return 0
	}
	var total int64 = 1024
	for _, sh := range snap.Sheets {
		total += 256
		for _, row := range sh.Rows {
			total += 32
			for _, cell := range row.Cells {
				total += int64(len(cell.Value)+len(cell.Formula)) + 48
			}
		}
	}
	return total
}

func toArtifactStatus(doc artifactDoc) api.ArtifactStatus {
	var docMeta *docpreview.DocumentMeta
	if strings.TrimSpace(doc.DocMetaJSON) != "" {
		var parsed docpreview.DocumentMeta
		if json.Unmarshal([]byte(doc.DocMetaJSON), &parsed) == nil {
			docMeta = &parsed
		}
	}
	return api.ArtifactStatus{
		SourceSHA256:      doc.SourceSHA256,
		Status:            doc.Status,
		PDFBlobHash:       doc.PDFBlobHash,
		ThumbBlobHash:     doc.ThumbBlobHash,
		PageCount:         doc.PageCount,
		ConverterEngine:   doc.ConverterEngine,
		EngineVersion:     doc.EngineVersion,
		RenderProfileHash: doc.RenderProfileHash,
		ErrorCode:         doc.ErrorCode,
		ErrorDetail:       doc.ErrorDetail,
		SourceFilename:    doc.SourceFilename,
		SourceMIMEType:    doc.SourceMIMEType,
		DocMeta:           docMeta,
		OCRStatus:         doc.OCRStatus,
		OCREngine:         doc.OCREngine,
		OCRUpdatedAt:      doc.OCRUpdatedAt,
		UpdatedAt:         doc.UpdatedAt,
	}
}

func mapEngineError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, docpreview.ErrPasswordProtected):
		return api.ErrPasswordProtected
	case errors.Is(err, docpreview.ErrFileTooLarge):
		return api.ErrFileTooLarge
	case errors.Is(err, docpreview.ErrUnsupportedFormat):
		return api.ErrUnsupportedFormat
	case errors.Is(err, fs.ErrNotExist):
		return api.ErrNotFound
	default:
		return err
	}
}

func truncateDetail(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// Keep errors import used for clear sentinel wrapping if needed.
var _ = errors.Is

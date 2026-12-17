package store

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

type ShareStreamInput = struct {
	Action, SHA256, Filename, MIMEType, AccountID, WatermarkText, ShareID, ViewID, NodeID string
	VersionNo                                                                             int64
	TTL                                                                                   time.Duration
	RequireConversion                                                                     bool
	ShareRevision                                                                         int64
}

type ShareGrants interface {
	IssueShareStream(context.Context, ShareStreamInput) (PresignedGrant, error)
}

type shareAccountStatus = struct {
	AccountID               string
	UID                     int64
	Email                   string
	RestrictionState        string
	MutedUntil, BannedUntil *int64
	RestrictionReason       string
	LockedUntil             *int64
	FailedLoginCount        int
	LifecycleState          string
}

type SharePermissions interface {
	AllowedPermissionDirect(context.Context, access.Principal, string) (bool, error)
}

type ShareAccounts interface {
	BatchStatusByAccountIDs(context.Context, []string) (map[string]shareAccountStatus, error)
}

type shareAttachment struct {
	NodeID          string `ds:"nodeId"`
	Epoch           int64  `ds:"epoch"`
	DocumentVersion int64  `ds:"documentVersion"`
}

type SharePolicy = struct {
	AllowPublicShares, AllowShareAttachments bool
	ViewTTL                                  time.Duration
}

type SharePolicyReader interface {
	SharePolicy(context.Context) (SharePolicy, error)
}

func (s *Store) readSharePolicy(ctx context.Context) (SharePolicy, error) {
	if s.sharePolicy == nil {
		return SharePolicy{}, datastore.ErrUnavailable
	}
	policy, err := s.sharePolicy.SharePolicy(ctx)
	if err != nil {
		return SharePolicy{}, err
	}
	if policy.ViewTTL <= 0 {
		return SharePolicy{}, datastore.ErrUnavailable
	}
	return policy, nil
}

var (
	attachmentURI       = regexp.MustCompile(`^kanri-node://([A-Za-z0-9_-]+)/([A-Za-z0-9_-]+)$`)
	attachmentSingleURI = regexp.MustCompile(`^kanri-node://([A-Za-z0-9_-]+)$`)
)

func referencedAttachmentIDs(body []byte, spaceID string) []string {
	doc := goldmark.DefaultParser().Parse(text.NewReader(body))
	seen := map[string]bool{}
	var ids []string
	addID := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest []byte
		switch v := n.(type) {
		case *ast.Link:
			dest = v.Destination
		case *ast.Image:
			dest = v.Destination
		default:
			return ast.WalkContinue, nil
		}
		if match := attachmentURI.FindSubmatch(dest); match != nil {
			if string(match[1]) == spaceID {
				addID(string(match[2]))
			}
		} else if match := attachmentSingleURI.FindSubmatch(dest); match != nil {
			addID(string(match[1]))
		}
		return ast.WalkContinue, nil
	})
	return ids
}

func (s *Store) canDelegate(ctx context.Context, node nodeDoc, actor api.Actor, download bool) (ACLDecision, error) {
	decision, err := s.requireVisibleAndCap(ctx, node.SpaceID, node.NodeID, node.AncestorIDs, actor, capShare)
	if err != nil {
		return ACLDecision{}, err
	}
	if !actor.ScopeAllowed("files:preview") || !hasCap(decision, capPreview) || (download && (!actor.ScopeAllowed("files:download") || !hasCap(decision, capDownload))) {
		return ACLDecision{}, api.ErrForbidden
	}
	return decision, nil
}

// File presentation is derived on access because older sync writers persisted the
// original preview kind when a same-version rename changed the file extension.
func (s *Store) loadShareNode(ctx context.Context, spaceID, nodeID string) (nodeDoc, error) {
	n, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err == nil && n.Kind == api.NodeKindFile {
		n.PreviewKind = spaces.ClassifyPreviewKind(n.Name, n.MIMEType)
	}
	return n, err
}

func (s *Store) documentRefs(ctx context.Context, root nodeDoc) ([]string, error) {
	if root.Kind != api.NodeKindFile || spaces.ClassifyPreviewKind(root.Name, root.MIMEType) != "markdown" {
		return nil, api.ErrInvalidInput
	}
	maxBytes := s.maxInlineTextBytes(ctx)
	data, info, err := s.blobs.ReadBounded(ctx, root.BlobHash, maxBytes)
	if err != nil && info.SizeBytes > maxBytes {
		return nil, api.ErrContentTooLarge
	}
	if err != nil {
		return nil, err
	}
	return referencedAttachmentIDs(data, root.SpaceID), nil
}

// preloadShareAttachmentRefs reads and parses immutable blob references BEFORE entering WithinTx,
// avoiding object-storage network I/O while holding database transaction locks.
func (s *Store) preloadShareAttachmentRefs(ctx context.Context, spaceID, name, mimeType, blobHash string) (map[string]bool, error) {
	refs := map[string]bool{}
	if spaces.ClassifyPreviewKind(name, mimeType) != "markdown" || strings.TrimSpace(blobHash) == "" {
		return refs, nil
	}
	ids, err := s.documentRefs(ctx, nodeDoc{
		SpaceID:  spaceID,
		Kind:     api.NodeKindFile,
		Name:     name,
		MIMEType: mimeType,
		BlobHash: blobHash,
	})
	if err != nil && !errors.Is(err, api.ErrContentTooLarge) {
		return nil, err
	}
	for _, id := range ids {
		refs[id] = true
	}
	return refs, nil
}

func (s *Store) ShareAttachmentCandidates(ctx context.Context, spaceID, nodeID string, actor api.Actor) (int64, []api.AttachmentCandidate, error) {
	ctx = hotcache.WithFreshReads(ctx)
	root, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return 0, nil, err
	}
	if _, err := s.canDelegate(ctx, root, actor, false); err != nil {
		return 0, nil, err
	}
	policy, err := s.readSharePolicy(ctx)
	if err != nil {
		return 0, nil, err
	}
	if !policy.AllowShareAttachments {
		return root.CurrentVersionNo, nil, nil
	}
	ids, err := s.documentRefs(ctx, root)
	if err != nil {
		return 0, nil, err
	}
	candidates, err := s.delegableAttachments(ctx, root, ids, actor, false)
	if err != nil {
		return 0, nil, err
	}
	items := make([]api.AttachmentCandidate, 0, len(candidates))
	for _, id := range ids {
		if c, ok := candidates[id]; ok {
			items = append(items, c.item)
		}
	}
	return root.CurrentVersionNo, items, nil
}

const shareReadBatchSize = 128

type attachmentCandidate struct {
	item  api.AttachmentCandidate
	epoch int64
}

func (s *Store) delegableAttachments(ctx context.Context, root nodeDoc, ids []string, actor api.Actor, download bool) (map[string]attachmentCandidate, error) {
	result := map[string]attachmentCandidate{}
	if !actor.ScopeAllowed("files:preview") || (download && !actor.ScopeAllowed("files:download")) {
		return result, nil
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	for batch := range slices.Chunk(ids, shareReadBatchSize) {
		nodes, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes), datastore.And(datastore.Eq("spaceId", root.SpaceID), datastore.Eq("kind", api.NodeKindFile), datastore.Exists("deletedAt", false), datastore.In("nodeId", batch...)), datastore.WithPrimaryRead())
		if err != nil {
			return nil, err
		}
		targets := make([]ACLNodeTarget, 0, len(nodes))
		for _, n := range nodes {
			targets = append(targets, ACLNodeTarget{NodeID: n.NodeID, AncestorIDs: n.AncestorIDs})
		}
		if len(targets) == 0 {
			continue
		}
		decisions, err := s.acl.EvaluateBatch(ctx, root.SpaceID, actor.AccountID, actor.SuperAdmin, targets)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			dec := decisions[n.NodeID]
			canDownload := hasCap(dec, capDownload) && actor.ScopeAllowed("files:download")
			if n.NodeID == root.NodeID || !hasCap(dec, capShare) || !hasCap(dec, capPreview) || (download && !canDownload) {
				continue
			}
			result[n.NodeID] = attachmentCandidate{epoch: n.ShareEpoch, item: api.AttachmentCandidate{NodeID: n.NodeID, Name: n.Name, MIMEType: n.MIMEType, CanDownload: canDownload}}
		}
	}
	return result, nil
}

func (s *Store) approveAttachments(ctx context.Context, root nodeDoc, ids []string, versionNo int64, owner, actor api.Actor, download bool, policy SharePolicy) ([]shareAttachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if !policy.AllowShareAttachments {
		return nil, api.ErrForbidden
	}
	if versionNo != root.CurrentVersionNo {
		return nil, api.ErrConflict
	}
	refs, err := s.documentRefs(ctx, root)
	if err != nil {
		return nil, err
	}
	referenced := make(map[string]bool, len(refs))
	for _, id := range refs {
		referenced[id] = true
	}
	for _, id := range ids {
		if id == root.NodeID || !referenced[id] {
			return nil, api.ErrInvalidInput
		}
		delete(referenced, id)
	}
	permitted, err := s.delegableAttachments(ctx, root, ids, actor, download)
	if err != nil {
		return nil, err
	}
	if len(permitted) != len(ids) {
		return nil, api.ErrNotFound
	}
	if owner.AccountID != actor.AccountID {
		owned, err := s.delegableAttachments(ctx, root, ids, owner, download)
		if err != nil {
			return nil, err
		}
		if len(owned) != len(ids) {
			return nil, api.ErrNotFound
		}
	}
	out := make([]shareAttachment, 0, len(ids))
	for _, id := range ids {
		out = append(out, shareAttachment{NodeID: id, Epoch: permitted[id].epoch, DocumentVersion: root.CurrentVersionNo})
	}
	// Serialize new approvals against the root mutation that prunes saved references.
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	ok, err := st.Collection(colNodes).FindOneAndUpdate(ctx, datastore.And(datastore.Eq("spaceId", root.SpaceID), datastore.Eq("nodeId", root.NodeID), datastore.Eq("currentVersionNo", versionNo), datastore.Exists("deletedAt", false)), datastore.NewUpdate().Inc("attachmentApprovalSeq", int64(1)), nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, api.ErrConflict
	}
	return out, nil
}

// pruneShareAttachments runs in the transaction that advances the document version.
// Callers pass preloadedRefs computed from immutable content-addressed blobs before WithinTx so no
// object-storage I/O happens under database transaction locks.
func (s *Store) pruneShareAttachments(ctx context.Context, st datastore.Store, root nodeDoc, preloadedRefs map[string]bool) error {
	if root.AttachmentApprovalSeq == 0 {
		return nil
	}
	shares := st.Collection(colShares)
	docs, err := datastore.FindAll[shareDoc](ctx, shares, datastore.And(datastore.Eq("spaceId", root.SpaceID), datastore.Eq("nodeId", root.NodeID), datastore.Exists("revokedAt", false), datastore.Exists("attachments", true)), datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(docs, func(d shareDoc) bool { return len(d.Attachments) > 0 }) {
		return nil
	}
	refs := preloadedRefs
	if refs == nil {
		refs = map[string]bool{}
		if spaces.ClassifyPreviewKind(root.Name, root.MIMEType) == "markdown" {
			ids, err := s.documentRefs(ctx, root)
			if err != nil && !errors.Is(err, api.ErrContentTooLarge) {
				return err
			}
			for _, id := range ids {
				refs[id] = true
			}
		}
	}
	// rtt-guard:bounded per-share optimistic-concurrency attachment list update for one document
	for _, d := range docs {
		keep := make([]shareAttachment, 0, len(d.Attachments))
		for _, a := range d.Attachments {
			if refs[a.NodeID] {
				a.DocumentVersion = root.CurrentVersionNo
				keep = append(keep, a)
			}
		}
		if len(d.Attachments) == 0 {
			continue
		}
		upd := datastore.NewUpdate().Set("attachments", keep)
		if len(keep) != len(d.Attachments) {
			upd = upd.Inc("revision", int64(1))
		}
		ok, err := shares.FindOneAndUpdate(ctx, datastore.And(datastore.Eq("shareId", d.ShareID), datastore.Eq("revision", d.Revision), datastore.Exists("revokedAt", false)), upd, nil)
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrConflict
		}
	}
	return nil
}

func currentAttachmentEpochs(ctx context.Context, st datastore.Store, spaceID string, docs []shareDoc) (map[string]int64, error) {
	unique := map[string]bool{}
	var ids []string
	for _, d := range docs {
		for _, a := range d.Attachments {
			if !unique[a.NodeID] {
				unique[a.NodeID] = true
				ids = append(ids, a.NodeID)
			}
		}
	}
	epochs := make(map[string]int64, len(ids))
	for batch := range slices.Chunk(ids, shareReadBatchSize) {
		nodes, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes), datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", batch...), datastore.Exists("deletedAt", false)), datastore.WithProjection("nodeId", "shareEpoch"), datastore.WithPrimaryRead())
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			epochs[n.NodeID] = n.ShareEpoch
		}
	}
	return epochs, nil
}

func currentAttachments(d shareDoc, epochs map[string]int64) []shareAttachment {
	out := make([]shareAttachment, 0, len(d.Attachments))
	for _, a := range d.Attachments {
		if epoch, ok := epochs[a.NodeID]; ok && epoch == a.Epoch {
			out = append(out, a)
		}
	}
	return out
}
func attachmentIDs(d shareDoc) []string {
	out := make([]string, 0, len(d.Attachments))
	for _, a := range d.Attachments {
		out = append(out, a.NodeID)
	}
	return out
}

func (s *Store) activeIssuer(ctx context.Context, d shareDoc, now int64) (api.Actor, error) {
	if s.shareAccounts == nil {
		return api.Actor{}, datastore.ErrUnavailable
	}
	rows, err := s.shareAccounts.BatchStatusByAccountIDs(ctx, []string{d.CreatedBy})
	if err != nil {
		return api.Actor{}, err
	}
	a, ok := rows[d.CreatedBy]
	if !ok || (a.LifecycleState != "" && a.LifecycleState != "active") || (a.RestrictionState == "banned" && a.BannedUntil == nil) || (a.BannedUntil != nil && (*a.BannedUntil <= 0 || *a.BannedUntil > now)) {
		return api.Actor{}, api.ErrForbidden
	}
	issuer := api.Actor{AccountID: d.CreatedBy}
	if d.CreatedWithOverride && s.sharePermissions != nil {
		issuer.SuperAdmin, err = s.sharePermissions.AllowedPermissionDirect(ctx, access.Principal{AccountID: a.AccountID, UID: a.UID}, "admin.spaces.override-acl")
		if err != nil {
			return api.Actor{}, err
		}
	}
	return issuer, nil
}

func (s *Store) SetShareAttachments(ctx context.Context, spaceID, shareID string, ids []string, versionNo, expectedRevision int64, actor api.Actor) (api.ShareLink, error) {
	ctx = hotcache.WithFreshReads(ctx)
	st, err := s.store()
	if err != nil {
		return api.ShareLink{}, err
	}
	var result shareDoc
	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(colShares)
		filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("shareId", shareID), datastore.Exists("revokedAt", false))
		var d shareDoc
		ok, err := col.FindOne(tx, filter, &d, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound
		}
		if actor.AccountID != d.CreatedBy {
			if _, err := s.requireVisibleAndCap(tx, spaceID, "", nil, actor, capManageACL); err != nil {
				return err
			}
		}
		if expectedRevision != d.Revision {
			return api.ErrConflict
		}
		keep := make([]shareAttachment, 0, len(ids))
		if len(ids) > 0 {
			epochs, err := currentAttachmentEpochs(tx, st, spaceID, []shareDoc{d})
			if err != nil {
				return err
			}
			d.Attachments = currentAttachments(d, epochs)
		}
		old := attachmentIDs(d)
		hasAddition := false
		for _, id := range ids {
			if !slices.Contains(old, id) {
				hasAddition = true
				break
			}
		}
		if hasAddition {
			owner, err := s.activeIssuer(tx, d, clock.Now(s.clock).UnixMilli())
			if err != nil {
				return err
			}
			root, err := s.loadActiveNode(tx, spaceID, d.NodeID)
			if err != nil {
				return err
			}
			if root.ShareEpoch != d.RootEpoch {
				return api.ErrShareExpired
			}
			dl := d.Mode == api.ShareModePreviewAndDL
			if _, err = s.canDelegate(tx, root, actor, dl); err != nil {
				return err
			}
			if _, err = s.canDelegate(tx, root, owner, dl); err != nil {
				return err
			}
			policy, err := s.readSharePolicy(tx)
			if err != nil {
				return err
			}
			if d.AccessScope == api.ShareScopePublic && !policy.AllowPublicShares {
				return api.ErrPublicSharesDisabled
			}
			keep, err = s.approveAttachments(tx, root, ids, versionNo, owner, actor, dl, policy)
			if err != nil {
				return err
			}
		} else {
			seen := map[string]bool{}
			for _, id := range ids {
				if seen[id] {
					return api.ErrInvalidInput
				}
				seen[id] = true
				keep = append(keep, d.Attachments[slices.Index(old, id)])
			}
		}
		if d.Revision == 0 {
			filter = datastore.And(filter, datastore.Or(datastore.Exists("revision", false), datastore.Eq("revision", int64(0))))
		} else {
			filter = datastore.And(filter, datastore.Eq("revision", d.Revision))
		}
		ok, err = col.FindOneAndUpdate(tx, filter, datastore.NewUpdate().Set("attachments", keep).Inc("revision", int64(1)), &result, datastore.WithReturnAfter(true))
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrConflict
		}
		return nil
	})
	return toShareLink(result), err
}

func (s *Store) checkDownloadPolicy(ctx context.Context, doc nodeDoc, actor api.Actor, effPolicy EffectiveNodePolicy) error {
	if s.dlp != nil {
		if res := s.dlp.CheckDownloadIP(ctx, actor.ClientIP, effPolicy.AllowedCIDRs); !res.Allowed {
			return api.ErrDownloadIPDenied
		}
		if effPolicy.RequireStepUp2FA && s.dlp.RequireStepUpOnSensitiveDownload(ctx) {
			st, stErr := s.dlp.CheckStepUp(ctx, actor.AccountID, actor.SessionID, "download", doc.NodeID)
			if stErr != nil {
				return stErr
			}
			if !st.Verified {
				stSpace, _ := s.dlp.CheckStepUp(ctx, actor.AccountID, actor.SessionID, "download", doc.SpaceID)
				if !stSpace.Verified {
					return api.ErrStepUpRequired
				}
			}
		}
	}
	return nil
}

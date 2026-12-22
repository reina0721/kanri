package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"golang.org/x/crypto/bcrypt"
)

type shareView struct {
	ViewID      string    `ds:"viewId"`
	ShareID     string    `ds:"shareId"`
	AccountID   string    `ds:"accountId,omitempty"`
	SessionID   string    `ds:"sessionId,omitempty"`
	VisitorHash string    `ds:"visitorHash"`
	ExpiresAt   int64     `ds:"expiresAt"`
	ExpireDate  time.Time `ds:"expireDate"`
}

func newOpeningID() (string, error) {
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

type shareAccess struct {
	shareDoc
	policy SharePolicy
}

func (s *Store) readShare(ctx context.Context, filter datastore.Filter, actor api.Actor, now int64) (shareAccess, nodeDoc, spaceDoc, error) {
	st, err := s.store()
	if err != nil {
		return shareAccess{}, nodeDoc{}, spaceDoc{}, err
	}
	var d shareAccess
	found, err := st.Collection(colShares).FindOne(ctx, filter, &d.shareDoc, datastore.WithOnePrimaryRead())
	if err != nil {
		return d, nodeDoc{}, spaceDoc{}, err
	}
	if !found {
		return d, nodeDoc{}, spaceDoc{}, api.ErrNotFound
	}
	if d.RevokedAt != nil || (d.ExpiresAt != nil && *d.ExpiresAt <= now) {
		return d, nodeDoc{}, spaceDoc{}, api.ErrShareExpired
	}
	if !actor.ScopeAllowed("files:preview") {
		return d, nodeDoc{}, spaceDoc{}, api.ErrForbidden
	}
	if d.AccessScope == api.ShareScopeInternal && (actor.AccountID == "" || actor.SessionID == "") {
		return d, nodeDoc{}, spaceDoc{}, api.ErrShareUnauthorized
	}
	d.policy, err = s.readSharePolicy(ctx)
	if err != nil {
		return d, nodeDoc{}, spaceDoc{}, err
	}
	if d.AccessScope == api.ShareScopePublic && !d.policy.AllowPublicShares {
		return d, nodeDoc{}, spaceDoc{}, api.ErrPublicSharesDisabled
	}
	sp, err := s.loadActiveSpace(ctx, d.SpaceID)
	if err != nil {
		return d, nodeDoc{}, sp, err
	}
	if sp.ArchivedAt != nil {
		return d, nodeDoc{}, sp, api.ErrNotFound
	}
	root, err := s.loadShareNode(ctx, d.SpaceID, d.NodeID)
	if err != nil {
		return d, root, sp, err
	}
	if d.RootEpoch != root.ShareEpoch {
		return d, root, sp, api.ErrShareExpired
	}
	sensPol, err := s.resolveNodeSensitivity(ctx, sp, root)
	if err != nil {
		return d, root, sp, err
	}
	if err := checkSensitivityShare(sensPol, d.AccessScope, ""); err != nil {
		return d, root, sp, err
	}
	return d, root, sp, nil
}

func checkView(ctx context.Context, st datastore.Store, viewID string, d shareDoc, actor api.Actor, now int64) (shareView, error) {
	var v shareView
	ok, err := st.Collection(colShareViews).FindOne(ctx, datastore.And(datastore.Eq("shareId", d.ShareID), datastore.Eq("viewId", viewID)), &v, datastore.WithOnePrimaryRead())
	if err != nil {
		return v, err
	}
	if ok && v.ExpiresAt <= now {
		return v, api.ErrShareExpired
	}
	if !ok || actor.ShareAdmission.VisitorToken == "" || v.VisitorHash != hashShareToken(actor.ShareAdmission.VisitorToken) || v.AccountID != actor.AccountID || v.SessionID != actor.SessionID {
		return v, api.ErrShareUnauthorized
	}
	return v, nil
}

func (s *Store) openShareView(ctx context.Context, st datastore.Store, d shareAccess, password, rawToken string, actor api.Actor, now int64, prepare func(shareView) error) (shareView, string, error) {
	var v shareView
	if actor.ShareAdmission.VisitorToken == "" || (d.PasswordHash != "" && bcrypt.CompareHashAndPassword([]byte(d.PasswordHash), []byte(password)) != nil) {
		return v, "", api.ErrShareUnauthorized
	}
	opening := actor.ShareAdmission.OpeningID
	var err error
	if opening == "" {
		opening, err = newOpeningID()
		if err != nil {
			return v, "", err
		}
	}
	if len(opening) > 128 {
		return v, "", api.ErrInvalidInput
	}
	token := hashShareToken(strings.Join([]string{rawToken, actor.ShareAdmission.VisitorToken, actor.AccountID, actor.SessionID, opening}, "\x00"))
	viewID := hashShareToken(token)
	if prior, err := checkView(ctx, st, viewID, d.shareDoc, actor, now); err == nil {
		return prior, token, prepare(prior)
	} else if !errors.Is(err, api.ErrShareUnauthorized) {
		return v, "", err
	}
	if d.MaxViews > 0 && d.ViewCount >= d.MaxViews {
		return v, "", api.ErrShareExpired
	}
	end := now + d.policy.ViewTTL.Milliseconds()
	if d.ExpiresAt != nil {
		end = min(end, *d.ExpiresAt)
	}
	v = shareView{ViewID: viewID, ShareID: d.ShareID, AccountID: actor.AccountID, SessionID: actor.SessionID, VisitorHash: hashShareToken(actor.ShareAdmission.VisitorToken), ExpiresAt: end, ExpireDate: time.UnixMilli(end).UTC()}
	if err := prepare(v); err != nil {
		return v, "", err
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		if existing, e := checkView(tx, st, viewID, d.shareDoc, actor, now); e == nil {
			v = existing
			return nil
		} else if !errors.Is(e, api.ErrShareUnauthorized) {
			return e
		}
		filter := datastore.And(datastore.Eq("shareId", d.ShareID), datastore.Exists("revokedAt", false), datastore.Or(datastore.Exists("expiresAt", false), datastore.Gt("expiresAt", now)))
		if d.MaxViews > 0 {
			filter = datastore.And(filter, datastore.Lt("viewCount", d.MaxViews))
		}
		ok, e := st.Collection(colShares).FindOneAndUpdate(tx, filter, datastore.NewUpdate().Inc("viewCount", int64(1)), nil)
		if e != nil {
			return e
		}
		if !ok {
			return api.ErrShareExpired
		}
		return st.Collection(colShareViews).Insert(tx, v)
	})
	if errors.Is(err, datastore.ErrDuplicateKey) || errors.Is(err, api.ErrShareExpired) {
		if existing, e := checkView(ctx, st, viewID, d.shareDoc, actor, now); e == nil {
			return existing, token, nil
		}
	}
	return v, token, err
}

func (s *Store) withShareView(ctx context.Context, rawToken, password string, actor api.Actor, now int64, prepare func(shareAccess, nodeDoc, spaceDoc, api.Actor, shareView) error) (string, error) {
	ctx = hotcache.WithFreshReads(ctx)
	d, root, sp, err := s.readShare(ctx, datastore.Eq("tokenHash", hashShareToken(rawToken)), actor, now)
	if err != nil {
		return "", err
	}
	st, err := s.store()
	if err != nil {
		return "", err
	}
	build := func(view shareView) error {
		issuer, err := s.activeIssuer(ctx, d.shareDoc, now)
		if err != nil {
			return err
		}
		return prepare(d, root, sp, issuer, view)
	}
	if token := actor.ShareAdmission.ViewToken; token != "" {
		view, err := checkView(ctx, st, hashShareToken(token), d.shareDoc, actor, now)
		if err != nil {
			return "", err
		}
		return token, build(view)
	}
	_, token, err := s.openShareView(ctx, st, d, password, rawToken, actor, now, build)
	return token, err
}

func (s *Store) shareTarget(ctx context.Context, d shareAccess, root nodeDoc, nodeID string, issuer api.Actor) (nodeDoc, error) {
	if _, err := s.canDelegate(ctx, root, issuer, false); err != nil {
		return nodeDoc{}, api.ErrNotFound
	}
	if nodeID == root.NodeID {
		return root, nil
	}
	node, err := s.loadShareNode(ctx, d.SpaceID, nodeID)
	if err != nil {
		return node, err
	}
	if root.Kind == api.NodeKindFolder {
		if !slices.Contains(node.AncestorIDs, root.NodeID) {
			return nodeDoc{}, api.ErrNotFound
		}
	} else {
		if root.PreviewKind != "markdown" || !d.policy.AllowShareAttachments {
			return nodeDoc{}, api.ErrNotFound
		}
		pos := slices.IndexFunc(d.Attachments, func(a shareAttachment) bool { return a.NodeID == nodeID && a.Epoch == node.ShareEpoch })
		if pos < 0 {
			return nodeDoc{}, api.ErrNotFound
		}
		if d.Attachments[pos].DocumentVersion != root.CurrentVersionNo {
			refs, e := s.documentRefs(ctx, root)
			if e != nil {
				return nodeDoc{}, e
			}
			if !slices.Contains(refs, nodeID) {
				return nodeDoc{}, api.ErrNotFound
			}
		}
	}
	if _, err = s.canDelegate(ctx, node, issuer, false); err != nil {
		return nodeDoc{}, api.ErrNotFound
	}
	return node, nil
}

func (s *Store) shareDownload(ctx context.Context, sp spaceDoc, root, node nodeDoc, issuer, viewer api.Actor) error {
	for _, n := range []nodeDoc{root, node} {
		sensPol, err := s.resolveNodeSensitivity(ctx, sp, n)
		if err != nil {
			return err
		}
		if sensPol.DisableDownload {
			return api.ErrSensitivityDownloadDisabled
		}
		if root.NodeID == node.NodeID {
			break
		}
	}
	if !viewer.ScopeAllowed("files:download") || s.policyEval == nil || s.dlp == nil {
		return api.ErrForbidden
	}
	for _, n := range []nodeDoc{root, node} {
		if _, err := s.canDelegate(ctx, n, issuer, true); err != nil {
			return err
		}
		policy, err := s.policyEval.EffectiveNodePolicy(ctx, n.SpaceID, n.NodeID, n.AncestorIDs)
		if err != nil {
			return err
		}
		sensPol, err := s.resolveNodeSensitivity(ctx, sp, n)
		if err != nil {
			return err
		}
		if err := s.checkDownloadPolicyWithSensitivity(ctx, n, viewer, policy, sensPol); err != nil {
			return err
		}
		if root.NodeID == node.NodeID {
			break
		}
	}
	return nil
}

func canStreamPreview(n nodeDoc) bool {
	switch n.PreviewKind {
	case "image", "pdf", "markdown", "text", "code", "audio", "video", "office", "archive", "email", "ebook":
		return true
	}
	return false
}

func (s *Store) canShareRawOfficeStream(ctx context.Context, d shareDoc, sp spaceDoc, node nodeDoc, sensPol SensitivityPolicy, labelIDs []string, wmEnabled bool) bool {
	if node.PreviewKind != "office" {
		return false
	}
	forceRaster := false
	if s.sensitivity != nil && len(labelIDs) > 0 {
		if rp, ok := s.sensitivity.(rasterSensitivityResolver); ok {
			if reqRaster, rErr := rp.RequiresRasterPreview(ctx, labelIDs); rErr == nil && reqRaster {
				forceRaster = true
			}
		}
	}
	if forceRaster {
		return false
	}
	clientMode, wmDeliveryMode := s.officeClientPreviewPolicy(ctx)
	switch clientMode {
	case docpreview.ClientViewerDisabled:
		return false
	case docpreview.ClientViewerAlwaysWithOverlay:
		return true
	default: // download_allowed_only
		if d.Mode != api.ShareModePreviewAndDL || sensPol.DisableDownload || sensPol.ForceWatermark {
			return false
		}
		if wmEnabled && wmDeliveryMode == docpreview.WatermarkDeliveryServerAlways {
			return false
		}
		return true
	}
}

func (s *Store) buildShareFileAccess(ctx context.Context, d shareDoc, sp spaceDoc, root, node nodeDoc, issuer, viewer api.Actor, v shareView, now int64) (api.ShareAccessResult, error) {
	sensPol, labelIDs, err := s.resolveNodeSensitivityWithLabels(ctx, sp, node)
	if err != nil {
		return api.ShareAccessResult{}, err
	}
	if err := checkSensitivityShare(sensPol, d.AccessScope, ""); err != nil {
		return api.ShareAccessResult{}, err
	}
	wm, text := s.renderShareWatermark(sp, node, d, viewer)
	if sensPol.ForceWatermark {
		wm = true
		text = s.watermarkText(sp, node.Name, viewer, true)
	}
	var linkExpiresAt int64
	if d.ExpiresAt != nil && *d.ExpiresAt > 0 {
		linkExpiresAt = *d.ExpiresAt
	}
	out := api.ShareAccessResult{ShareID: d.ShareID, SpaceID: d.SpaceID, NodeID: node.NodeID, Name: node.Name, Kind: node.Kind, Mode: d.Mode, MIMEType: node.MIMEType, PreviewKind: node.PreviewKind, SizeBytes: node.SizeBytes, ExpiresAt: linkExpiresAt, WatermarkEnabled: wm, WatermarkText: text, ViewExpiresAt: v.ExpiresAt}
	if node.Kind != api.NodeKindFile {
		return out, nil
	}
	if s.shareGrants == nil {
		return out, datastore.ErrUnavailable
	}
	in := ShareStreamInput{ShareRevision: d.Revision, ShareID: d.ShareID, ViewID: v.ViewID, NodeID: node.NodeID, VersionNo: node.CurrentVersionNo, SHA256: node.BlobHash, Filename: node.Name, MIMEType: node.MIMEType, AccountID: viewer.AccountID, WatermarkText: text, TTL: min(s.streamGrantTTL(ctx), time.Duration(v.ExpiresAt-now)*time.Millisecond)}
	if canStreamPreview(node) {
		in.Action = "preview"
		in.RequireConversion = node.PreviewKind == "office"
		g, err := s.shareGrants.IssueShareStream(ctx, in)
		if err != nil {
			return out, err
		}
		out.PreviewURL = g.URL
		out.StreamExpiresAt = g.ExpiresAt
		if s.canShareRawOfficeStream(ctx, d, sp, node, sensPol, labelIDs, wm) {
			rawIn := in
			rawIn.RequireConversion = false
			rawIn.WatermarkText = ""
			if rawG, rErr := s.shareGrants.IssueShareStream(ctx, rawIn); rErr == nil {
				out.RawStreamURL = rawG.URL
			}
		}
	}
	if d.Mode == api.ShareModePreviewAndDL {
		err := s.shareDownload(ctx, sp, root, node, issuer, viewer)
		if errors.Is(err, api.ErrStepUpRequired) || errors.Is(err, api.ErrDownloadIPDenied) || errors.Is(err, api.ErrForbidden) || errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrSensitivityDownloadDisabled) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		in.Action = "download"
		in.RequireConversion = false
		if !sp.WatermarkOnDownload && !sensPol.ForceWatermark {
			in.WatermarkText = ""
		}
		g, err := s.shareGrants.IssueShareStream(ctx, in)
		if err != nil {
			return out, err
		}
		out.DownloadURL = g.URL
		out.StreamExpiresAt = g.ExpiresAt
	}
	return out, nil
}

func (s *Store) AccessShare(ctx context.Context, rawToken, password string, actor api.Actor, now int64) (api.ShareAccessResult, error) {
	return s.accessShareFile(ctx, rawToken, password, "", actor, now)
}

func (s *Store) AccessShareNode(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (api.ShareAccessResult, error) {
	if nodeID == "" {
		return api.ShareAccessResult{}, api.ErrInvalidInput
	}
	return s.accessShareFile(ctx, rawToken, password, nodeID, actor, now)
}

func (s *Store) accessShareFile(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (api.ShareAccessResult, error) {
	var out api.ShareAccessResult
	var accessedShare shareDoc
	token, err := s.withShareView(ctx, rawToken, password, actor, now, func(d shareAccess, root nodeDoc, sp spaceDoc, issuer api.Actor, v shareView) error {
		id := nodeID
		if id == "" {
			id = root.NodeID
		}
		node, err := s.shareTarget(ctx, d, root, id, issuer)
		if err != nil {
			return err
		}
		out, err = s.buildShareFileAccess(ctx, d.shareDoc, sp, root, node, issuer, actor, v, now)
		if err == nil {
			accessedShare = d.shareDoc
		}
		return err
	})
	if err != nil {
		return api.ShareAccessResult{}, err
	}
	if actor.AccountID != "" && accessedShare.ShareID != "" {
		s.recordShareReceipt(ctx, actor, accessedShare, now)
	}
	out.ViewToken = token
	return out, nil
}

func (s *Store) AuthorizeShareStream(ctx context.Context, in api.ShareStreamCheck) error {
	ctx = hotcache.WithFreshReads(ctx)
	now := clock.Now(s.clock).UnixMilli()
	viewer := api.Actor{AccountID: in.AccountID, SessionID: in.SessionID, ClientIP: in.ClientIP, ShareAdmission: api.ShareAdmission{VisitorToken: in.VisitorToken}}
	d, root, sp, err := s.readShare(ctx, datastore.Eq("shareId", in.ShareID), viewer, now)
	if err != nil {
		return err
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	if in.ShareRevision != d.Revision {
		return api.ErrShareUnauthorized
	}
	if _, err = checkView(ctx, st, in.ViewID, d.shareDoc, viewer, now); err != nil {
		return err
	}
	issuer, err := s.activeIssuer(ctx, d.shareDoc, now)
	if err != nil {
		return err
	}
	node, err := s.shareTarget(ctx, d, root, in.NodeID, issuer)
	if err != nil {
		return err
	}
	if node.Kind != api.NodeKindFile || node.CurrentVersionNo != in.VersionNo || node.BlobHash != in.SHA256 || node.Name != in.Filename || node.MIMEType != in.MIMEType {
		return api.ErrNotFound
	}
	if node.NodeID != root.NodeID {
		sensPol, sErr := s.resolveNodeSensitivity(ctx, sp, node)
		if sErr != nil {
			return sErr
		}
		if err := checkSensitivityShare(sensPol, d.AccessScope, ""); err != nil {
			return err
		}
	}
	switch in.Action {
	case "preview":
		if canStreamPreview(node) {
			if in.RequireConversion == (node.PreviewKind == "office") {
				return nil
			}
			if !in.RequireConversion && node.PreviewKind == "office" {
				sensPol, labelIDs, sErr := s.resolveNodeSensitivityWithLabels(ctx, sp, node)
				if sErr != nil {
					return sErr
				}
				wm, _ := s.renderShareWatermark(sp, node, d.shareDoc, viewer)
				if sensPol.ForceWatermark {
					wm = true
				}
				if s.canShareRawOfficeStream(ctx, d.shareDoc, sp, node, sensPol, labelIDs, wm) {
					return nil
				}
			}
		}
	case "download":
		if d.Mode == api.ShareModePreviewAndDL {
			return s.shareDownload(ctx, sp, root, node, issuer, viewer)
		}
	}
	return api.ErrForbidden
}

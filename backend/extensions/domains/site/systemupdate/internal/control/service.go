package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

var (
	auditSaveSource   = audit.Define("systemupdate.source_save")
	auditVerifySource = audit.Define("systemupdate.source_verify")
	auditStageRelease = audit.Define("systemupdate.stage")
	auditApplyRelease = audit.Define("systemupdate.apply")
)

type Service struct {
	Store   Store
	Feed    release.FeedClient
	Host    release.HostAgent
	Secrets secretport.Reader
	Audit   audit.Recorder
	Clock   clock.Source
	Random  io.Reader
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func currentPlatform() release.TargetPlatform {
	return release.TargetPlatform{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func (s *Service) GetStatus(ctx context.Context) Result[release.HostStatus] {
	if s.Host == nil {
		return Result[release.HostStatus]{Outcome: OutcomeServiceUnavailable}
	}
	st, err := s.Host.Status(ctx)
	if err != nil {
		return Result[release.HostStatus]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	if s.Store != nil && (st.Phase == release.PhaseSucceeded || st.Phase == release.PhaseRolledBack) {
		var ts time.Time
		if st.LastTransitionAt != nil {
			ts = *st.LastTransitionAt
		}
		_ = s.Store.ReconcilePendingOperations(ctx, st.ActiveVersion, st.LastRolledBackFrom, st.LastFailureReason, ts)
	}
	return Result[release.HostStatus]{Value: st, Outcome: OutcomeOK}
}

func (s *Service) GetSource(ctx context.Context) Result[SourceView] {
	if s.Store == nil || s.Feed == nil {
		return Result[SourceView]{Outcome: OutcomeServiceUnavailable}
	}
	rec, exists, err := s.Store.LoadConfig(ctx)
	if err != nil {
		return Result[SourceView]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	return Result[SourceView]{Value: s.toSourceView(rec, exists), Outcome: OutcomeOK}
}

func (s *Service) SaveSource(ctx context.Context, actorAccountID string, in SaveSourceInput) Result[SourceView] {
	if s.Store == nil || s.Feed == nil || s.Audit == nil {
		return Result[SourceView]{Outcome: OutcomeServiceUnavailable}
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	switch mode {
	case "default", "custom", "disabled":
	default:
		return Result[SourceView]{Outcome: OutcomeInvalidSource}
	}
	channel := strings.TrimSpace(in.Channel)
	if channel == "" {
		channel = "stable"
	}
	if !release.ValidChannelName(channel) {
		return Result[SourceView]{Outcome: OutcomeInvalidSource}
	}

	authMode := strings.ToLower(strings.TrimSpace(in.AuthMode))
	if authMode == "" {
		authMode = "none"
	}
	switch authMode {
	case "none", "bearer", "secret_ref":
	default:
		return Result[SourceView]{Outcome: OutcomeInvalidSource}
	}

	customURL := strings.TrimSpace(in.CustomFeedURL)
	if mode == "custom" {
		if !validSourceURLSyntax(customURL) {
			return Result[SourceView]{Outcome: OutcomeInvalidSource}
		}
	} else {
		customURL = ""
	}

	secretRes := strings.TrimSpace(in.SecretResource)
	if authMode == "secret_ref" {
		if !validSecretResourceName(secretRes) {
			return Result[SourceView]{Outcome: OutcomeInvalidSource}
		}
	} else {
		secretRes = ""
	}

	event := audit.Event{
		Action:  auditSaveSource,
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("system_update_source", mode+":"+channel),
		Outcome: audit.Failed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	existing, hasExisting, err := s.Store.LoadConfig(ctx)
	if err != nil {
		return Result[SourceView]{Outcome: OutcomeServiceUnavailable, Err: err}
	}

	var bearer string
	if authMode == "bearer" {
		provided := strings.TrimSpace(in.BearerToken)
		switch {
		case provided != "":
			bearer = provided
		case hasExisting && existing.AuthMode == "bearer" && sameOrigin(existing.CustomFeedURL, customURL) && existing.Mode == mode:
			bearer = existing.BearerToken
		default:
			return Result[SourceView]{Outcome: OutcomeInvalidSource}
		}
	}

	// Preserve anti-replay sequence watermark only when feed URL and channel remain identical.
	var nextSeq uint64
	if hasExisting && existing.Mode == mode && existing.CustomFeedURL == customURL && existing.Channel == channel {
		nextSeq = existing.LastSequence
	}

	now := s.now()
	nextRec := SourceRecord{
		Mode:               mode,
		CustomFeedURL:      customURL,
		Channel:            channel,
		AuthMode:           authMode,
		BearerToken:        bearer,
		SecretResource:     secretRes,
		LastSequence:       nextSeq,
		UpdatedByAccountID: actorAccountID,
		UpdatedAt:          now,
	}
	if err := s.Store.SaveConfig(ctx, nextRec); err != nil {
		return Result[SourceView]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	event.Outcome = audit.Succeeded
	return Result[SourceView]{Value: s.toSourceView(nextRec, true), Outcome: OutcomeOK}
}

func (s *Service) VerifySource(ctx context.Context, actorAccountID string, in SaveSourceInput) Result[VerifySourceResult] {
	if s.Feed == nil || s.Audit == nil {
		return Result[VerifySourceResult]{Outcome: OutcomeServiceUnavailable}
	}
	channel := strings.TrimSpace(in.Channel)
	if channel == "" {
		channel = "stable"
	}
	if !release.ValidChannelName(channel) {
		return Result[VerifySourceResult]{Outcome: OutcomeInvalidSource}
	}
	event := audit.Event{
		Action:  auditVerifySource,
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("system_update_source", channel),
		Outcome: audit.Failed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	rec := SourceRecord{
		Mode:           strings.ToLower(strings.TrimSpace(in.Mode)),
		CustomFeedURL:  strings.TrimSpace(in.CustomFeedURL),
		Channel:        channel,
		AuthMode:       strings.ToLower(strings.TrimSpace(in.AuthMode)),
		BearerToken:    strings.TrimSpace(in.BearerToken),
		SecretResource: strings.TrimSpace(in.SecretResource),
	}
	if rec.Mode == "" {
		if rec.CustomFeedURL != "" {
			rec.Mode = "custom"
		} else {
			rec.Mode = "default"
		}
	}
	if rec.AuthMode == "" {
		rec.AuthMode = "none"
	}
	// Allow reusing stored bearer token if verifying the currently saved origin without re-typing token.
	if rec.AuthMode == "bearer" && rec.BearerToken == "" && s.Store != nil {
		if saved, ok, err := s.Store.LoadConfig(ctx); err == nil && ok && saved.AuthMode == "bearer" && sameOrigin(saved.CustomFeedURL, rec.CustomFeedURL) {
			rec.BearerToken = saved.BearerToken
		}
	}

	ep, out := s.resolveEndpoint(ctx, rec)
	if out != OutcomeOK {
		return Result[VerifySourceResult]{Outcome: out}
	}

	verifiedCh, err := s.Feed.FetchChannel(ctx, ep)
	if err != nil {
		return mapFeedError[VerifySourceResult](err)
	}
	tg := currentPlatform()
	targetPresent := false
	for _, r := range verifiedCh.Index.Releases {
		if r.Version == verifiedCh.Index.LatestVersion {
			if ref, ok := r.Targets[tg.Name()]; ok {
				if _, err := s.Feed.FetchManifest(ctx, ep, verifiedCh.ChannelURL, ref, r.Version, tg); err != nil {
					return mapFeedError[VerifySourceResult](err)
				}
				targetPresent = true
			}
			break
		}
	}
	event.Outcome = audit.Succeeded
	return Result[VerifySourceResult]{
		Outcome: OutcomeOK,
		Value: VerifySourceResult{
			Channel:        verifiedCh.Index.Channel,
			Sequence:       verifiedCh.Index.Sequence,
			LatestVersion:  verifiedCh.Index.LatestVersion,
			MatchedKeyID:   verifiedCh.MatchedKeyID,
			TargetPlatform: tg.Name(),
			TargetPresent:  targetPresent,
			ReleaseCount:   len(verifiedCh.Index.Releases),
		},
	}
}

func (s *Service) CheckUpdates(ctx context.Context, preferredLocales []string) Result[CheckResult] {
	if s.Store == nil || s.Feed == nil || s.Host == nil {
		return Result[CheckResult]{Outcome: OutcomeServiceUnavailable}
	}
	hostSt, err := s.Host.Status(ctx)
	if err != nil {
		return Result[CheckResult]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	rec, exists, err := s.Store.LoadConfig(ctx)
	if err != nil {
		return Result[CheckResult]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	if !exists {
		rec = s.defaultRecord()
	}
	ep, out := s.resolveEndpoint(ctx, rec)
	if out != OutcomeOK {
		return Result[CheckResult]{Outcome: out}
	}
	verifiedCh, err := s.Feed.FetchChannel(ctx, ep)
	if err != nil {
		return mapFeedError[CheckResult](err)
	}
	if exists && verifiedCh.Index.Sequence > rec.LastSequence {
		_ = s.Store.AdvanceSequenceWatermark(ctx, verifiedCh.Index.Sequence)
	}

	tg := currentPlatform()
	cachedSet := make(map[string]bool, len(hostSt.CachedVersions))
	for _, v := range hostSt.CachedVersions {
		cachedSet[v] = true
	}

	candidates := make([]CandidateView, 0, len(verifiedCh.Index.Releases))
	for _, rel := range verifiedCh.Index.Releases {
		act, issue := release.EvaluateTransition(hostSt.ActiveVersion, hostSt.ActiveMinRollback, rel.Version, rel.MinUpgradeFrom)
		_, hasTarget := rel.Targets[tg.Name()]
		allowed := issue == release.CompatOK && (hasTarget || cachedSet[rel.Version]) && hostSt.Mode == release.ModeManaged
		var blockReason string
		switch {
		case issue == release.CompatSameVersion:
			blockReason = "already_active"
		case issue == release.CompatUpgradeBaseTooOld:
			blockReason = "upgrade_base_too_old"
		case issue == release.CompatRollbackBlockedBySchema:
			blockReason = "rollback_blocked_by_schema"
		case !hasTarget && !cachedSet[rel.Version]:
			blockReason = "target_missing"
		case hostSt.Mode != release.ModeManaged:
			blockReason = "host_not_managed"
		}
		candidates = append(candidates, CandidateView{
			Version:            rel.Version,
			PublishedAt:        rel.PublishedAt,
			Action:             act,
			Allowed:            allowed,
			BlockReason:        blockReason,
			MinUpgradeFrom:     rel.MinUpgradeFrom,
			MinRollbackVersion: rel.MinRollbackVersion,
			MigrationNotice:    rel.MigrationNotice,
			ReleaseNote:        pickLocalizedNote(rel.Notes, preferredLocales),
			TargetAvailable:    hasTarget,
			LocallyCached:      cachedSet[rel.Version],
		})
	}
	return Result[CheckResult]{
		Outcome: OutcomeOK,
		Value: CheckResult{
			Channel:        verifiedCh.Index.Channel,
			Sequence:       verifiedCh.Index.Sequence,
			LatestVersion:  verifiedCh.Index.LatestVersion,
			ActiveVersion:  hostSt.ActiveVersion,
			TargetPlatform: tg.Name(),
			Releases:       candidates,
		},
	}
}

func (s *Service) StageRelease(ctx context.Context, actorAccountID, targetVersion string) Result[release.ReleaseManifest] {
	if s.Store == nil || s.Feed == nil || s.Host == nil || s.Audit == nil {
		return Result[release.ReleaseManifest]{Outcome: OutcomeServiceUnavailable}
	}
	sv, err := release.ParseSemVer(targetVersion)
	if err != nil {
		return Result[release.ReleaseManifest]{Outcome: OutcomeInvalidVersion}
	}
	canonVer := sv.CoreString()

	event := audit.Event{
		Action:  auditStageRelease,
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("system_release", canonVer),
		Outcome: audit.Failed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	hostSt, err := s.Host.Status(ctx)
	if err != nil {
		return Result[release.ReleaseManifest]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	if hostSt.Mode != release.ModeManaged {
		event.Outcome = audit.Denied
		return Result[release.ReleaseManifest]{Outcome: OutcomeHostNotManaged}
	}

	manifest, stageRes := s.fetchAndStageFromFeed(ctx, hostSt, canonVer)
	if stageRes.Outcome != OutcomeOK {
		return stageRes
	}
	event.Outcome = audit.Succeeded
	return Result[release.ReleaseManifest]{Value: manifest, Outcome: OutcomeOK}
}

func (s *Service) ApplyRelease(ctx context.Context, actorAccountID, requestedAction, targetVersion string) Result[OperationRecord] {
	if s.Store == nil || s.Feed == nil || s.Host == nil || s.Audit == nil {
		return Result[OperationRecord]{Outcome: OutcomeServiceUnavailable}
	}
	reqAct := release.ActionKind(strings.ToLower(strings.TrimSpace(requestedAction)))
	if reqAct != release.ActionUpgrade && reqAct != release.ActionRollback {
		return Result[OperationRecord]{Outcome: OutcomeActionDirectionMismatch}
	}
	sv, err := release.ParseSemVer(targetVersion)
	if err != nil {
		return Result[OperationRecord]{Outcome: OutcomeInvalidVersion}
	}
	canonVer := sv.CoreString()

	event := audit.Event{
		Action:  auditApplyRelease,
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("system_release", string(reqAct)+":"+canonVer),
		Outcome: audit.Failed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	hostSt, err := s.Host.Status(ctx)
	if err != nil {
		return Result[OperationRecord]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	if hostSt.Mode != release.ModeManaged {
		event.Outcome = audit.Denied
		return Result[OperationRecord]{Outcome: OutcomeHostNotManaged}
	}

	// Check local cache first so offline rollback works even without remote feed connectivity.
	cachedManifest, isCached, err := s.Host.HasCachedRelease(ctx, canonVer)
	if err != nil {
		return Result[OperationRecord]{Outcome: OutcomeServiceUnavailable, Err: err}
	}

	var minUpgradeFrom string
	if isCached {
		minUpgradeFrom = cachedManifest.MinUpgradeFrom
	}

	computedAct, issue := release.EvaluateTransition(hostSt.ActiveVersion, hostSt.ActiveMinRollback, canonVer, minUpgradeFrom)
	if out := mapCompatibilityIssue[OperationRecord](issue, minUpgradeFrom, hostSt.ActiveMinRollback); out.Outcome != OutcomeOK {
		event.Outcome = audit.Denied
		return out
	}
	if computedAct != reqAct {
		event.Outcome = audit.Denied
		return Result[OperationRecord]{Outcome: OutcomeActionDirectionMismatch}
	}

	if !isCached {
		_, stageRes := s.fetchAndStageFromFeed(ctx, hostSt, canonVer)
		if stageRes.Outcome != OutcomeOK {
			return Result[OperationRecord]{
				Outcome:            stageRes.Outcome,
				MinUpgradeFrom:     stageRes.MinUpgradeFrom,
				MinRollbackVersion: stageRes.MinRollbackVersion,
				TargetPlatform:     stageRes.TargetPlatform,
				Version:            stageRes.Version,
				Err:                stageRes.Err,
			}
		}
	}

	now := s.now()
	opID, err := entropy.UUIDv7At(s.Random, now)
	if err != nil {
		return Result[OperationRecord]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	op := OperationRecord{
		OperationID:    opID,
		Action:         string(reqAct),
		FromVersion:    hostSt.ActiveVersion,
		TargetVersion:  canonVer,
		Status:         "switching",
		ActorAccountID: actorAccountID,
		CreatedAt:      now,
	}
	if err := s.Host.RequestSwitch(ctx, release.SwitchIntent{
		OperationID:   opID,
		Action:        reqAct,
		TargetVersion: canonVer,
		RequestedAt:   now,
	}); err != nil {
		return mapHostError[OperationRecord](err)
	}
	if err := s.Store.CreateOperation(ctx, op); err != nil {
		return Result[OperationRecord]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	event.Outcome = audit.Succeeded
	return Result[OperationRecord]{Value: op, Outcome: OutcomeOK}
}

func (s *Service) ListOperations(ctx context.Context, page, pageSize int) Result[struct {
	Items []OperationRecord
	Total int64
}] {
	type pageOut = struct {
		Items []OperationRecord
		Total int64
	}
	if s.Store == nil {
		return Result[pageOut]{Outcome: OutcomeServiceUnavailable}
	}
	if s.Host != nil {
		if st, err := s.Host.Status(ctx); err == nil && (st.Phase == release.PhaseSucceeded || st.Phase == release.PhaseRolledBack) {
			var ts time.Time
			if st.LastTransitionAt != nil {
				ts = *st.LastTransitionAt
			}
			_ = s.Store.ReconcilePendingOperations(ctx, st.ActiveVersion, st.LastRolledBackFrom, st.LastFailureReason, ts)
		}
	}
	items, total, err := s.Store.ListOperations(ctx, page, pageSize)
	if err != nil {
		return Result[pageOut]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	return Result[pageOut]{Value: pageOut{Items: items, Total: total}, Outcome: OutcomeOK}
}

func (s *Service) fetchAndStageFromFeed(ctx context.Context, hostSt release.HostStatus, canonVer string) (release.ReleaseManifest, Result[release.ReleaseManifest]) {
	rec, exists, err := s.Store.LoadConfig(ctx)
	if err != nil {
		return release.ReleaseManifest{}, Result[release.ReleaseManifest]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	if !exists {
		rec = s.defaultRecord()
	}
	ep, out := s.resolveEndpoint(ctx, rec)
	if out != OutcomeOK {
		return release.ReleaseManifest{}, Result[release.ReleaseManifest]{Outcome: out}
	}
	verifiedCh, err := s.Feed.FetchChannel(ctx, ep)
	if err != nil {
		return release.ReleaseManifest{}, mapFeedError[release.ReleaseManifest](err)
	}
	if exists && verifiedCh.Index.Sequence > rec.LastSequence {
		_ = s.Store.AdvanceSequenceWatermark(ctx, verifiedCh.Index.Sequence)
	}

	var matched *release.ChannelRelease
	for i := range verifiedCh.Index.Releases {
		if verifiedCh.Index.Releases[i].Version == canonVer {
			matched = &verifiedCh.Index.Releases[i]
			break
		}
	}
	if matched == nil {
		return release.ReleaseManifest{}, Result[release.ReleaseManifest]{Outcome: OutcomeVersionNotFound, Version: canonVer}
	}

	_, issue := release.EvaluateTransition(hostSt.ActiveVersion, hostSt.ActiveMinRollback, canonVer, matched.MinUpgradeFrom)
	if compatRes := mapCompatibilityIssue[release.ReleaseManifest](issue, matched.MinUpgradeFrom, hostSt.ActiveMinRollback); compatRes.Outcome != OutcomeOK {
		return release.ReleaseManifest{}, compatRes
	}

	tg := currentPlatform()
	ref, ok := matched.Targets[tg.Name()]
	if !ok {
		return release.ReleaseManifest{}, Result[release.ReleaseManifest]{Outcome: OutcomeTargetMissing, TargetPlatform: tg.Name()}
	}

	verifiedRM, err := s.Feed.FetchManifest(ctx, ep, verifiedCh.ChannelURL, ref, canonVer, tg)
	if err != nil {
		return release.ReleaseManifest{}, mapFeedError[release.ReleaseManifest](err)
	}
	err = s.Host.StageBundle(ctx, release.StageCommit{
		Manifest:    verifiedRM.Manifest,
		RawManifest: verifiedRM.RawJSON,
		RawSig:      verifiedRM.RawSig,
	}, func(dst io.Writer) error {
		return s.Feed.DownloadBundle(ctx, ep, verifiedRM.ManifestURL, verifiedRM.Manifest.Archive, dst)
	})
	if err != nil {
		if _, ok := release.ClassifyError(err); ok {
			return release.ReleaseManifest{}, mapFeedError[release.ReleaseManifest](err)
		}
		return release.ReleaseManifest{}, Result[release.ReleaseManifest]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	return verifiedRM.Manifest, Result[release.ReleaseManifest]{Value: verifiedRM.Manifest, Outcome: OutcomeOK}
}

func (s *Service) defaultRecord() SourceRecord {
	mode := "disabled"
	if s.Feed != nil && s.Feed.DefaultBaseURL() != "" {
		mode = "default"
	}
	return SourceRecord{
		Mode:     mode,
		Channel:  "stable",
		AuthMode: "none",
	}
}

func (s *Service) toSourceView(rec SourceRecord, exists bool) SourceView {
	if !exists {
		rec = s.defaultRecord()
	}
	var effectiveURL string
	switch rec.Mode {
	case "default":
		effectiveURL = s.Feed.DefaultBaseURL()
	case "custom":
		effectiveURL = rec.CustomFeedURL
	}
	keyIDs := s.Feed.TrustedKeyIDs()
	if keyIDs == nil {
		keyIDs = []string{}
	}
	var updatedAt *time.Time
	if exists && !rec.UpdatedAt.IsZero() {
		ts := rec.UpdatedAt
		updatedAt = &ts
	}
	return SourceView{
		Mode:           rec.Mode,
		EffectiveURL:   effectiveURL,
		CustomFeedURL:  rec.CustomFeedURL,
		Channel:        rec.Channel,
		AuthMode:       rec.AuthMode,
		SecretResource: rec.SecretResource,
		HasCredentials: (rec.AuthMode == "bearer" && rec.BearerToken != "") || (rec.AuthMode == "secret_ref" && rec.SecretResource != ""),
		TrustedKeyIDs:  keyIDs,
		LastSequence:   rec.LastSequence,
		UpdatedAt:      updatedAt,
	}
}

func (s *Service) resolveEndpoint(ctx context.Context, rec SourceRecord) (release.Endpoint, Outcome) {
	var baseURL string
	switch rec.Mode {
	case "disabled":
		return release.Endpoint{}, OutcomeSourceNotConfigured
	case "default":
		baseURL = s.Feed.DefaultBaseURL()
		if baseURL == "" {
			return release.Endpoint{}, OutcomeSourceNotConfigured
		}
	case "custom":
		baseURL = rec.CustomFeedURL
		if baseURL == "" {
			return release.Endpoint{}, OutcomeSourceNotConfigured
		}
	default:
		return release.Endpoint{}, OutcomeInvalidSource
	}

	ep := release.Endpoint{
		BaseURL:     baseURL,
		Channel:     rec.Channel,
		Auth:        release.AuthNone,
		MinSequence: rec.LastSequence,
	}
	switch rec.AuthMode {
	case "", "none":
	case "bearer":
		if rec.BearerToken == "" {
			return release.Endpoint{}, OutcomeInvalidSource
		}
		ep.Auth = release.AuthBearer
		ep.BearerToken = rec.BearerToken
	case "secret_ref":
		if s.Secrets == nil || !s.Secrets.Configured() || rec.SecretResource == "" {
			return release.Endpoint{}, OutcomeInvalidSource
		}
		txt, err := s.Secrets.ReadResource(ctx, secretport.Resource(rec.SecretResource))
		if err != nil || txt.State != secretport.Present {
			return release.Endpoint{}, OutcomeInvalidSource
		}
		tok, err := extractBearerFromSecretJSON(txt.Value)
		if err != nil {
			return release.Endpoint{}, OutcomeInvalidSource
		}
		ep.Auth = release.AuthBearer
		ep.BearerToken = tok
	default:
		return release.Endpoint{}, OutcomeInvalidSource
	}
	return ep, OutcomeOK
}

func extractBearerFromSecretJSON(raw string) (string, error) {
	var obj struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || strings.TrimSpace(obj.Token) == "" {
		return "", errors.New("missing token field in secret resource")
	}
	return strings.TrimSpace(obj.Token), nil
}

func mapCompatibilityIssue[T any](issue release.CompatibilityIssue, minUpgrade, minRollback string) Result[T] {
	switch issue {
	case release.CompatOK:
		return Result[T]{Outcome: OutcomeOK}
	case release.CompatSameVersion:
		return Result[T]{Outcome: OutcomeAlreadyOnVersion}
	case release.CompatUpgradeBaseTooOld:
		return Result[T]{Outcome: OutcomeUpgradeBaseTooOld, MinUpgradeFrom: minUpgrade}
	case release.CompatRollbackBlockedBySchema:
		return Result[T]{Outcome: OutcomeRollbackBlockedBySchema, MinRollbackVersion: minRollback}
	default:
		return Result[T]{Outcome: OutcomeInvalidVersion}
	}
}

func mapFeedError[T any](err error) Result[T] {
	kind, ok := release.ClassifyError(err)
	if !ok {
		return Result[T]{Outcome: OutcomeFeedUnavailable, Err: err}
	}
	switch kind {
	case release.ErrInvalidEndpoint:
		return Result[T]{Outcome: OutcomeInvalidSource, Err: err}
	case release.ErrBlockedAddress:
		return Result[T]{Outcome: OutcomeBlockedAddress, Err: err}
	case release.ErrUntrustedSignature:
		return Result[T]{Outcome: OutcomeUntrustedSignature, Err: err}
	case release.ErrExpiredFeed:
		return Result[T]{Outcome: OutcomeFeedExpired, Err: err}
	case release.ErrReplaySequence, release.ErrInvalidContract, release.ErrArtifactNotFound:
		return Result[T]{Outcome: OutcomeInvalidContract, Err: err}
	case release.ErrTargetPlatformMissing:
		return Result[T]{Outcome: OutcomeTargetMissing, TargetPlatform: currentPlatform().Name(), Err: err}
	case release.ErrHostNotManaged:
		return Result[T]{Outcome: OutcomeHostNotManaged, Err: err}
	case release.ErrOperationBusy:
		return Result[T]{Outcome: OutcomeOperationBusy, Err: err}
	default:
		return Result[T]{Outcome: OutcomeFeedUnavailable, Err: err}
	}
}

func mapHostError[T any](err error) Result[T] {
	kind, ok := release.ClassifyError(err)
	if !ok {
		return Result[T]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
	switch kind {
	case release.ErrHostNotManaged:
		return Result[T]{Outcome: OutcomeHostNotManaged, Err: err}
	case release.ErrOperationBusy:
		return Result[T]{Outcome: OutcomeOperationBusy, Err: err}
	default:
		return Result[T]{Outcome: OutcomeServiceUnavailable, Err: err}
	}
}

func validSourceURLSyntax(raw string) bool {
	if raw == "" || len(raw) > 512 || strings.ContainsAny(raw, " \\\r\n\t#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return true
}

func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func validSecretResourceName(name string) bool {
	if len(name) == 0 || len(name) > 128 || strings.Contains(name, "..") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func pickLocalizedNote(notes map[string]string, preferred []string) string {
	if len(notes) == 0 {
		return ""
	}
	for _, lang := range preferred {
		if v, ok := notes[lang]; ok && v != "" {
			return v
		}
		if strings.HasPrefix(strings.ToLower(lang), "zh") {
			if v, ok := notes["zh-Hans"]; ok && v != "" {
				return v
			}
		}
	}
	if v, ok := notes["en"]; ok && v != "" {
		return v
	}
	keys := make([]string, 0, len(notes))
	for k := range notes {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return notes[keys[0]]
}

// Package audit describes high-risk action decisions and their durable acknowledgements.
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
)

var ErrDisabled = errors.New("audit persistence disabled")
var ErrUnconfirmed = errors.New("audit persistence unconfirmed")

// Define takes a static owner-declared action. Public inputs never supply action names.
type Action struct{ name string }

func Define(name string) Action { return Action{name} }
func (a Action) String() string { return a.name }

type Outcome string

const (
	Allowed     Outcome = "allowed"
	Succeeded   Outcome = "succeeded"
	Denied      Outcome = "denied"
	Failed      Outcome = "failed"
	Unchanged   Outcome = "unchanged"
	Unconfirmed Outcome = "unconfirmed"
)

// WriteFailure preserves uncertainty when the database could not acknowledge a
// commit. Wrapped provider errors remain private to the decision owner.
func WriteFailure(err error) Outcome {
	if fault.Is(err, transaction.ErrCommitUnconfirmed) {
		return Unconfirmed
	}
	return Failed
}

type Reference struct{ value string }

func (r Reference) String() string { return r.value }

// Ref makes a comparable, typed reference. It accepts only identifiers the
// calling owner is entitled to name. A zero reference means unknown or absent.
func Ref(kind, identifier string) Reference {
	if !label(kind) || identifier == "" {
		return Reference{}
	}
	digest := sha256.Sum256([]byte(kind + "\x00" + identifier))
	return Reference{kind + ":" + hex.EncodeToString(digest[:])}
}
func UUID(verified string) Reference { return Ref("uuid", verified) }
func UID(verified int64) Reference {
	if verified < 0 {
		return Reference{}
	}
	return Ref("uid", strconv.FormatInt(verified, 10))
}

type Event struct {
	Action        Action
	Actor, Object Reference
	Outcome       Outcome
	Category      string
	ActorDisplay  string
	ObjectDisplay string
	ClientIP      string
	UserAgent     string
	SessionID     string
	Summary       string
	Details       string
}

// RequestMeta carries per-request network and session attribution attached by HTTP middleware
// so all domain audit emissions inherit ClientIP, UserAgent, and SessionID automatically.
type RequestMeta struct {
	ClientIP  string
	UserAgent string
	SessionID string
}

type requestMetaKey struct{}

// WithRequestMeta attaches request attribution metadata onto ctx for downstream audit recording.
func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

// RequestMetaFrom extracts request attribution metadata previously attached to ctx.
func RequestMetaFrom(ctx context.Context) RequestMeta {
	if ctx == nil {
		return RequestMeta{}
	}
	if v, ok := ctx.Value(requestMetaKey{}).(RequestMeta); ok {
		return v
	}
	return RequestMeta{}
}

// DeriveCategory classifies an action name into a coarse operational category when not explicitly provided.
func DeriveCategory(action string) string {
	prefix, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(action)), ".")
	switch prefix {
	case "accounts", "passkeys", "pats", "federation", "verification", "invitations":
		return "auth"
	case "spaces", "comments", "approvals", "locks", "feedback", "blobs":
		return "content"
	case "sync":
		return "sync"
	case "acl", "rbac", "dlp", "retention", "secrets", "auditquery":
		return "security"
	case "teams", "profiles":
		return "directory"
	case "ai", "search", "webhooks", "notifications":
		return "platform"
	default:
		return "system"
	}
}
type Recorder interface {
	Record(context.Context, Event) error
}

// Emit leaves the business result with the owner. Persistence and its failure
// diagnostics belong to the selected recorder.
func Emit(ctx context.Context, recorder Recorder, event Event) error {
	if recorder == nil {
		return nil
	}
	return Confirm(ctx, recorder, event)
}

// Confirm requires an acknowledgement. An external callback that panics cannot
// turn a committed business operation into a different HTTP response.
func Confirm(ctx context.Context, recorder Recorder, event Event) (err error) {
	if recorder == nil {
		return ErrDisabled
	}
	defer func() {
		if recover() != nil {
			err = ErrUnconfirmed
		}
	}()
	return recorder.Record(ctx, event)
}

// Fact is the value submitted to a durable sink. Replays preserve ID and time.
type Fact struct {
	ID, CorrelationID, Action, Actor, Object, Outcome string
	OccurredAt                                        time.Time
	ChainStream                                       string
	ChainSeq                                          int64
	PrevHash                                          string
	EntryHash                                         string
	HashVersion                                       int
	Category                                          string
	ActorDisplay                                      string
	ObjectDisplay                                     string
	ClientIP                                          string
	UserAgent                                         string
	SessionID                                         string
	Summary                                           string
	Details                                           string
}

// HasEnrichedMeta reports whether this fact carries v2 attribution or summary metadata.
func (f Fact) HasEnrichedMeta() bool {
	return f.Category != "" ||
		f.ActorDisplay != "" ||
		f.ObjectDisplay != "" ||
		f.ClientIP != "" ||
		f.UserAgent != "" ||
		f.SessionID != "" ||
		f.Summary != "" ||
		f.Details != ""
}
type Sink interface {
	Store(context.Context, Fact) error
}

// QueryFilter specifies multi-dimensional filter criteria for querying durable audit records.
type QueryFilter struct {
	Action        string
	ActionPrefix  string
	Category      string
	Actor         string
	Object        string
	Outcome       string
	ClientIP      string
	CorrelationID string
	SessionID     string
	From          *time.Time
	To            *time.Time
	Page          int
	PageSize      int
}

// QueryPage holds a paginated result slice of immutable audit facts.
type QueryPage struct {
	Items []Fact
	Total int64
}

// Reader provides paginated read and compliance export access to durable audit facts ("audit.reader@1").
type Reader interface {
	Query(ctx context.Context, filter QueryFilter) (QueryPage, error)
}

func (f Fact) Valid() bool {
	return HexID(f.ID) && HexID(f.CorrelationID) && validAction(f.Action) &&
		validOutcome(Outcome(f.Outcome)) && validRef(f.Actor) && validRef(f.Object) && !f.OccurredAt.IsZero()
}
func HexID(value string) bool {
	return lowerHex(value, 32) && value != "00000000000000000000000000000000"
}
func lowerHex(value string, size int) bool {
	if len(value) != size {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
func validAction(name string) bool {
	if len(name) > 96 || !strings.Contains(name, ".") {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if !label(part) {
			return false
		}
	}
	return true
}
func label(s string) bool {
	if len(s) == 0 || len(s) > 40 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}
func validOutcome(s Outcome) bool {
	switch s {
	case Allowed, Succeeded, Denied, Failed, Unchanged, Unconfirmed:
		return true
	}
	return false
}
func validRef(s string) bool {
	if s == "" {
		return true
	}
	k, v, ok := strings.Cut(s, ":")
	return ok && label(k) && lowerHex(v, 64)
}

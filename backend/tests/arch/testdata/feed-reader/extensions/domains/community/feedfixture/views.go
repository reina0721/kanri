package feedfixture

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"sort"
	"time"
)

type ReviewQuery = struct {
	Sort                     string
	Descending               bool
	Page, Size               int64
	UID                      *int64
	PendingOnly, BlockedOnly bool
}
type ProfileRow = struct {
	ID                      json.Marshaler
	UID                     json.Marshaler
	UUIDLower               json.Marshaler
	UUID                    json.Marshaler
	UserCreateDateTime      json.Marshaler
	PasswordUpdateDateTime  json.Marshaler
	Roles                   json.Marshaler
	AuthenticatorType       json.Marshaler
	UserDataBootstrapHint   json.Marshaler
	Email                   json.Marshaler
	Username                json.Marshaler
	UserNickname            json.Marshaler
	Avatar                  json.Marshaler
	UserBannerImage         json.Marshaler
	Signature               json.Marshaler
	InvitationCode          json.Marshaler
	Gender                  json.Marshaler
	Label                   json.Marshaler
	UserBirthday            json.Marshaler
	EnableCookie            json.Marshaler
	ThemeType               json.Marshaler
	ThemeColor              json.Marshaler
	ThemeColorCustom        json.Marshaler
	Wallpaper               json.Marshaler
	ColoredSideBar          json.Marshaler
	DataSaverMode           json.Marshaler
	NoSearchRecommendations json.Marshaler
	NoRelatedVideos         json.Marshaler
	NoRecentSearch          json.Marshaler
	NoViewHistory           json.Marshaler
	OpenInNewWindow         json.Marshaler
	CurrentLocale           json.Marshaler
	Timezone                json.Marshaler
	UnitSystemType          json.Marshaler
	DevMode                 json.Marshaler
	SharpAppearanceMode     json.Marshaler
	FlatAppearanceMode      json.Marshaler
	TotalCount              json.Marshaler
	IsUpdatedAfterReview    json.Marshaler
	EditOperatorUUID        json.Marshaler
	EditDateTime            json.Marshaler
}
type Composite interface {
	SelfProfile(context.Context, string, string) (ProfileRow, *int64, string, bool, error)
	BootstrapProfile(context.Context, int64, string) (ProfileRow, bool, error)
	ReviewPage(context.Context, ReviewQuery) ([]ProfileRow, int64, error)
}

type Subject = struct {
	UUID string
	UID  *int64
}
type AccountProof interface {
	ValidSession(context.Context, Subject, string) (bool, error)
	HintUUID(context.Context, int64, string) (string, error)
	ProfileAccount(context.Context, Subject, string) (string, int64, error)
}
type FollowingCheck interface {
	IsFollowing(context.Context, string, string) (bool, error)
}
type BlockCheck interface {
	BlockRelations(context.Context, string, string, int64) (bool, bool, bool, error)
}
type Visits interface {
	RecordWatch(context.Context, string, int64, int64, time.Time) error
	RecordHistory(context.Context, string, int64, int64, time.Time) error
}
type Ballot = struct {
	Upvotes, Downvotes int64
	Upvoted, Downvoted bool
}
type Voting interface {
	Votes(context.Context, int64, string) (Ballot, error)
}
type Keyword = struct{ Keyword string }
type Candidates = struct{ IDs []int64 }
type Index interface {
	Enabled() bool
	Candidates(context.Context, Keyword) (Candidates, error)
}
type Decisions interface {
	Protect(bool, func(http.ResponseWriter), func(http.ResponseWriter, *http.Request, Subject) (func(), bool)) http.HandlerFunc
}
type Helpers struct {
	Accounts  AccountProof
	Following FollowingCheck
	Blocking  BlockCheck
	History   Visits
	Votes     Voting
	Search    Index
	Guard     Decisions
	Clock     interface{ Now() time.Time }
}
type helper struct{}

func BindHelpers() (ports Helpers, err error) {
	h := helper{}
	return Helpers{h, h, h, h, h, h, h, h}, nil
}
func (helper) ValidSession(ctx context.Context, s Subject, t string) (bool, error) {
	return s.UUID == "reader" && t == "ok", ctx.Err()
}
func (helper) HintUUID(ctx context.Context, id int64, h string) (string, error) {
	if id == 7 && h == "hint" {
		return "reader", ctx.Err()
	}
	return "", ctx.Err()
}

type absent struct{}

func (absent) Error() string       { return "absent account" }
func (absent) AccountAbsent() bool { return true }
func (helper) ProfileAccount(ctx context.Context, s Subject, t string) (string, int64, error) {
	if ctx.Err() != nil {
		return "", 0, ctx.Err()
	}
	if (s.UUID == "reader" || s.UID != nil && *s.UID == 7) && (t == "ok" || t == "") {
		return "reader", 7, nil
	}
	return "", 0, absent{}
}
func (helper) IsFollowing(ctx context.Context, a, b string) (bool, error) { return false, ctx.Err() }
func (helper) BlockRelations(ctx context.Context, a, b string, uid int64) (bool, bool, bool, error) {
	return false, false, false, ctx.Err()
}
func (helper) RecordWatch(ctx context.Context, _ string, _, _ int64, _ time.Time) error {
	return ctx.Err()
}
func (helper) RecordHistory(ctx context.Context, _ string, _, _ int64, _ time.Time) error {
	return ctx.Err()
}
func (helper) Votes(ctx context.Context, _ int64, _ string) (Ballot, error) {
	return Ballot{}, ctx.Err()
}
func (helper) Enabled() bool { return true }
func (helper) Candidates(ctx context.Context, q Keyword) (Candidates, error) {
	return Candidates{[]int64{4, 1, 1}}, ctx.Err()
}
func (helper) Protect(_ bool, deny func(http.ResponseWriter), next func(http.ResponseWriter, *http.Request, Subject) (func(), bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, _ := r.Cookie("token")
		if cookie == nil || cookie.Value != "ok" {
			deny(w)
			return
		}
		action, ok := next(w, r, Subject{UUID: "reader"})
		if ok {
			action()
		}
	}
}

type VideoViews interface {
	Home(context.Context, int64, string) ([]map[string]any, error)
	ExistsResult(context.Context, int64) (bool, error)
	FindDetail(context.Context, int64) (map[string]any, bool, error)
	ByAuthor(context.Context, int64) ([]map[string]any, error)
	ByKeywords(context.Context, []int64) ([]map[string]any, error)
	ByTags(context.Context, []float64) ([]map[string]any, error)
	PendingVideoList(context.Context) ([]map[string]any, error)
}
type Replacements struct {
	Profiles Composite
	Videos   VideoViews
}
type localSource string

func BindViewData(in Inputs) (ports Replacements, err error) {
	s := localSource(in.Path)
	return Replacements{s, s}, nil
}

type facts struct {
	Accounts []accountLine
	People   []personLine
	Codes    []codeLine
	Settings []settingLine
	Videos   []clipLine
	Blocks   []blockLine
}
type accountLine struct {
	Key, UUID, Token, Hint, Email string
	UID                           int64
	Roles                         []string
}
type personLine struct {
	Key, UUID, Name string
	UID             int64
}
type codeLine struct{ UUID, Code string }
type settingLine struct{ UUID, Locale string }
type clipLine struct {
	Key, Name, Author string
	ID, UID           int64
	Pending           bool
}
type blockLine struct{ Author, Reader, Kind string }

func (s localSource) load(ctx context.Context) (facts, error) {
	var f facts
	if err := ctx.Err(); err != nil {
		return f, err
	}
	b, err := os.ReadFile(string(s))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	return f, err
}
func (s localSource) private(ctx context.Context, match func(accountLine) bool, bootstrap bool) (ProfileRow, *int64, string, bool, error) {
	db, err := s.load(ctx)
	if err != nil {
		return ProfileRow{}, nil, "", false, err
	}
	var out ProfileRow
	var id *int64
	var hint string
	for _, a := range db.Accounts {
		if !match(a) {
			continue
		}
		if id != nil {
			return ProfileRow{}, nil, "", false, errors.New("ambiguous account")
		}
		id = new(a.UID)
		hint = a.Hint
		out = ProfileRow{ID: field(a.Key), UID: field(a.UID), UUIDLower: field(a.UUID), Roles: field(a.Roles), UserDataBootstrapHint: field(a.Hint)}
		var matches int
		for _, p := range db.People {
			if p.UUID == a.UUID {
				out.Username = field(p.Name)
				matches++
			}
		}
		if matches > 1 {
			return ProfileRow{}, nil, "", false, errors.New("ambiguous profile")
		}
		if bootstrap {
			for _, set := range db.Settings {
				if set.UUID == a.UUID {
					out.CurrentLocale = field(set.Locale)
				}
			}
		} else {
			out.Email = field(a.Email)
			for _, code := range db.Codes {
				if code.UUID == a.UUID {
					out.InvitationCode = field(code.Code)
				}
			}
		}
	}
	return out, id, hint, id != nil, nil
}
func (s localSource) SelfProfile(ctx context.Context, uuid, token string) (ProfileRow, *int64, string, bool, error) {
	return s.private(ctx, func(a accountLine) bool { return token != "" && a.UUID == uuid && a.Token == token }, false)
}
func (s localSource) BootstrapProfile(ctx context.Context, uid int64, hint string) (ProfileRow, bool, error) {
	r, _, _, ok, e := s.private(ctx, func(a accountLine) bool { return hint != "" && a.UID == uid && a.Hint == hint }, true)
	return r, ok, e
}
func (s localSource) ReviewPage(ctx context.Context, q ReviewQuery) ([]ProfileRow, int64, error) {
	db, err := s.load(ctx)
	if err != nil {
		return nil, 0, err
	}
	type joined struct {
		account accountLine
		name    *string
	}
	var all []joined
	for _, a := range db.Accounts {
		if q.BlockedOnly && !slices.Contains(a.Roles, "blocked") {
			continue
		}
		base := len(all)
		for _, p := range db.People {
			if p.UUID == a.UUID {
				all = append(all, joined{a, new(p.Name)})
			}
		}
		if len(all) == base {
			all = append(all, joined{account: a})
		}
	}
	matches := func(a accountLine) bool {
		return q.BlockedOnly || (!q.PendingOnly && (q.UID == nil || *q.UID == -1 || *q.UID == a.UID))
	}
	var total int64
	for _, j := range all {
		if matches(j.account) {
			total++
		}
	}
	if q.Sort == "username" {
		sort.SliceStable(all, func(i, j int) bool {
			a, b := "", ""
			if all[i].name != nil {
				a = *all[i].name
			}
			if all[j].name != nil {
				b = *all[j].name
			}
			if q.Descending {
				return a > b
			}
			return a < b
		})
	}
	skip := min(int64(len(all)), (q.Page-1)*q.Size)
	end := min(int64(len(all)), skip+q.Size)
	out := []ProfileRow{}
	for _, j := range all[skip:end] {
		a := j.account
		if !matches(a) {
			continue
		}
		r := ProfileRow{ID: field(a.Key), UUID: field(a.UUID), UID: field(a.UID), Roles: field(a.Roles), Email: field(a.Email)}
		if j.name != nil {
			r.Username = field(*j.name)
		}
		if !q.BlockedOnly {
			for _, c := range db.Codes {
				if c.UUID == a.UUID {
					r.InvitationCode = field(c.Code)
				}
			}
		}
		out = append(out, r)
	}
	return out, total, nil
}
func baseClip(v clipLine) map[string]any {
	return map[string]any{"_id": v.Key, "videoId": v.ID, "title": v.Name, "uploaderId": v.UID}
}
func (s localSource) Home(ctx context.Context, uid int64, hint string) ([]map[string]any, error) {
	db, e := s.load(ctx)
	if e != nil {
		return nil, e
	}
	var out []map[string]any
	for _, v := range db.Videos {
		if v.Pending {
			continue
		}
		for _, p := range db.People {
			if p.UUID != v.Author {
				continue
			}
			r := baseClip(v)
			r["uploader"] = p.Name
			if uid == 7 && hint == "hint" {
				blocked := false
				for _, b := range db.Blocks {
					if b.Kind == "block" && b.Author == p.UUID && b.Reader == "reader" {
						blocked = true
					}
				}
				r["isBlockedByOther"] = blocked
			}
			out = append(out, r)
		}
	}
	return out, nil
}
func (s localSource) ExistsResult(ctx context.Context, id int64) (bool, error) {
	db, e := s.load(ctx)
	if e != nil {
		return false, e
	}
	n := 0
	for _, v := range db.Videos {
		if v.ID == id && !v.Pending {
			n++
		}
	}
	return n == 1, nil
}
func (s localSource) FindDetail(ctx context.Context, id int64) (map[string]any, bool, error) {
	db, e := s.load(ctx)
	if e != nil {
		return nil, false, e
	}
	for _, v := range db.Videos {
		if v.ID != id || v.Pending {
			continue
		}
		for _, p := range db.People {
			if p.UUID == v.Author {
				r := baseClip(v)
				r["uploaderUUID"] = v.Author
				r["uploaderInfo"] = map[string]any{"uid": p.UID, "username": p.Name}
				return r, true, nil
			}
		}
		break
	}
	return nil, false, nil
}
func (s localSource) ByAuthor(ctx context.Context, uid int64) ([]map[string]any, error) {
	db, e := s.load(ctx)
	if e != nil {
		return nil, e
	}
	var out []map[string]any
	for _, v := range db.Videos {
		if v.UID == uid && !v.Pending {
			out = append(out, baseClip(v))
		}
	}
	return out, nil
}
func (s localSource) ByKeywords(ctx context.Context, ids []int64) ([]map[string]any, error) {
	db, e := s.load(ctx)
	if e != nil {
		return nil, e
	}
	var out []map[string]any
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, v := range db.Videos {
			if v.ID != id || v.Pending {
				continue
			}
			for _, p := range db.People {
				if p.UUID == v.Author {
					r := baseClip(v)
					delete(r, "_id")
					r["uploader"] = p.Name
					out = append(out, r)
				}
			}
			break
		}
	}
	return out, nil
}
func (s localSource) ByTags(ctx context.Context, ids []float64) ([]map[string]any, error) {
	_, e := s.load(ctx)
	return []map[string]any{}, e
} // This seed contains no tagged clips.
func (s localSource) PendingVideoList(ctx context.Context) ([]map[string]any, error) {
	db, e := s.load(ctx)
	if e != nil {
		return nil, e
	}
	var out []map[string]any
	for _, v := range db.Videos {
		if !v.Pending {
			continue
		}
		r := baseClip(v)
		r["id"] = v.Key
		r["uploaderInfo"] = nil
		r["uploader"] = nil
		for _, p := range db.People {
			if p.UID == v.UID {
				r["uploaderInfo"] = map[string]any{"_id": p.Key, "id": p.Key, "uid": p.UID, "UUID": p.UUID, "username": p.Name}
				r["uploader"] = p.Name
				break
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func (helper) Now() time.Time { return time.Unix(1730000000, 0).UTC() }

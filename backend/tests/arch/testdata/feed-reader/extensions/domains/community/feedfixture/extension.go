// Package feedfixture is an independent file-backed provider used by the read-model matrix.
package feedfixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Card = struct {
	ID, Description, Duration, EditedAt, Image, Title                         json.Marshaler
	UploadedAt, Uploader, UploaderID, UploaderNickname, VideoID, WatchedCount json.Marshaler
}
type ContentPage = struct {
	Count int64
	Cards []Card
}
type Reader interface {
	Page(context.Context, []string, int64, int64) (ContentPage, error)
}

type Identity interface {
	ValidSession(context.Context, struct {
		UUID string
		UID  *int64
	}, string) (bool, error)
}
type Following interface {
	FollowingAuthors(context.Context, string) ([]string, error)
}
type Groups interface {
	GroupAuthors(context.Context, string, string) ([]string, error)
}
type Sources struct {
	Sessions  Identity
	Following Following
	Groups    Groups
}
type subjects struct{}

func BindSubjects() (ports Sources, err error) {
	s := subjects{}
	return Sources{Sessions: s, Following: s, Groups: s}, nil
}
func (subjects) ValidSession(ctx context.Context, s struct {
	UUID string
	UID  *int64
}, token string) (bool, error) {
	return s.UUID == "reader" && token == "ok", ctx.Err()
}
func (subjects) FollowingAuthors(ctx context.Context, owner string) ([]string, error) {
	return []string{"orphan", "visible"}, ctx.Err()
}
func (subjects) GroupAuthors(ctx context.Context, owner, group string) ([]string, error) {
	if group == "visible" {
		return []string{"visible"}, ctx.Err()
	}
	return nil, ctx.Err()
}
func Load(ctx context.Context, s config.Section) (string, error) {
	path, _ := s.Lookup("FEED_SNAPSHOT_FILE")
	return path, ctx.Err()
}

type Inputs struct{ Path string }

func Bind(in Inputs) (pages Reader, err error) { return snapshot(in.Path), nil }

type snapshot string
type row struct {
	ID, VideoID, Date int64
	Owner, Title      string
	Pending           bool
}
type author struct{ Owner, Name string }

func field(v any) json.Marshaler {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	} // fixed scalar fixture fields
	return json.RawMessage(raw)
}
func (f snapshot) Page(ctx context.Context, authors []string, page, size int64) (ContentPage, error) {
	if err := ctx.Err(); err != nil {
		return ContentPage{}, err
	}
	if page <= 0 || size <= 0 {
		return ContentPage{}, errors.New("invalid page")
	}
	bytes, err := os.ReadFile(string(f))
	if err != nil {
		return ContentPage{}, err
	}
	var data struct {
		Videos  []row
		Authors []author
	}
	if err := json.Unmarshal(bytes, &data); err != nil {
		return ContentPage{}, err
	}
	var matched []row
	for _, v := range data.Videos {
		if !v.Pending && slices.Contains(authors, v.Owner) {
			matched = append(matched, v)
		}
	}
	result := ContentPage{Count: int64(len(matched)), Cards: []Card{}}
	skip := (page - 1) * size
	if skip < 0 || skip >= int64(len(matched)) {
		return result, nil
	}
	type joined struct {
		Video  row
		Author author
	}
	var joinedRows []joined
	for _, v := range matched[skip:min(skip+size, int64(len(matched)))] {
		for _, a := range data.Authors {
			if a.Owner == v.Owner {
				joinedRows = append(joinedRows, joined{v, a})
			}
		}
	}
	sort.SliceStable(joinedRows, func(i, j int) bool { return joinedRows[i].Video.Date > joinedRows[j].Video.Date })
	for _, j := range joinedRows {
		v := j.Video
		result.Cards = append(result.Cards, Card{ID: field(v.ID), VideoID: field(v.VideoID), Title: field(v.Title), UploadedAt: field(v.Date), Uploader: field(j.Author.Name)})
	}
	return result, nil
}

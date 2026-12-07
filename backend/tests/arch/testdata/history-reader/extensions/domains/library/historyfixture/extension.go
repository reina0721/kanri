package historyfixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strconv"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

// The read-side fixture persists events and related rows independently.
type Event struct {
	Owner, Updated, Object int64
	Key, Category          string
	Anchor                 json.RawMessage
}
type Movie struct {
	ID, Author int64
	Title      string
	Image      json.RawMessage
}
type Person struct {
	UID  int64
	Name string
}
type Dataset struct {
	Events []Event
	Movies []Movie
	People []Person
}
type Identity struct{}
type subject = struct {
	UUID string
	UID  *int64
}

func Subjects() (subject Identity, err error) { return Identity{}, nil }
func (Identity) ValidSession(ctx context.Context, s subject, key string) (bool, error) {
	return s.UID != nil && (*s.UID == 3 || *s.UID == 4) && key == "ok", ctx.Err()
}
func (Identity) ProfileAccount(context.Context, subject, string) (string, int64, error) {
	return "", 0, errors.New("unrequested")
}

type Reader struct{ file string }

func Load(ctx context.Context, s config.Section) (string, error) {
	p, ok := s.Lookup("HISTORY_SEARCH_FILE")
	if !ok || p == "" {
		return "", errors.New("history file missing")
	}
	return p, ctx.Err()
}
func Open(source string) (reader Reader, err error) { return Reader{source}, nil }
func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
func (r Reader) FilterBrowsingHistory(ctx context.Context, uid int64, title string) ([]Card, error) {
	data, err := os.ReadFile(r.file)
	if err != nil {
		return nil, err
	}
	var d Dataset
	if err = json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	pattern, err := regexp.Compile("(?i)" + title)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(d.Events, func(i, j int) bool { return d.Events[i].Updated > d.Events[j].Updated })
	cards := []Card{}
	for _, e := range d.Events {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if uid != e.Owner || e.Category != "video" {
			continue
		}
		key, err := strconv.ParseInt(e.Key, 10, 32)
		if err != nil {
			return nil, err
		}
		for _, v := range d.Movies {
			if v.ID != key || !pattern.MatchString(v.Title) {
				continue
			}
			for _, p := range d.People {
				if p.UID == v.Author {
					cards = append(cards, Card{RecordID: raw(e.Object), Anchor: e.Anchor, Category: raw(e.Category), ID: raw(key), Image: v.Image, LastUpdated: raw(e.Updated), Title: raw(v.Title), UID: raw(uid), Uploader: raw(p.Name), UploaderID: raw(p.UID), VideoID: raw(v.ID)})
				}
			}
		}
	}
	return cards, nil
}

type Card = struct {
	RecordID    json.RawMessage
	Anchor      json.RawMessage
	Category    json.RawMessage
	Description json.RawMessage
	Duration    json.RawMessage
	ID          json.RawMessage
	Image       json.RawMessage
	LastUpdated json.RawMessage
	Title       json.RawMessage
	UID         json.RawMessage
	UploadDate  json.RawMessage
	Uploader    json.RawMessage
	UploaderID  json.RawMessage
	VideoID     json.RawMessage
	Watched     json.RawMessage
}

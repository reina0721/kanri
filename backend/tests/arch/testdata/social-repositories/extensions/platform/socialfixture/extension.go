// Package socialfixture supplies independent stores for six real HTTP owners.
package socialfixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/reina0721/kanri/backend/extensions/domains/community/feedgroups"
	groups "github.com/reina0721/kanri/backend/extensions/domains/community/feedgroups/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/favorites"
	folders "github.com/reina0721/kanri/backend/extensions/domains/library/favorites/api"
	"github.com/reina0721/kanri/backend/extensions/domains/video/comments"
	comment "github.com/reina0721/kanri/backend/extensions/domains/video/comments/api"
	"github.com/reina0721/kanri/backend/extensions/domains/video/danmaku"
	message "github.com/reina0721/kanri/backend/extensions/domains/video/danmaku/api"
	"github.com/reina0721/kanri/backend/extensions/domains/video/tags"
	tag "github.com/reina0721/kanri/backend/extensions/domains/video/tags/api"
)

var unexpected = errors.New("unexpected replacement store input")

type facts struct {
	Comments map[string]struct {
		Rows  []comment.Comment
		Total int64
	}
	Danmaku   map[string][]message.Message
	Tags      map[string][]tag.TagSnapshot
	Favorites map[int64][]folders.Folder
	Groups    map[string][]groups.Group
}
type CommentStore struct {
	comments.WriteStore
	rows *facts
}

func (s CommentStore) Page(_ context.Context, id, page, size int64, actor, token string) ([]comment.Comment, int64, error) {
	if actor != "" || token != "" {
		return nil, 0, unexpected
	}
	key := fmt.Sprintf("%d/%d/%d", id, page, size)
	row, ok := s.rows.Comments[key]
	if !ok {
		return nil, 0, unexpected
	}
	return row.Rows, row.Total, nil
}

type DanmakuStore struct {
	danmaku.WriteStore
	rows *facts
}

func (s DanmakuStore) Page(_ context.Context, id, uid int64, hint string) ([]message.Message, error) {
	key := fmt.Sprintf("%d/%d/%s", id, uid, hint)
	row, ok := s.rows.Danmaku[key]
	if !ok {
		return nil, unexpected
	}
	return row, nil
}

type VoteStore struct {
	mu   *sync.Mutex
	path string
}

func (s VoteStore) ChangeVideoVote(ctx context.Context, id int64, actor, token string, down, cancel bool) (int64, error) {
	if actor == "" || token != "session" {
		return 0, unexpected
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return 0, err
	}
	var counts map[int64]map[string]int
	if err := json.Unmarshal(raw, &counts); err != nil {
		return 0, err
	}
	votes, ok := counts[id]
	if !ok {
		return 0, unexpected
	}
	polarity := 1
	if down {
		polarity = -1
	}
	if cancel {
		if votes[actor] == polarity {
			delete(votes, actor)
		}
	} else {
		votes[actor] = polarity
	}
	raw, err = json.Marshal(counts)
	if err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "votes-*.json")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return 0, err
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if err = os.Rename(tmp.Name(), s.path); err != nil {
		return 0, err
	}
	var count int64
	for _, vote := range votes {
		if vote == polarity {
			count++
		}
	}
	return count, nil
}

type TagStore struct {
	tags.Repository
	rows *facts
}

func (s TagStore) Search(_ context.Context, p string) ([]tag.TagSnapshot, error) {
	return s.rows.Tags[p], nil
}

type FavoriteStore struct {
	favorites.Repository
	rows *facts
}

func (s FavoriteStore) Folders(_ context.Context, uid int64) ([]folders.Folder, error) {
	return s.rows.Favorites[uid], nil
}

type GroupStore struct {
	feedgroups.Repository
	rows *facts
}

func (s GroupStore) Groups(_ context.Context, uuid string) ([]groups.Group, error) {
	return s.rows.Groups[uuid], nil
}

type Subject = struct {
	UUID string
	UID  *int64
}
type Services struct{}

func (Services) ValidSession(_ context.Context, s Subject, token string) (bool, error) {
	return token == "session" && (s.UUID == "reader" || s.UID != nil && *s.UID == 17), nil
}
func (Services) Protect(_ bool, reject func(http.ResponseWriter), prepare func(http.ResponseWriter, *http.Request, Subject) (func(), bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := r.Cookie("token")
		if err != nil || token.Value != "session" {
			reject(w)
			return
		}
		if action, ok := prepare(w, r, Subject{UUID: "reader"}); ok {
			action()
		}
	}
}
func (Services) PostingAuthor(context.Context, float64) (string, error) { return "", unexpected }
func (Services) ProfileAccount(context.Context, Subject, string) (string, int64, error) {
	return "", 0, unexpected
}
func (Services) BlockRelations(context.Context, string, string, int64) (bool, bool, bool, error) {
	return false, false, false, unexpected
}
func (Services) GroupCover(context.Context, string) (string, string, error) {
	return "", "", unexpected
}

type Providers struct {
	CommentPage   CommentStore
	CommentWriter CommentStore
	DanmakuPage   DanmakuStore
	DanmakuWriter DanmakuStore
	Votes         VoteStore
	Tags          TagStore
	Favorites     FavoriteStore
	Groups        GroupStore
	Accounts      Services
	Guard         Services
	Posting       Services
	Blocking      Services
	CoverIssuer   Services
}

func Register() (ports Providers, err error) {
	dir := os.Getenv("KANRI_SOCIAL_FIXTURE_DIRECTORY")
	raw, err := os.ReadFile(filepath.Join(dir, "facts.json"))
	if err != nil {
		return ports, err
	}
	var data facts
	if err := json.Unmarshal(raw, &data); err != nil {
		return ports, err
	}
	ports.CommentPage.rows = &data
	ports.DanmakuPage.rows = &data
	ports.Tags.rows = &data
	ports.Favorites.rows = &data
	ports.Groups.rows = &data
	ports.Votes = VoteStore{mu: &sync.Mutex{}, path: filepath.Join(dir, "votes.json")}
	return ports, nil
}

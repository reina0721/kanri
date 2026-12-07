package relationshipfixture

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Identity struct{}
type subject = struct {
	UUID string
	UID  *int64
}

func (Identity) ValidSession(ctx context.Context, actor subject, token string) (bool, error) {
	return actor.UUID == "reader" && token == "ok", ctx.Err()
}
func (Identity) ProfileAccount(ctx context.Context, actor subject, _ string) (string, int64, error) {
	if actor.UID != nil {
		switch *actor.UID {
		case 1:
			return "public", 0, ctx.Err()
		case 2:
			return "private", 0, ctx.Err()
		}
	}
	return "", 0, ctx.Err()
}
func (Identity) RelationshipPrivacy(ctx context.Context, actor string) ([]struct{ Key, Visibility string }, error) {
	if actor == "private" {
		return []struct{ Key, Visibility string }{{"privacy.follow", "private"}}, ctx.Err()
	}
	return nil, ctx.Err()
}

type Identities struct{ Accounts, Privacy Identity }

func Subjects() (ports Identities, err error) { return Identities{}, nil }

type PageRow = struct {
	ID       json.RawMessage
	Avatar   json.RawMessage
	Created  json.RawMessage
	UID      json.RawMessage
	Nickname json.RawMessage
	Username json.RawMessage
}
type fact string

func (f fact) Error() string               { return string(f) }
func (f fact) RelationshipFailure() string { return string(f) }

type Reader struct{ file string }

func Load(ctx context.Context, section config.Section) (string, error) {
	name, ok := section.Lookup("RELATIONSHIP_PAGES_FILE")
	if !ok || name == "" {
		return "", errors.New("missing relationship file")
	}
	return name, ctx.Err()
}
func Bind(source string) (pages Reader, err error) { return Reader{source}, nil }
func (r Reader) Target(ctx context.Context, uid int64) (string, error) {
	data, err := r.read(ctx)
	if err != nil {
		return "", err
	}
	for _, actor := range data.Accounts {
		if actor.UID == uid {
			return actor.UUID, nil
		}
	}
	return "", fact("target")
}
func (r Reader) Stats(ctx context.Context, target string) (int64, int64, error) {
	data, err := r.read(ctx)
	var following, fans int64
	for _, edge := range data.Edges {
		if edge.Follower == target {
			following++
		}
		if edge.Following == target {
			fans++
		}
	}
	return following, fans, err
}

type edge struct {
	ID                  json.RawMessage
	Follower, Following string
	Created             int64
}

type facts struct {
	Accounts []struct {
		UID           int64
		UUID          string
		HideFollowing bool
	}
	Edges    []edge
	Profiles []struct {
		UUID                            string
		Avatar, UID, Nickname, Username json.RawMessage
	}
}

func (r Reader) read(ctx context.Context) (facts, error) {
	var data facts
	if err := ctx.Err(); err != nil {
		return data, err
	}
	raw, err := os.ReadFile(r.file)
	if err == nil {
		err = json.Unmarshal(raw, &data)
	}
	return data, err
}
func (r Reader) List(ctx context.Context, target, viewer, token string, fans bool, p, size int64) (int64, []PageRow, error) {
	data, err := r.read(ctx)
	if err != nil {
		return 0, nil, err
	}
	for _, actor := range data.Accounts {
		if actor.UUID == target && !fans && actor.HideFollowing && (viewer != target || token != "ok") {
			return 0, nil, fact("private")
		}
	}
	if p < 1 || size < 1 || p-1 > math.MaxInt64/size {
		return 0, nil, errors.New("invalid page")
	}
	slices.SortStableFunc(data.Edges, func(a, b edge) int {
		switch {
		case a.Created > b.Created:
			return -1
		case a.Created < b.Created:
			return 1
		default:
			return 0
		}
	})
	var count int64
	rows := []PageRow{}
	for _, edge := range data.Edges {
		owner, subject := edge.Follower, edge.Following
		if fans {
			owner, subject = subject, owner
		}
		if owner != target {
			continue
		}
		count++
		created, err := json.Marshal(edge.Created)
		if err != nil {
			return 0, nil, err
		}
		row := PageRow{ID: edge.ID, Created: created}
		before := len(rows)
		for _, profile := range data.Profiles {
			if profile.UUID == subject {
				row.UID, row.Avatar, row.Username, row.Nickname = profile.UID, profile.Avatar, profile.Username, profile.Nickname
				rows = append(rows, row)
			}
		}
		if len(rows) == before {
			rows = append(rows, row)
		}
	}
	n := int64(len(rows))
	first := min(n, (p-1)*size)
	return count, rows[first : first+min(n-first, size)], nil
}

// Package readcapacity supplies a reproducible complete-list and deep-page
// workload for the assembled HTTP benchmark and cross-version release checks.
package readcapacity

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const Actor = "capacity-reader"

func key(collection byte, n int) bson.ObjectID {
	var id bson.ObjectID
	id[0] = collection
	binary.BigEndian.PutUint64(id[4:], uint64(n))
	return id
}

func Seed(t testing.TB, ctx context.Context, db *mongo.Database, token string) {
	t.Helper()
	insert := func(name string, docs []any) {
		t.Helper()
		if _, err := db.Collection(name).InsertMany(ctx, docs); err != nil {
			t.Fatalf("could not seed %s", name)
		}
	}
	insert("user-auths", []any{bson.M{"UUID": Actor, "uid": 7, "token": token}})
	insert("user-infos", []any{bson.M{"UUID": "author", "uid": 8, "username": "author"}})
	insert("blocklists", []any{bson.M{"operatorUUID": Actor, "type": "keyword", "value": "spoiler"}})
	var folders, videos, histories, comments []any
	for i := 1; i <= 1024; i++ {
		uid, owner := 17, "other"
		if i <= 128 {
			uid, owner = 7, Actor
		}
		folders = append(folders, bson.M{"_id": key(1, i), "creator": uid, "favoritesId": i, "favoritesTitle": fmt.Sprintf("folder-%d", i)})
		histories = append(histories, bson.M{"_id": key(2, i), "uid": uid, "UUID": owner, "category": "video", "id": strconv.Itoa(i), "lastUpdateDateTime": i})
		if i <= 128 {
			videos = append(videos, bson.M{"_id": key(3, i), "videoId": i, "title": "capacity", "uploaderId": 8, "uploaderUUID": "author", "pendingReview": false, "uploadDate": i})
		}
		video := 2
		if i <= 256 {
			video = 1
		}
		word := "shown"
		if i%2 == 0 {
			word = "spoiler"
		}
		comments = append(comments, bson.M{"_id": key(4, i), "videoId": video, "commentIndex": i, "commentRoute": fmt.Sprintf("%d.%d", video, i), "uid": 8, "UUID": "author", "text": word})
	}
	insert("favorites", folders)
	insert("videos", videos)
	insert("browsing-histories", histories)
	insert("video-comments", comments)
}

type Scenario struct {
	Name string
	Path string
	Rows int
}

func Scenarios() []Scenario {
	return []Scenario{
		{"favorites-complete", "/favorites", 128},
		{"history-complete", "/history/filter?videoTitle=CAPACITY", 128},
		{"filtered-deep-page", "/video/comment?videoId=1&page=12&pageSize=10", 10},
		{"empty-history", "/history/filter?videoTitle=missing", 0},
		{"empty-comments", "/video/comment?videoId=9999&page=9&pageSize=10", 0},
	}
}

// Check preserves shape, cardinality and the ordering guaranteed by each route.
func (s Scenario) Check(raw []byte) error {
	var body struct {
		Success  bool
		Result   []map[string]any
		Comments []map[string]any `json:"videoCommentList"`
		Count    *int             `json:"videoCommentCount"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || !body.Success {
		return fmt.Errorf("%s: invalid success reply", s.Name)
	}
	rows := body.Result
	switch s.Name {
	case "filtered-deep-page", "empty-comments":
		rows = body.Comments
		if s.Rows == 0 && body.Count != nil || s.Rows != 0 && (body.Count == nil || *body.Count != 128) {
			return fmt.Errorf("%s: unexpected filtered total", s.Name)
		}
	}
	if rows == nil || len(rows) != s.Rows {
		return fmt.Errorf("%s: missing list or incorrect row count", s.Name)
	}
	seen := make(map[int]bool, s.Rows)
	for i, row := range rows {
		switch s.Name {
		case "history-complete":
			if row["id"] != float64(128-i) || row["uploader"] != "author" {
				return fmt.Errorf("history order or projection changed")
			}
		case "filtered-deep-page":
			if row["commentIndex"] != float64(221+2*i) || row["text"] != "shown" {
				return fmt.Errorf("deep page window changed")
			}
		case "favorites-complete":
			n, ok := row["favoritesId"].(float64)
			if !ok || n < 1 || n > 128 || seen[int(n)] || row["creator"] != float64(7) {
				return fmt.Errorf("favorite ownership or membership changed")
			}
			seen[int(n)] = true
		}
	}
	return nil
}


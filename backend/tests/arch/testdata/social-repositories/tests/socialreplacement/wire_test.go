package socialreplacement_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/socialreplacement"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func TestSixRegisteredRoutes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KANRI_SOCIAL_FIXTURE_DIRECTORY", dir)
	const facts = `{"Comments":{"71/2/3":{"Total":8,"Rows":[{"Index":9007199254740993,"Text":"alternate comment","User":null}]}},"Danmaku":{"72/17/hint":[{"Color":null,"Text":"alternate danmaku"}]},"Tags":{"alternate":[{"TagID":74,"TagNameList":[]}]},"Favorites":{"17":[{"Number":75,"Bio":null,"Title":"alternate folder"}]},"Groups":{"reader":[{"Name":"alternate group","Members":[]}]}}`
	if err := os.WriteFile(filepath.Join(dir, "facts.json"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	seed := map[string]int{}
	for i := range 18 {
		seed[strconv.Itoa(i)] = 1
	}
	path := filepath.Join(dir, "votes.json")
	data, err := json.Marshal(map[string]map[string]int{"73": seed})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	config := map[string]string{"SERVER_ENV": "dev", "SERVER_TLS_MODE": "proxy", "SERVER_HOST": "127.0.0.1", "SERVER_PORT": port}
	plan, err := assemble.Build(t.Context(), socialreplacement.Catalog(), func(context.Context, []string) (map[string]string, error) { return config, nil })
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err = app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := app.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	client := http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	const credentials = "uid=17; uuid=reader; token=session; user-data-bootstrap-hint=hint"
	for _, r := range []struct{ owner, method, path, body, cookies, want string }{
		{"comments", "GET", "/video/comment?videoId=71&page=2&pageSize=3", "", "", `{"success":true,"message":"获取视频评论列表成功","videoCommentList":[{"commentIndex":9007199254740993,"text":"alternate comment","userInfo":null}],"videoCommentCount":8}`},
		{"danmaku", "GET", "/video/danmaku?videoId=72", "", "uid=17; user-data-bootstrap-hint=hint", `{"success":true,"message":"获取弹幕列表成功","danmaku":[{"color":null,"text":"alternate danmaku"}]}`},
		{"votes", "POST", "/video/upvote", `{"videoId":73}`, credentials, `{"success":true,"message":"视频点赞成功","videoUpvoteCount":19}`},
		{"tags", "GET", "/video/tag/search?tagName=alternate", "", "", `{"success":true,"message":"搜索视频 TAG 成功","result":[{"tagId":74,"tagNameList":[]}]}`},
		{"favorites", "GET", "/favorites", "", credentials, `{"success":true,"message":"获取收藏夹列表成功","result":[{"favoritesBio":null,"favoritesId":75,"favoritesTitle":"alternate folder"}]}`},
		{"feedgroups", "GET", "/feed/getFeedGroupList", "", credentials, `{"success":true,"message":"获取动态分组成功","result":[{"feedGroupName":"alternate group","uuidList":[]}]}`},
	} {
		t.Run(r.owner, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), r.method, "http://"+addr+r.path, strings.NewReader(r.body))
			if err != nil {
				t.Fatal(err)
			}
			if r.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if r.cookies != "" {
				req.Header.Set("Cookie", r.cookies)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 0 || string(b) != r.want+"\n" {
				t.Fatalf("%s: status %d cookies %v body %s", r.path, resp.StatusCode, resp.Cookies(), b)
			}
		})
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]map[string]int
	if err = json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted["73"]) != 19 || persisted["73"]["reader"] != 1 {
		t.Fatalf("HTTP vote did not update the independent file: %v", persisted)
	}

}

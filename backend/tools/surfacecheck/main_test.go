package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSurfaceCheckDiffAndUpgradeGate(t *testing.T) {
	dir := t.TempDir()
	leafDir := filepath.Join(dir, "extensions", "domains", "video", "votes")
	if err := os.MkdirAll(filepath.Join(leafDir, "internal", "store"), 0755); err != nil {
		t.Fatal(err)
	}

	manifestV1 := `{
  "format": 2,
  "id": "domains.votes",
  "version": "1.0.0",
  "spi": { "major": 1, "minMinor": 0, "maxMinor": 0 },
  "units": [
    {
      "id": "domains.votes.http",
      "register": "Register",
      "config": ["VOTE_RATE_LIMIT"],
      "contributes": [
        { "slot": "transport.http.routes", "major": 1, "ids": ["POST /api/v1/votes"], "to": "in.Routes" },
        { "slot": "database.setup", "major": 1, "ids": ["video-votes"], "to": "in.Setup" }
      ]
    }
  ]
}
`
	if err := os.WriteFile(filepath.Join(leafDir, "extension.json"), []byte(manifestV1), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leafDir, "openapi.yaml"), []byte("paths:\n  /api/v1/votes:\n    post: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	modelV1 := `package store

type voteDoc struct {
	ID      string ` + "`bson:\"_id\"`" + `
	VideoID int64  ` + "`bson:\"video_id\"`" + `
	Score   int    ` + "`bson:\"score\"`" + `
	Ignored string ` + "`bson:\"-\"`" + `
}
`
	modelFile := filepath.Join(leafDir, "internal", "store", "doc.go")
	if err := os.WriteFile(modelFile, []byte(modelV1), 0644); err != nil {
		t.Fatal(err)
	}

	lockPath := filepath.Join(dir, "docs", "specs", "surface-lock.json")
	var stdout, stderr bytes.Buffer

	// 1. Initial record succeeds.
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("initial record failed (%d): %s", code, stderr.String())
	}
	// 2. Check passes on unchanged tree.
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"check", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("check failed (%d): %s", code, stderr.String())
	}

	// 3. Additive BSON field causes SURFACE_DRIFT on check, but record succeeds without upgrade guide.
	modelAdditive := strings.Replace(modelV1, "Score   int    `bson:\"score\"`", "Score   int    `bson:\"score\"`\n\tWeight  int    `bson:\"weight,omitempty\"`", 1)
	if err := os.WriteFile(modelFile, []byte(modelAdditive), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"check", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "SURFACE_DRIFT") {
		t.Fatalf("expected SURFACE_DRIFT on additive field, got code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("additive record should succeed without upgrade guide: %s", stderr.String())
	}

	// 4. Negative control: renaming BSON field "score" -> "points" is BREAKING; record without -upgrade-guide MUST fail!
	modelBreaking := strings.Replace(modelAdditive, "`bson:\"score\"`", "`bson:\"points\"`", 1)
	if err := os.WriteFile(modelFile, []byte(modelBreaking), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "BREAKING_SURFACE_CHANGE") {
		t.Fatalf("expected BREAKING_SURFACE_CHANGE without upgrade guide, got code=%d stderr=%s", code, stderr.String())
	}

	// 5. Supplying a valid bounded upgrade guide unlocks recording the breaking change.
	guidePath := filepath.Join(dir, "docs", "changelog", "upgrades", "v1-vote-points.md")
	if err := os.MkdirAll(filepath.Dir(guidePath), 0755); err != nil {
		t.Fatal(err)
	}
	guideBody := "# Vote BSON Field Migration\n\n## 变更\n\n`voteDoc.score` 重命名为 `points`。\n\n## 迁移\n\n运行离线投影迁移脚本后再切换新二进制。\n\n## 回切与双向兼容\n\n过渡期双写 `score` 与 `points`，确认稳定前保留旧字段以支持进程回切。\n"
	if err := os.WriteFile(guidePath, []byte(guideBody), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath, "-upgrade-guide", guidePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("record with valid upgrade guide failed (%d): %s", code, stderr.String())
	}
}

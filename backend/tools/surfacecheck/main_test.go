package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSurfaceCheckDiffAndUpgradeGate(t *testing.T) {
	dir := t.TempDir()
	leafDir := filepath.Join(dir, "extensions", "domains", "library", "notes")
	if err := os.MkdirAll(filepath.Join(leafDir, "internal", "store"), 0755); err != nil {
		t.Fatal(err)
	}
	driverDir := filepath.Join(dir, "extensions", "integrations", "sampledriver")
	if err := os.MkdirAll(driverDir, 0755); err != nil {
		t.Fatal(err)
	}

	manifestV1 := `{
  "format": 2,
  "id": "domains.notes",
  "version": "1.0.0",
  "spi": { "major": 1, "minMinor": 0, "maxMinor": 0 },
  "units": [
    {
      "id": "domains.notes.http",
      "register": "Register",
      "config": ["NOTES_RATE_LIMIT"],
      "contributes": [
        { "slot": "transport.http.routes", "major": 1, "ids": ["POST /api/v1/notes"], "to": "in.Routes" },
        { "slot": "storage.descriptors", "major": 1, "ids": ["domains.notes"], "to": "in.Descriptors" }
      ]
    }
  ]
}
`
	if err := os.WriteFile(filepath.Join(leafDir, "extension.json"), []byte(manifestV1), 0644); err != nil {
		t.Fatal(err)
	}
	driverManifest := `{
  "format": 2,
  "id": "integrations.sampledriver",
  "version": "1.0.0",
  "spi": { "major": 1, "minMinor": 0, "maxMinor": 0 },
  "units": [
    {
      "id": "integrations.sampledriver.driver",
      "register": "Register",
      "contributes": [
        { "slot": "storage.drivers", "major": 1, "ids": ["datastore:sample"], "to": "in.Drivers" }
      ]
    }
  ]
}
`
	if err := os.WriteFile(filepath.Join(driverDir, "extension.json"), []byte(driverManifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leafDir, "openapi.yaml"), []byte("paths:\n  /api/v1/notes:\n    post: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	modelV1 := `package store

type noteDoc struct {
	ID      string ` + "`ds:\"_id\"`" + `
	SpaceID string ` + "`ds:\"spaceId\"`" + `
	Score   int    ` + "`ds:\"score\"`" + `
	Ignored string ` + "`ds:\"-\"`" + `
}

type legacyJSONDoc struct {
	ID    string ` + "`json:\"_id\"`" + `
	Title string ` + "`json:\"title\"`" + `
}
`
	modelFile := filepath.Join(leafDir, "internal", "store", "doc.go")
	if err := os.WriteFile(modelFile, []byte(modelV1), 0644); err != nil {
		t.Fatal(err)
	}

	lockPath := filepath.Join(dir, "docs", "specs", "surface-lock.json")
	var stdout, stderr bytes.Buffer

	// 1. Initial record succeeds and captures Schema v2 slots + ds/json persistence models.
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("initial record failed (%d): %s", code, stderr.String())
	}
	var recorded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &recorded); err != nil {
		t.Fatalf("decode record summary: %v", err)
	}
	if recorded["schema"] != float64(2) || recorded["storageDescriptors"] != float64(1) || recorded["storageDrivers"] != float64(1) || recorded["persistenceModels"] != float64(2) {
		t.Fatalf("unexpected record summary: %+v", recorded)
	}

	// 2. Check passes on unchanged tree.
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"check", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("check failed (%d): %s", code, stderr.String())
	}

	// 3. Additive ds field causes SURFACE_DRIFT on check, but record succeeds without upgrade guide.
	modelAdditive := strings.Replace(modelV1, "Score   int    `ds:\"score\"`", "Score   int    `ds:\"score\"`\n\tWeight  int    `ds:\"weight,omitempty\"`", 1)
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

	// 4. Negative control: renaming persisted field "score" -> "points" is BREAKING; record without -upgrade-guide MUST fail.
	modelBreaking := strings.Replace(modelAdditive, "`ds:\"score\"`", "`ds:\"points\"`", 1)
	if err := os.WriteFile(modelFile, []byte(modelBreaking), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "BREAKING_SURFACE_CHANGE") {
		t.Fatalf("expected BREAKING_SURFACE_CHANGE without upgrade guide, got code=%d stderr=%s", code, stderr.String())
	}

	// 5. Negative control: removing a storage.descriptors ID is also BREAKING.
	manifestBreaking := strings.Replace(manifestV1, `"ids": ["domains.notes"]`, `"ids": ["domains.notes-v2"]`, 1)
	if err := os.WriteFile(filepath.Join(leafDir, "extension.json"), []byte(manifestBreaking), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"check", "-root", dir, "-lock", lockPath}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "BREAKING_SURFACE_DRIFT") {
		t.Fatalf("expected BREAKING_SURFACE_DRIFT on descriptor rename, got code=%d stderr=%s", code, stderr.String())
	}

	// 6. Supplying a valid bounded upgrade guide unlocks recording the breaking change.
	guidePath := filepath.Join(dir, "docs", "changelog", "upgrades", "v2-note-points.md")
	if err := os.MkdirAll(filepath.Dir(guidePath), 0755); err != nil {
		t.Fatal(err)
	}
	guideBody := "# Note Persisted Field Migration\n\n## 变更\n\n`noteDoc.score` 重命名为 `points`，存储描述符切换为 `domains.notes-v2`。\n\n## 迁移\n\n运行离线投影迁移脚本并更新 `topology.json` 绑定后再切换新二进制。\n\n## 回切与双向兼容\n\n过渡期双写 `score` 与 `points`，确认稳定前保留旧字段以支持进程回切。\n"
	if err := os.WriteFile(guidePath, []byte(guideBody), 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runSurfaceCLI([]string{"record", "-root", dir, "-lock", lockPath, "-upgrade-guide", guidePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("record with valid upgrade guide failed (%d): %s", code, stderr.String())
	}
}

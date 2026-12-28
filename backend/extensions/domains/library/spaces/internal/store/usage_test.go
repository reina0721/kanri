package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type quotaConfig string

func (c quotaConfig) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	return []byte(c), 1, namespace == "storage.quotas", nil
}

func TestSpaceQuotaPolicy(t *testing.T) {
	for _, test := range []struct {
		config quotaConfig
		want   spaceQuotaPolicy
	}{
		{`{"globalQuotaBytes":1300,"globalWarningPercent":65,"defaultSpaceQuotaBytes":250}`, spaceQuotaPolicy{globalLimit: 1300, globalWarning: 65, defaultSpaceLimit: 250}},
		{`{"globalQuotaBytes":-1,"globalWarningPercent":120,"defaultSpaceQuotaBytes":-5}`, spaceQuotaPolicy{globalWarning: 80}},
		{`{"globalQuotaBytes":"invalid"}`, spaceQuotaPolicy{globalWarning: 80}},
	} {
		if got := loadSpaceQuotaPolicy(t.Context(), test.config); got != test.want {
			t.Errorf("policy for %s = %+v, want %+v", test.config, got, test.want)
		}
	}
}

func TestGetSpaceAndUsageNodeCounts(t *testing.T) {
	st, _, blobs, _, _, _, clk := newWave3Fixture(t)
	ctx := t.Context()
	now := clk.Now().UnixMilli()
	admin := testActor("admin", true)

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:  "overview-counts",
		Name:  "Overview Counts",
		Actor: admin,
		Now:   now,
	})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}

	// Empty space reports 0 files and 0 folders.
	gotSpace, err := st.GetSpace(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get empty space: %v", err)
	}
	if gotSpace.FileCount != 0 || gotSpace.FolderCount != 0 {
		t.Fatalf("empty GetSpace counts = (%d, %d), want (0, 0)", gotSpace.FileCount, gotSpace.FolderCount)
	}
	gotUsage, err := st.GetSpaceUsage(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get empty space usage: %v", err)
	}
	if gotUsage.FileCount != 0 || gotUsage.FolderCount != 0 {
		t.Fatalf("empty GetSpaceUsage counts = (%d, %d), want (0, 0)", gotUsage.FileCount, gotUsage.FolderCount)
	}

	// Create 2 folders and 3 files (nested).
	docsDir, err := st.CreateFolder(ctx, api.CreateFolderInput{
		SpaceID: sp.SpaceID,
		Name:    "Docs",
		Actor:   admin,
		Now:     now + 1,
	})
	if err != nil {
		t.Fatalf("create root folder: %v", err)
	}
	subDir, err := st.CreateFolder(ctx, api.CreateFolderInput{
		SpaceID:  sp.SpaceID,
		ParentID: docsDir.NodeID,
		Name:     "Specs",
		Actor:    admin,
		Now:      now + 2,
	})
	if err != nil {
		t.Fatalf("create nested folder: %v", err)
	}

	b1, err := blobs.PutBytes(ctx, []byte("# Welcome"), "text/markdown", "admin", now+3)
	if err != nil {
		t.Fatalf("put blob 1: %v", err)
	}
	b2, err := blobs.PutBytes(ctx, []byte("Architecture notes"), "text/markdown", "admin", now+4)
	if err != nil {
		t.Fatalf("put blob 2: %v", err)
	}
	b3, err := blobs.PutBytes(ctx, []byte("Spec content body"), "text/markdown", "admin", now+5)
	if err != nil {
		t.Fatalf("put blob 3: %v", err)
	}

	if _, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  sp.SpaceID,
		Name:     "README.md",
		BlobHash: b1.SHA256,
		MIMEType: "text/markdown",
		Actor:    admin,
		Now:      now + 3,
	}); err != nil {
		t.Fatalf("create root file: %v", err)
	}
	if _, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  sp.SpaceID,
		ParentID: docsDir.NodeID,
		Name:     "Notes.md",
		BlobHash: b2.SHA256,
		MIMEType: "text/markdown",
		Actor:    admin,
		Now:      now + 4,
	}); err != nil {
		t.Fatalf("create docs file: %v", err)
	}
	specFile, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:  sp.SpaceID,
		ParentID: subDir.NodeID,
		Name:     "Spec.md",
		BlobHash: b3.SHA256,
		MIMEType: "text/markdown",
		Actor:    admin,
		Now:      now + 5,
	})
	if err != nil {
		t.Fatalf("create nested file: %v", err)
	}

	// Verify ListSpaces, GetSpace, and GetSpaceUsage all report 3 files and 2 folders.
	listed, _, err := st.ListSpaces(ctx, admin, false, 1, 20)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list spaces failed: len=%d err=%v", len(listed), err)
	}
	gotSpace, err = st.GetSpace(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get populated space: %v", err)
	}
	gotUsage, err = st.GetSpaceUsage(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get populated space usage: %v", err)
	}

	wantLogical := int64(len("# Welcome") + len("Architecture notes") + len("Spec content body"))
	if listed[0].FileCount != 3 || listed[0].FolderCount != 2 {
		t.Fatalf("ListSpaces counts = (%d, %d), want (3, 2)", listed[0].FileCount, listed[0].FolderCount)
	}
	if gotSpace.FileCount != 3 || gotSpace.FolderCount != 2 {
		t.Fatalf("GetSpace counts = (%d, %d), want (3, 2)", gotSpace.FileCount, gotSpace.FolderCount)
	}
	if gotUsage.FileCount != 3 || gotUsage.FolderCount != 2 {
		t.Fatalf("GetSpaceUsage counts = (%d, %d), want (3, 2)", gotUsage.FileCount, gotUsage.FolderCount)
	}
	if gotUsage.LogicalUsedBytes != wantLogical {
		t.Fatalf("GetSpaceUsage LogicalUsedBytes = %d, want %d", gotUsage.LogicalUsedBytes, wantLogical)
	}

	// Soft-deleting a file reduces active FileCount in both GetSpace and GetSpaceUsage.
	if err := st.DeleteNode(ctx, sp.SpaceID, specFile.NodeID, admin, now+6); err != nil {
		t.Fatalf("delete file: %v", err)
	}
	gotSpace, err = st.GetSpace(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get space after delete: %v", err)
	}
	gotUsage, err = st.GetSpaceUsage(ctx, sp.SpaceID, admin)
	if err != nil {
		t.Fatalf("get space usage after delete: %v", err)
	}
	if gotSpace.FileCount != 2 || gotSpace.FolderCount != 2 {
		t.Fatalf("GetSpace counts after delete = (%d, %d), want (2, 2)", gotSpace.FileCount, gotSpace.FolderCount)
	}
	if gotUsage.FileCount != 2 || gotUsage.FolderCount != 2 {
		t.Fatalf("GetSpaceUsage counts after delete = (%d, %d), want (2, 2)", gotUsage.FileCount, gotUsage.FolderCount)
	}
	if gotUsage.TrashUsedBytes != int64(len("Spec content body")) {
		t.Fatalf("GetSpaceUsage TrashUsedBytes = %d, want %d", gotUsage.TrashUsedBytes, len("Spec content body"))
	}
}

package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/reina0721/kanri/desktop-win/internal/ignore"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"github.com/reina0721/kanri/desktop-win/internal/winpath"
)

// LocalEntry represents a live file or folder scanned from disk.
type LocalEntry struct {
	RelPath      string
	AbsPath      string
	Kind         string // "file" | "folder"
	SizeBytes    int64
	MtimeNs      int64
	BlobHash     string
	MIMEType     string
	VolumeSerial uint32
	FileIndexHi  uint32
	FileIndexLo  uint32
	HasIdentity  bool
}

// DiffResult summarizes all local changes relative to the SQLite synced_nodes baseline.
type DiffResult struct {
	Ops           []api.PushOp    `json:"ops"`
	InvalidPaths  []winpath.Issue `json:"invalidPaths"`
	LocalEntries  map[string]LocalEntry `json:"-"`
	AddedCount    int             `json:"addedCount"`
	ModifiedCount int             `json:"modifiedCount"`
	MovedCount    int             `json:"movedCount"`
	DeletedCount  int             `json:"deletedCount"`
}

// HashFile computes a streaming SHA-256 hex digest without buffering the whole file in memory.
func HashFile(ctx context.Context, osPath string) (string, int64, error) {
	f, err := os.Open(winpath.LongPath(osPath))
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, 256*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		n, rErr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			total += int64(n)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return "", 0, rErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), total, nil
}

// ScanAndDiff walks rootDir, skips unchanged files via fast (size + mtime) check,
// validates Windows/Kanri paths, and detects moves/renames via NTFS FileIndex + SHA-256 blobHash.
func ScanAndDiff(ctx context.Context, rootDir string, baseline []state.SyncedNode, matcher *ignore.Matcher) (DiffResult, error) {
	baseByPath := make(map[string]state.SyncedNode, len(baseline))
	for _, b := range baseline {
		baseByPath[winpath.NormalizeRelPath(b.RelPath)] = b
	}

	localEntries := make(map[string]LocalEntry)
	invalidPaths := make([]winpath.Issue, 0)

	cleanRoot := filepath.Clean(rootDir)
	err := filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return nil
		}
		if fullPath == cleanRoot {
			return nil
		}
		relRaw, err := filepath.Rel(cleanRoot, fullPath)
		if err != nil {
			return nil
		}
		normRel := winpath.NormalizeRelPath(relRaw)
		if normRel == "" {
			return nil
		}
		isDir := d.IsDir()
		if matcher != nil && matcher.Match(normRel, isDir) {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		if issue := winpath.ValidateRelPath(normRel); issue != nil {
			invalidPaths = append(invalidPaths, *issue)
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}
		// Skip symlinks / reparse junctions to prevent escaping workspace root.
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}

		id := winint.GetFileIdentity(winpath.LongPath(fullPath))
		entry := LocalEntry{
			RelPath:      normRel,
			AbsPath:      fullPath,
			Kind:         "file",
			SizeBytes:    info.Size(),
			MtimeNs:      info.ModTime().UnixNano(),
			VolumeSerial: id.VolumeSerial,
			FileIndexHi:  id.FileIndexHi,
			FileIndexLo:  id.FileIndexLo,
			HasIdentity:  id.Valid,
		}
		if isDir {
			entry.Kind = "folder"
			entry.SizeBytes = 0
		} else {
			entry.MIMEType = detectMIME(normRel)
			// Fast skip: if same path exists in baseline with exact same size and mtime, trust baseline hash!
			if prev, exists := baseByPath[normRel]; exists &&
				prev.Kind == "file" &&
				prev.SizeBytes == entry.SizeBytes &&
				prev.LocalMtimeNs == entry.MtimeNs &&
				prev.BlobHash != "" {
				entry.BlobHash = prev.BlobHash
			} else {
				hash, sz, hErr := HashFile(ctx, fullPath)
				if hErr != nil {
					// File may be momentarily locked (e.g., Office saving); skip this cycle cleanly.
					return nil
				}
				entry.BlobHash = hash
				entry.SizeBytes = sz
			}
		}
		localEntries[normRel] = entry
		return nil
	})
	if err != nil {
		return DiffResult{}, err
	}

	// Partition into missing baseline paths (candidates for move source or delete)
	// and new local paths (candidates for move destination or create).
	missingBase := make([]state.SyncedNode, 0)
	for _, b := range baseline {
		norm := winpath.NormalizeRelPath(b.RelPath)
		if _, stillThere := localEntries[norm]; !stillThere {
			missingBase = append(missingBase, b)
		}
	}
	newLocals := make([]LocalEntry, 0)
	for _, l := range localEntries {
		if _, existed := baseByPath[l.RelPath]; !existed {
			newLocals = append(newLocals, l)
		}
	}

	sort.Slice(missingBase, func(i, j int) bool { return missingBase[i].RelPath < missingBase[j].RelPath })
	sort.Slice(newLocals, func(i, j int) bool { return newLocals[i].RelPath < newLocals[j].RelPath })

	// 1. Detect Moves / Renames:
	// Priority A: Exact NTFS FileIndex match (handles rename + content edit simultaneously, and folder renames!).
	// Priority B: Identical file SHA-256 blobHash match (handles non-NTFS volumes or copy-replace renames).
	type idKey struct {
		vol, hi, lo uint32
		kind        string
	}
	missingByID := make(map[idKey][]int)
	missingByHash := make(map[string][]int)
	for idx, b := range missingBase {
		if b.VolumeSerial != 0 || b.FileIndexHi != 0 || b.FileIndexLo != 0 {
			k := idKey{vol: b.VolumeSerial, hi: b.FileIndexHi, lo: b.FileIndexLo, kind: b.Kind}
			missingByID[k] = append(missingByID[k], idx)
		}
		if b.Kind == "file" && b.BlobHash != "" {
			missingByHash[b.BlobHash] = append(missingByHash[b.BlobHash], idx)
		}
	}

	matchedBase := make(map[int]bool)
	matchedLocal := make(map[int]bool)
	moveOps := make([]api.PushOp, 0)
	postMoveUpdateOps := make([]api.PushOp, 0)
	movedFolderPrefixes := make(map[string]string) // oldFolderPrefix -> newFolderPrefix

	// Pass 1A: Folder moves by NTFS FileIndex (shallowest first so child moves collapse cleanly)
	for li, l := range newLocals {
		if l.Kind != "folder" || !l.HasIdentity {
			continue
		}
		k := idKey{vol: l.VolumeSerial, hi: l.FileIndexHi, lo: l.FileIndexLo, kind: "folder"}
		cands := missingByID[k]
		for _, bi := range cands {
			if matchedBase[bi] {
				continue
			}
			b := missingBase[bi]
			matchedBase[bi] = true
			matchedLocal[li] = true
			movedFolderPrefixes[b.RelPath+"/"] = l.RelPath + "/"
			moveOps = append(moveOps, api.PushOp{
				Op:            "move",
				OldPath:       b.RelPath,
				Path:          l.RelPath,
				NodeID:        b.NodeID,
				BaseVersionNo: b.VersionNo,
			})
			break
		}
	}

	// Suppress redundant child moves/creates/deletes that were carried automatically by a moved ancestor folder!
	for li, l := range newLocals {
		if matchedLocal[li] {
			continue
		}
		for oldPref, newPref := range movedFolderPrefixes {
			if strings.HasPrefix(l.RelPath, newPref) {
				oldChildPath := oldPref + strings.TrimPrefix(l.RelPath, newPref)
				if prev, ok := baseByPath[oldChildPath]; ok && prev.Kind == l.Kind {
					// Mark corresponding missingBase entry as accounted for by the parent folder move.
					for bi, mb := range missingBase {
						if !matchedBase[bi] && winpath.NormalizeRelPath(mb.RelPath) == oldChildPath {
							matchedBase[bi] = true
							matchedLocal[li] = true
							if l.Kind == "file" && l.BlobHash != prev.BlobHash {
								postMoveUpdateOps = append(postMoveUpdateOps, api.PushOp{
									Op:            "update_file",
									Path:          l.RelPath,
									NodeID:        prev.NodeID,
									BaseVersionNo: prev.VersionNo,
									BlobHash:      l.BlobHash,
									SizeBytes:     l.SizeBytes,
									MIMEType:      l.MIMEType,
								})
							}
							break
						}
					}
				}
			}
		}
	}

	// Pass 1B: File moves by NTFS FileIndex (even if content also changed!)
	for li, l := range newLocals {
		if matchedLocal[li] || l.Kind != "file" || !l.HasIdentity {
			continue
		}
		k := idKey{vol: l.VolumeSerial, hi: l.FileIndexHi, lo: l.FileIndexLo, kind: "file"}
		for _, bi := range missingByID[k] {
			if matchedBase[bi] {
				continue
			}
			b := missingBase[bi]
			matchedBase[bi] = true
			matchedLocal[li] = true
			moveOps = append(moveOps, api.PushOp{
				Op:            "move",
				OldPath:       b.RelPath,
				Path:          l.RelPath,
				NodeID:        b.NodeID,
				BaseVersionNo: b.VersionNo,
			})
			if l.BlobHash != b.BlobHash {
				postMoveUpdateOps = append(postMoveUpdateOps, api.PushOp{
					Op:            "update_file",
					Path:          l.RelPath,
					NodeID:        b.NodeID,
					BaseVersionNo: b.VersionNo,
					BlobHash:      l.BlobHash,
					SizeBytes:     l.SizeBytes,
					MIMEType:      l.MIMEType,
				})
			}
			break
		}
	}

	// Pass 1C: File moves by identical SHA-256 blobHash
	for li, l := range newLocals {
		if matchedLocal[li] || l.Kind != "file" || l.BlobHash == "" {
			continue
		}
		for _, bi := range missingByHash[l.BlobHash] {
			if matchedBase[bi] {
				continue
			}
			b := missingBase[bi]
			matchedBase[bi] = true
			matchedLocal[li] = true
			moveOps = append(moveOps, api.PushOp{
				Op:            "move",
				OldPath:       b.RelPath,
				Path:          l.RelPath,
				NodeID:        b.NodeID,
				BaseVersionNo: b.VersionNo,
			})
			break
		}
	}

	// Build final ordered PushOp slice:
	// 1. Create new folders (shallowest first)
	// 2. Moves
	// 3. Create new files
	// 4. Update modified files
	// 5. Delete removed files/folders (deepest first so children delete cleanly before parent folders)
	res := DiffResult{
		Ops:          make([]api.PushOp, 0),
		InvalidPaths: invalidPaths,
		LocalEntries: localEntries,
	}

	// New folders first
	for li, l := range newLocals {
		if matchedLocal[li] || l.Kind != "folder" {
			continue
		}
		res.Ops = append(res.Ops, api.PushOp{
			Op:   "create_folder",
			Path: l.RelPath,
		})
		res.AddedCount++
	}

	// Moves
	res.Ops = append(res.Ops, moveOps...)
	res.MovedCount += len(moveOps)

	// New files
	for li, l := range newLocals {
		if matchedLocal[li] || l.Kind != "file" {
			continue
		}
		res.Ops = append(res.Ops, api.PushOp{
			Op:        "create_file",
			Path:      l.RelPath,
			BlobHash:  l.BlobHash,
			SizeBytes: l.SizeBytes,
			MIMEType:  l.MIMEType,
		})
		res.AddedCount++
	}

	// Updated files (same path, different content hash)
	existingPaths := make([]string, 0, len(localEntries))
	for p := range localEntries {
		existingPaths = append(existingPaths, p)
	}
	sort.Strings(existingPaths)
	for _, p := range existingPaths {
		l := localEntries[p]
		b, existed := baseByPath[p]
		if !existed {
			continue
		}
		if l.Kind == "file" && b.Kind == "file" && l.BlobHash != b.BlobHash {
			res.Ops = append(res.Ops, api.PushOp{
				Op:            "update_file",
				Path:          l.RelPath,
				NodeID:        b.NodeID,
				BaseVersionNo: b.VersionNo,
				BlobHash:      l.BlobHash,
				SizeBytes:     l.SizeBytes,
				MIMEType:      l.MIMEType,
			})
			res.ModifiedCount++
		}
	}
	res.Ops = append(res.Ops, postMoveUpdateOps...)
	res.ModifiedCount += len(postMoveUpdateOps)

	// Deletes (deepest first)
	deletes := make([]state.SyncedNode, 0)
	for bi, b := range missingBase {
		if matchedBase[bi] {
			continue
		}
		deletes = append(deletes, b)
	}
	sort.Slice(deletes, func(i, j int) bool {
		di := strings.Count(deletes[i].RelPath, "/")
		dj := strings.Count(deletes[j].RelPath, "/")
		if di != dj {
			return di > dj
		}
		return deletes[i].RelPath > deletes[j].RelPath
	})
	for _, b := range deletes {
		res.Ops = append(res.Ops, api.PushOp{
			Op:            "delete",
			Path:          b.RelPath,
			NodeID:        b.NodeID,
			BaseVersionNo: b.VersionNo,
		})
		res.DeletedCount++
	}

	return res, nil
}

func detectMIME(relPath string) string {
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ".md", ".markdown":
		return "text/markdown"
	case ".txt":
		return "text/plain"
	case ".json":
		return "application/json"
	case ".yaml", ".yml":
		return "text/yaml"
	case ".pdf":
		return "application/pdf"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	}
	if m := mime.TypeByExtension(ext); m != "" {
		if semi := strings.IndexByte(m, ';'); semi >= 0 {
			m = strings.TrimSpace(m[:semi])
		}
		return m
	}
	return "application/octet-stream"
}

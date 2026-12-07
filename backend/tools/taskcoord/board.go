package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

// TaskMode classifies the intent of a task on the shared coordination board.
type TaskMode string

const (
	ModeRefactor  TaskMode = "refactor"
	ModeExtension TaskMode = "extension"
	ModeSurvey    TaskMode = "survey"
)

const (
	StatusPending    = "pending"
	StatusInProgress = "in_progress"
	StatusCheckpoint = "checkpoint"
	StatusBlocked    = "blocked"
	StatusCompleted  = "completed"
)

var validTaskID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// CoordError carries a stable machine-readable code alongside its message.
type CoordError struct {
	Code    string
	Message string
}

func (e *CoordError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func codedf(code, format string, args ...any) error {
	return &CoordError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// TaskRecord is one versioned task snapshot stored in $GIT_COMMON_DIR/agent-tasks/board.json.
type TaskRecord struct {
	ID            string   `json:"id"`
	Revision      int      `json:"revision"`
	Mode          TaskMode `json:"mode"`
	Status        string   `json:"status"`
	Branch        string   `json:"branch,omitempty"`
	BaseRef       string   `json:"baseRef,omitempty"`
	DependsOn     []string `json:"dependsOn,omitempty"`
	WorktreePath  string   `json:"worktreePath,omitempty"`
	WriteScopes   []string `json:"writeScopes,omitempty"`
	FrozenScopes  []string `json:"frozenScopes,omitempty"`
	SeamTargets   []string `json:"seamTargets,omitempty"`
	UpdatedAtUnix int64    `json:"updatedAtUnix"`
}

// BoardFile is the durable JSON document stored under the shared Git directory.
type BoardFile struct {
	Schema int          `json:"schema"`
	Tasks  []TaskRecord `json:"tasks"`
}

type lockMetadata struct {
	PID       int    `json:"pid"`
	Token     string `json:"token"`
	CreatedAt int64  `json:"createdAtUnix"`
}

// NormalizeScopePath validates and normalizes a repository-relative path prefix.
func NormalizeScopePath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", codedf("TASK_INVALID_SCOPE", "empty scope path")
	}
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.HasPrefix(s, "/") || (len(s) >= 2 && s[1] == ':') {
		return "", codedf("TASK_INVALID_SCOPE", "scope %q must be repository-relative, not absolute", raw)
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == ".." {
			return "", codedf("TASK_INVALID_SCOPE", "scope %q cannot contain '..' segments", raw)
		}
	}
	clean := path.Clean(strings.TrimPrefix(s, "./"))
	if clean == "." || clean == "" || strings.HasPrefix(clean, "../") {
		return "", codedf("TASK_INVALID_SCOPE", "scope %q resolves outside repository root", raw)
	}
	return clean, nil
}

// NormalizeScopes validates, deduplicates, and sorts a slice of scope paths.
func NormalizeScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, item := range raw {
		if strings.TrimSpace(item) == "" {
			continue
		}
		norm, err := NormalizeScopePath(item)
		if err != nil {
			return nil, err
		}
		seen[norm] = true
	}
	if len(seen) == 0 {
		return nil, nil
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func validateMode(m TaskMode) error {
	switch m {
	case ModeRefactor, ModeExtension, ModeSurvey:
		return nil
	default:
		return codedf("TASK_INVALID_ARGUMENT", "invalid mode %q (want refactor, extension, or survey)", m)
	}
}

func validateStatus(s string) error {
	switch s {
	case StatusPending, StatusInProgress, StatusCheckpoint, StatusBlocked, StatusCompleted:
		return nil
	default:
		return codedf("TASK_INVALID_ARGUMENT", "invalid status %q", s)
	}
}

// BoardStore manages atomic, lock-serialized CAS mutations to board.json.
type BoardStore struct {
	dir string
}

func NewBoardStore(gitCommonDir string) *BoardStore {
	return &BoardStore{dir: filepath.Join(gitCommonDir, "agent-tasks")}
}

func (s *BoardStore) boardPath() string { return filepath.Join(s.dir, "board.json") }
func (s *BoardStore) lockPath() string  { return filepath.Join(s.dir, "board.lock") }

func isWindowsContention(err error) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	var errno syscall.Errno
	return errors.As(err, &errno) && (errno == 5 || errno == 32 || errno == 33)
}

func (s *BoardStore) acquireLock(timeout time.Duration) (func() error, error) {
	if err := os.MkdirAll(s.dir, 0755); err != nil {
		return nil, err
	}
	var rawToken [8]byte
	if _, err := rand.Read(rawToken[:]); err != nil {
		return nil, err
	}
	meta := lockMetadata{
		PID:       os.Getpid(),
		Token:     hex.EncodeToString(rawToken[:]),
		CreatedAt: time.Now().Unix(),
	}
	payload, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}

	lockFile := s.lockPath()
	deadline := time.Now().Add(timeout)
	for {
		f, openErr := os.OpenFile(lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if openErr == nil {
			_, writeErr := f.Write(payload)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(lockFile) // Cleanup incomplete lock file we just created.
				return nil, errors.Join(writeErr, closeErr)
			}
			return func() error {
				cur, readErr := os.ReadFile(lockFile)
				if readErr != nil {
					return codedf("TASK_LOCK_CORRUPT", "cannot verify board lock before release: %v", readErr)
				}
				if !bytes.Equal(cur, payload) {
					return codedf("TASK_LOCK_STOLEN", "board lock ownership changed before release")
				}
				return removeWithWindowsRetry(lockFile)
			}, nil
		}
		if (!os.IsExist(openErr) && !isWindowsContention(openErr)) || time.Now().After(deadline) {
			return nil, codedf("TASK_LOCK_BUSY", "timed out acquiring %s (inspect stale lock manually if owner crashed): %v", lockFile, openErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func removeWithWindowsRetry(target string) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := os.Remove(target)
		if err == nil || os.IsNotExist(err) || !isWindowsContention(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func removeAllWithWindowsRetry(target string) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := os.RemoveAll(target)
		if err == nil || os.IsNotExist(err) || !isWindowsContention(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// Load reads a consistent snapshot of the board.
func (s *BoardStore) Load() (BoardFile, error) {
	data, err := os.ReadFile(s.boardPath())
	if os.IsNotExist(err) {
		return BoardFile{Schema: 1}, nil
	}
	if err != nil {
		return BoardFile{}, err
	}
	var bf BoardFile
	if err := json.Unmarshal(data, &bf); err != nil {
		return BoardFile{}, codedf("TASK_BOARD_CORRUPT", "decode %s: %v", s.boardPath(), err)
	}
	if bf.Schema == 0 {
		bf.Schema = 1
	}
	return bf, nil
}

// Mutate applies fn under the exclusive board lock and atomically publishes the updated JSON.
func (s *BoardStore) Mutate(fn func(*BoardFile) error) (BoardFile, error) {
	unlock, err := s.acquireLock(5 * time.Second)
	if err != nil {
		return BoardFile{}, err
	}
	defer func() {
		_ = unlock() // Reported via return path when relevant; best-effort on early error.
	}()

	bf, err := s.Load()
	if err != nil {
		return BoardFile{}, err
	}
	if err := fn(&bf); err != nil {
		return BoardFile{}, err
	}
	slices.SortFunc(bf.Tasks, func(a, b TaskRecord) int {
		return strings.Compare(a.ID, b.ID)
	})

	encoded, err := json.MarshalIndent(bf, "", "  ")
	if err != nil {
		return BoardFile{}, err
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(s.dir, ".board-*")
	if err != nil {
		return BoardFile{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName) // Safe no-op after successful rename; cleans up temp file on failure.
	}()
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close() // Prefer reporting the primary write error.
		return BoardFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return BoardFile{}, err
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		err = os.Rename(tmpName, s.boardPath())
		if err == nil || !isWindowsContention(err) || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err != nil {
		return BoardFile{}, err
	}
	return bf, nil
}

// UpsertTask creates a new task (when expectedRev == 0) or updates an existing task with CAS.
func (s *BoardStore) UpsertTask(rec TaskRecord, expectedRev int) (TaskRecord, error) {
	if !validTaskID.MatchString(rec.ID) {
		return TaskRecord{}, codedf("TASK_INVALID_ARGUMENT", "task id %q must be kebab-case", rec.ID)
	}
	if err := validateMode(rec.Mode); err != nil {
		return TaskRecord{}, err
	}
	if rec.Status == "" {
		rec.Status = StatusInProgress
	}
	if err := validateStatus(rec.Status); err != nil {
		return TaskRecord{}, err
	}
	var err error
	if rec.WriteScopes, err = NormalizeScopes(rec.WriteScopes); err != nil {
		return TaskRecord{}, err
	}
	if rec.FrozenScopes, err = NormalizeScopes(rec.FrozenScopes); err != nil {
		return TaskRecord{}, err
	}
	rec.DependsOn = compactSortedStrings(rec.DependsOn)
	rec.SeamTargets = compactSortedStrings(rec.SeamTargets)

	var out TaskRecord
	_, err = s.Mutate(func(bf *BoardFile) error {
		byID := map[string]TaskRecord{}
		idx := -1
		for i, t := range bf.Tasks {
			byID[t.ID] = t
			if t.ID == rec.ID {
				idx = i
			}
		}
		for _, dep := range rec.DependsOn {
			if dep == rec.ID {
				return codedf("TASK_CYCLE", "task %q cannot depend on itself", rec.ID)
			}
			depRec, exists := byID[dep]
			if !exists {
				return codedf("TASK_DEPENDENCY_MISSING", "dependency task %q is not registered on board", dep)
			}
			if hasDependencyPath(byID, dep, rec.ID) {
				return codedf("TASK_CYCLE", "adding dependency %s -> %s introduces a cycle", rec.ID, dep)
			}
			if (rec.Status == StatusInProgress || rec.Status == StatusCheckpoint) &&
				(depRec.Status == StatusPending || depRec.Status == StatusBlocked) {
				return codedf("TASK_BLOCKED", "cannot activate %q while dependency %q has status %q", rec.ID, dep, depRec.Status)
			}
		}

		now := time.Now().Unix()
		if idx == -1 {
			if expectedRev != 0 {
				return codedf("TASK_NOT_FOUND", "task %q does not exist (expected revision %d)", rec.ID, expectedRev)
			}
			rec.Revision = 1
			rec.UpdatedAtUnix = now
			bf.Tasks = append(bf.Tasks, rec)
			out = rec
			return nil
		}

		cur := bf.Tasks[idx]
		if expectedRev != cur.Revision {
			return codedf("TASK_STALE_REVISION", "task %q is at revision %d, expected %d", rec.ID, cur.Revision, expectedRev)
		}
		rec.Revision = cur.Revision + 1
		rec.UpdatedAtUnix = now
		bf.Tasks[idx] = rec
		out = rec
		return nil
	})
	return out, err
}

func hasDependencyPath(byID map[string]TaskRecord, start, target string) bool {
	visited := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == target {
			return true
		}
		for _, next := range byID[cur].DependsOn {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
}

func compactSortedStrings(items []string) []string {
	seen := map[string]bool{}
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			seen[trimmed] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

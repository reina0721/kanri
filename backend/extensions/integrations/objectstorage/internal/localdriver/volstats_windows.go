//go:build windows

package localdriver

import (
	"context"
	"path/filepath"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"golang.org/x/sys/windows"
)

// VolumeStats queries host disk capacity for the local storage root directory via GetDiskFreeSpaceEx.
func (s *Store) VolumeStats(ctx context.Context) (objectstore.VolumeStats, error) {
	if err := ctx.Err(); err != nil {
		return objectstore.VolumeStats{}, err
	}
	s.mu.RLock()
	dir := s.rootDir
	s.mu.RUnlock()
	if dir == "" {
		return objectstore.VolumeStats{}, objectstore.ErrUnavailable
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	ptr, err := windows.UTF16PtrFromString(absDir)
	if err != nil {
		return objectstore.VolumeStats{}, err
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &avail, &total, &free); err != nil {
		return objectstore.VolumeStats{}, err
	}
	used := uint64(0)
	if total >= free {
		used = total - free
	}
	return objectstore.VolumeStats{
		TotalBytes:     int64(total),
		FreeBytes:      int64(free),
		AvailableBytes: int64(avail),
		UsedBytes:      int64(used),
		Filesystem:     "local",
		Supported:      true,
	}, nil
}

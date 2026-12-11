//go:build !windows

package localdriver

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"golang.org/x/sys/unix"
)

// VolumeStats queries host filesystem capacity for the local storage root directory via Statfs.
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
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return objectstore.VolumeStats{}, err
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bfree * bsize
	avail := st.Bavail * bsize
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

//go:build unix

package store

import (
	"os"
	"syscall"
)

// Unix permission bits also bound the effective POSIX ACL mask.
func privateFile(_ string, info os.FileInfo) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && (owner.Uid == 0 || owner.Uid == uint32(os.Geteuid())) && info.Mode().Perm()&0077 == 0
}

// Persist the directory entry for a newly created journal before it can acknowledge facts.
func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

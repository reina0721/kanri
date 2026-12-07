//go:build !unix && !windows

package store

import "os"

// Enable persistence only on platforms with an implemented access check.
func privateFile(string, os.FileInfo) bool { return false }
func syncDirectory(string) error           { return errJournal }

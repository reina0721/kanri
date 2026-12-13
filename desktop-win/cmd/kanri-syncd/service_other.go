//go:build !windows

package main

func runWindowsService(dataDir, pipePath string) error {
	return runForeground(dataDir, pipePath)
}

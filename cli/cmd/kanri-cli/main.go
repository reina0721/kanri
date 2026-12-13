package main

import (
	"os"

	"github.com/reina0721/kanri/cli/internal/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

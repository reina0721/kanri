package main

import (
	"example.test/independent/extensions/catalog/archive"
	"example.test/independent/runner"
	"os"
)

func main() { os.Exit(runner.Run(archive.Catalog())) }

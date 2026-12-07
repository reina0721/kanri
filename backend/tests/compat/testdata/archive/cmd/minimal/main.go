package main

import (
	"example.test/independent/extensions/catalog/minimal"
	"example.test/independent/runner"
	"os"
)

func main() { os.Exit(runner.Run(minimal.Catalog())) }

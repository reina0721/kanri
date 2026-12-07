package main

import (
	"example.test/independent/extensions/catalog/serverfull"
	"example.test/independent/runner"
	"os"
)

func main() { os.Exit(runner.Run(serverfull.Catalog())) }

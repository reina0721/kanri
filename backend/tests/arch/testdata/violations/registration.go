package example

import "os"

func Register() { start := premature; start() }

func premature() { read := os.ReadFile; _, _ = read("fixture") }

func RegisterDeferred() func() { return func() { _, _ = os.ReadFile("later") } }

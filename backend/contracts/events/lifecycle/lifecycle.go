// Package lifecycle declares the version-one host state notification payload.
package lifecycle

const Name = "system.lifecycle.changed"
const Major uint16 = 1

type StateChanged struct{ Owner, From, To string }

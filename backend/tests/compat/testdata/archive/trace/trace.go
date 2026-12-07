// Package trace is the private process-observation protocol for this fixture.
package trace

import (
	"encoding/json"
	"os"
)

type Event struct {
	Kind   string `json:"kind"`
	Owner  string `json:"owner,omitempty"`
	Detail string `json:"detail,omitempty"`
	Valid  bool   `json:"valid,omitempty"`
}

func Emit(kind, owner, detail string) { Write(Event{Kind: kind, Owner: owner, Detail: detail}) }
func Write(e Event) {
	if err := json.NewEncoder(os.Stdout).Encode(e); err != nil {
		panic(err)
	}
}

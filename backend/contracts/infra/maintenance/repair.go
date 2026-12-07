package maintenance

import (
	"bytes"
	"context"
	"errors"
	"regexp"
)

const MaxRepairBatch = 128

// A legacy continuation can contain a primary key as large as its source record.
const MaxRepairToken = 16 << 20

var repairID = regexp.MustCompile("^[a-z][a-z0-9]*([.][a-z][a-z0-9]*)+$")
var definitionID = regexp.MustCompile("^[0-9a-f]{64}$")
var ErrBusy = errors.New("maintenance lease is busy")
var ErrLost = errors.New("maintenance lease lost")
var ErrRepairDefinition = errors.New("invalid repair declaration or incompatible checkpoint")

type Checkpoint struct {
	Owner                              string
	Version                            int
	Phase                              int
	Cursor                             int64
	Token                              []byte
	Checked, Pending, Changed, Invalid int64
}
type Batch struct {
	Limit int
	Apply bool
}

// Definition fingerprints the owner's semantics; changing them requires a new
// version. Step receives the transaction context used to commit progress.
type Repair struct {
	ID            string
	Version       int
	Definition    string
	checkPosition func(Checkpoint) bool
	page          func(context.Context, Checkpoint, Batch) (Checkpoint, bool, error)
}

func NewRepair(id string, version int, definition string, check func(Checkpoint) bool, page func(context.Context, Checkpoint, Batch) (Checkpoint, bool, error)) (Repair, error) {
	r := Repair{ID: id, Version: version, Definition: definition, checkPosition: check, page: page}
	if !r.Valid() {
		return Repair{}, ErrRepairDefinition
	}
	return r, nil
}

func (r Repair) Valid() bool {
	return repairID.MatchString(r.ID) && r.Version > 0 && definitionID.MatchString(r.Definition) && r.checkPosition != nil && r.page != nil
}
func (r Repair) Accepts(p Checkpoint) bool {
	return r.Valid() && p.Owner == r.ID && p.Version == r.Version && p.Phase >= 0 && p.Cursor >= 0 &&
		len(p.Token) <= MaxRepairToken && p.Checked >= 0 && p.Pending >= 0 && p.Pending <= p.Checked &&
		p.Changed >= 0 && p.Changed <= p.Pending && p.Invalid >= 0 && r.checkPosition(p)
}
func (r Repair) Step(ctx context.Context, from Checkpoint, batch Batch) (Checkpoint, bool, error) {
	if batch.Limit < 1 || batch.Limit > MaxRepairBatch || !r.Accepts(from) {
		return from, false, ErrRepairDefinition
	}
	if err := ctx.Err(); err != nil {
		return from, false, err
	}
	isolated := from
	isolated.Token = bytes.Clone(from.Token)
	next, done, err := r.page(ctx, isolated, batch)
	if err != nil {
		return from, false, err
	}
	if !r.Accepts(next) || next.Phase < from.Phase || next.Cursor < from.Cursor ||
		next.Checked < from.Checked || next.Pending < from.Pending || next.Changed < from.Changed || next.Invalid < from.Invalid ||
		(!batch.Apply && next.Changed != from.Changed) ||
		(!done && next.Phase == from.Phase && next.Cursor == from.Cursor && bytes.Equal(next.Token, from.Token)) {
		return from, false, ErrRepairDefinition
	}
	return next, done, nil
}

type RepairResult struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	State   string `json:"state"`
	Checked int64  `json:"checked"`
	Pending int64  `json:"pending"`
	Changed int64  `json:"changed"`
	Invalid int64  `json:"invalid"`
}

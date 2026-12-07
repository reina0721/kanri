package feedfixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
)

type Window = struct {
	Owner, Kind string
	Page, Size  int64
}
type Entry = struct{ ID, Avatar, Created, Tag, Kind, UID, Nickname, Username, Value json.Marshaler }
type Entries = struct {
	Count int64
	Items []Entry
}
type BlockReader interface {
	Page(context.Context, Window) (Entries, error)
}

type blockSource string

func BindBlock(in Inputs) (reader BlockReader, err error) { return blockSource(in.Path), nil }
func (f blockSource) Page(ctx context.Context, q Window) (Entries, error) {
	raw, err := os.ReadFile(string(f))
	if err != nil {
		return Entries{}, err
	}
	type item struct {
		ID                 int64
		Owner, Kind, Value string
		Created            int64
	}
	var input struct {
		Blocks []item
		Users  map[string]string
		Tags   map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return Entries{}, err
	}
	var rows []item
	for _, b := range input.Blocks {
		if b.Owner == q.Owner && b.Kind == q.Kind {
			rows = append(rows, b)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Created > rows[j].Created })
	result := Entries{Count: int64(len(rows)), Items: []Entry{}}
	if q.Page > 0 && q.Size > 0 {
		lo := (q.Page - 1) * q.Size
		if lo < 0 {
			return Entries{}, errors.New("bad page")
		}
		if lo >= int64(len(rows)) {
			return result, nil
		}
		rows = rows[lo:min(int64(len(rows)), lo+q.Size)]
	}
	for _, b := range rows {
		e := Entry{ID: field(b.ID), Created: field(b.Created), Value: field(b.Value), Kind: field(b.Kind)}
		if b.Kind == "block" || b.Kind == "hide" {
			if name, ok := input.Users[b.Value]; ok {
				e.Username = field(name)
			}
		}
		if b.Kind == "tag" {
			if tag, ok := input.Tags[b.Value]; ok {
				e.Tag = tag
			}
		}
		result.Items = append(result.Items, e)
	}
	return result, ctx.Err()
}

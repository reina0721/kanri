package sequence

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const maxGroup int64 = 1<<53 - 1

func integer(v bson.RawValue, minimum, maximum int64) (int64, bool) {
	var n int64
	switch v.Type {
	case bson.TypeInt32:
		n = int64(v.Int32())
	case bson.TypeInt64:
		n = v.Int64()
	case bson.TypeDouble:
		f := v.Double()
		if math.IsNaN(f) || f < 0 || f >= math.Exp2(63) || math.Trunc(f) != f {
			return 0, false
		}
		n = int64(f)
	default:
		return 0, false
	}
	return n, n >= minimum && n <= maximum
}

// Keep the checkpoint for each collection bounded to the native _id of the last
// validated row. The cursor is private ledger state. Reports contain counters only.

func checkPage(ctx context.Context, db *mongo.Database, r SequencePlan, p *maintenance.Checkpoint, limit int) error {
	counterStage := p.Phase == len(r.Sources)
	name, field, group := "sequence-values", "sequenceValue", ""
	filter := bson.M{}
	if counterStage {
		filter["_id"] = r.Namespace
		if r.Sources[0].Group != "" {
			filter["_id"] = bson.M{"$regex": "^" + regexp.QuoteMeta(r.Namespace)}
		}
	} else {
		source := r.Sources[p.Phase]
		name, field, group = source.Collection, source.Value, source.Group
	}
	if len(p.Token) > 0 {
		// Ordinary query $gt uses type bracketing and would skip a different
		// BSON type after this page. $expr compares in full BSON sort order.
		key, err := bson.Raw(p.Token).LookupErr("_id")
		if err != nil {
			return errDefinition
		}
		filter["$expr"] = bson.M{"$gt": bson.A{"$_id", bson.M{"$literal": key}}}
	}
	projection := bson.M{"_id": 1, field: 1}
	if group != "" {
		projection[group] = 1
	}
	cursor, err := db.Collection(name).Find(ctx, filter, options.Find().SetProjection(projection).SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(limit)).SetCollation(&options.Collation{Locale: "simple"}))
	if err != nil {
		return err
	}
	defer cursor.Close(ctx)
	n := 0
	for cursor.Next(ctx) {
		raw := cursor.Current
		minimum := int64(1)
		if counterStage {
			minimum = 0
		}
		_, valid := integer(raw.Lookup(field), minimum, r.Maximum)
		if group != "" {
			_, ok := integer(raw.Lookup(group), 1, maxGroup)
			valid = valid && ok
		}
		if counterStage && r.Sources[0].Group != "" {
			key, _ := raw.Lookup("_id").StringValueOK()
			suffix, _ := strings.CutPrefix(key, r.Namespace)
			num, e := strconv.ParseInt(suffix, 10, 64)
			valid = valid && e == nil && num > 0 && num <= maxGroup && r.Counter(ctx, num) == key
		}
		if !valid {
			p.Invalid++
		}
		n++
		if n == limit {
			id, e := raw.LookupErr("_id")
			if e != nil {
				return e
			}
			p.Token, e = bson.Marshal(bson.D{{Key: "_id", Value: id}})
			if e != nil {
				return e
			}
		}
	}
	if err := cursor.Err(); err != nil {
		return err
	}
	if n < limit {
		p.Phase++
		p.Token = nil
	}
	return nil
}

func extreme(ctx context.Context, c *mongo.Collection, filter bson.M, field string, direction int) (bson.RawValue, bool, error) {
	var row bson.Raw
	err := c.FindOne(ctx, filter, options.FindOne().SetSort(bson.D{{Key: field, Value: direction}}).SetProjection(bson.M{"_id": 0, field: 1})).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return bson.RawValue{}, false, nil
	}
	if err != nil {
		return bson.RawValue{}, false, err
	}
	return row.Lookup(field), true, nil
}

func nextGroup(ctx context.Context, db *mongo.Database, r SequencePlan, after int64) (int64, bool, error) {
	var next int64
	for _, s := range r.Sources {
		value, found, err := extreme(ctx, db.Collection(s.Collection), bson.M{s.Group: bson.M{"$gt": after}}, s.Group, 1)
		if err != nil {
			return 0, false, err
		}
		if !found {
			continue
		}
		n, ok := integer(value, 1, maxGroup)
		if !ok {
			return 0, false, errInvalidRow
		}
		if next == 0 || n < next {
			next = n
		}
	}
	return next, next > 0, nil
}

var errInvalidRow = errors.New("invalid legacy numeric data")

func repairKey(ctx context.Context, db *mongo.Database, r SequencePlan, group int64, apply bool, p *maintenance.Checkpoint) error {
	var highest int64
	for _, s := range r.Sources {
		filter := bson.M{}
		if s.Group != "" {
			filter[s.Group] = group
		}
		raw, found, err := extreme(ctx, db.Collection(s.Collection), filter, s.Value, -1)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		n, ok := integer(raw, 1, r.Maximum)
		if !ok {
			return errInvalidRow
		}
		highest = max(highest, n)
	}
	key := r.Counter(ctx, group)
	if (r.Sources[0].Group == "" && key != r.Namespace) || (r.Sources[0].Group != "" && (key == r.Namespace || !strings.HasPrefix(key, r.Namespace))) {
		return errDefinition
	}
	seq := db.Collection("sequence-values")
	var row bson.Raw
	err := seq.FindOne(ctx, bson.M{"_id": key}, options.FindOne().SetProjection(bson.M{"_id": 0, "sequenceValue": 1})).Decode(&row)
	missing := errors.Is(err, mongo.ErrNoDocuments)
	if err != nil && !missing {
		return err
	}
	p.Checked++
	if missing && highest == 0 && !r.SeedEmpty {
		return nil
	}
	if !missing {
		n, ok := integer(row.Lookup("sequenceValue"), 0, r.Maximum)
		if !ok {
			return errInvalidRow
		}
		if n >= highest {
			return nil
		}
	}
	p.Pending++
	if !apply {
		return nil
	}
	if missing {
		_, err = seq.InsertOne(ctx, bson.M{"_id": key, "sequenceValue": highest})
	} else {
		var res *mongo.UpdateResult
		res, err = seq.UpdateOne(ctx, bson.M{"_id": key, "sequenceValue": row.Lookup("sequenceValue")}, bson.M{"$max": bson.M{"sequenceValue": highest}})
		if err == nil && res.MatchedCount != 1 {
			return ErrRace
		}
	}
	if err == nil {
		p.Changed++
	}
	return err
}

func sequenceStep(ctx context.Context, db *mongo.Database, r SequencePlan, batch maintenance.Batch, p *maintenance.Checkpoint) (bool, error) {
	if p.Phase <= len(r.Sources) {
		if err := checkPage(ctx, db, r, p, batch.Limit); err != nil {
			return false, err
		}
		return p.Phase > len(r.Sources) && p.Invalid > 0, nil
	}
	grouped := r.Sources[0].Group != ""
	var group int64
	if grouped {
		next, more, err := nextGroup(ctx, db, r, p.Cursor)
		if errors.Is(err, errInvalidRow) {
			p.Invalid++
			return true, nil
		}
		if err != nil || !more {
			return !more, err
		}
		group = next
	}
	if err := repairKey(ctx, db, r, group, batch.Apply, p); err != nil {
		if errors.Is(err, errInvalidRow) {
			p.Invalid++
			return true, nil
		}
		return false, err
	}
	p.Cursor = group
	return !grouped, nil
}

// Package readplan measures the Mongo commands emitted by a real repository read on
// an isolated database. Only aggregate work counters reach the test log.
package readplan

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type captureKey struct{}
type capture struct {
	reads  []bson.D
	more   int
	onMore context.CancelFunc
}
type Fixture struct {
	Context context.Context
	DB      *mongo.Database
}

func New(t *testing.T) Fixture {
	t.Helper()
	monitor := &event.CommandMonitor{Started: func(ctx context.Context, e *event.CommandStartedEvent) {
		c, ok := ctx.Value(captureKey{}).(*capture)
		if !ok {
			return
		}
		switch e.CommandName {
		case "getMore":
			c.more++
			if c.onMore != nil {
				c.onMore()
			}
		case "killCursors": // A canceled read can explicitly close its cursor.
		case "aggregate", "find":
			var cmd bson.D
			if err := bson.Unmarshal(e.Command, &cmd); err != nil {
				panic(err)
			}
			clean := make(bson.D, 0, len(cmd))
			for _, part := range cmd {
				switch part.Key {
				case "aggregate", "find", "filter", "projection", "pipeline", "cursor", "collation", "sort", "skip", "limit", "hint":
					clean = append(clean, part)
				}
			}
			c.reads = append(c.reads, clean)
		default:
			t.Errorf("unexpected command during measured read: %s", e.CommandName)
		}
	}}
	ctx, db := mongotest.MongoDatabaseWithMonitor(t, 60*time.Second, monitor)
	return Fixture{ctx, db}
}

func (f Fixture) Seed(t *testing.T, collection string, n int, row func(int) bson.M) {
	t.Helper()
	docs := make([]bson.M, n)
	for i := range docs {
		docs[i] = row(i)
	}
	if _, err := f.DB.Collection(collection).InsertMany(f.Context, docs); err != nil {
		t.Fatal(err)
	}
}

type Result struct {
	Rows  []map[string]any
	Total int64
}
type Read func(context.Context) (Result, error)
type Stats struct {
	Docs, Keys, Sorts, ForeignScans int64
	Commands, More                  int
	Indexes                         []string
}
type Run struct {
	Result
	Stats
}
type totals struct {
	Docs  int64 `bson:"totalDocsExamined"`
	Keys  int64 `bson:"totalKeysExamined"`
	Scans int64 `bson:"collectionScans"`
}

func (f Fixture) Measure(t *testing.T, label string, read Read) Run {
	t.Helper()
	c := new(capture)
	start := time.Now()
	result, err := read(context.WithValue(f.Context, captureKey{}, c))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	stats := Stats{Commands: len(c.reads), More: c.more}
	for _, cmd := range c.reads {
		var plan struct {
			Execution *totals `bson:"executionStats"`
			Planner   struct {
				Winning bson.Raw `bson:"winningPlan"`
			} `bson:"queryPlanner"`
			Stages []bson.Raw
		}
		explain := bson.D{{Key: "explain", Value: cmd}, {Key: "verbosity", Value: "executionStats"}}
		if err := f.DB.RunCommand(f.Context, explain).Decode(&plan); err != nil {
			t.Fatal(err)
		}
		// An optimized query exposes top-level totals. A classic aggregation exposes
		// an input cursor and independent lookup totals for work in foreign collections.
		if plan.Execution != nil {
			stats.Docs += plan.Execution.Docs
			stats.Keys += plan.Execution.Keys
			collectIndexes(plan.Planner.Winning, &stats.Indexes)
		}
		for _, stage := range plan.Stages {
			if cursor, ok := stage.Lookup("$cursor").DocumentOK(); ok {
				var rs struct {
					Execution totals `bson:"executionStats"`
					Planner   struct {
						Winning bson.Raw `bson:"winningPlan"`
					} `bson:"queryPlanner"`
				}
				if err := bson.Unmarshal(cursor, &rs); err != nil {
					t.Fatal(err)
				}
				stats.Docs += rs.Execution.Docs
				stats.Keys += rs.Execution.Keys
				collectIndexes(rs.Planner.Winning, &stats.Indexes)
			}
			if _, ok := stage.Lookup("$lookup").DocumentOK(); ok {
				var rs totals
				if err := bson.Unmarshal(stage, &rs); err != nil {
					t.Fatal(err)
				}
				stats.Docs += rs.Docs
				stats.Keys += rs.Keys
				stats.ForeignScans += rs.Scans
				if a, ok := stage.Lookup("indexesUsed").ArrayOK(); ok {
					vals, _ := a.Values()
					for _, v := range vals {
						if name, ok := v.StringValueOK(); ok {
							stats.Indexes = append(stats.Indexes, name)
						}
					}
				}
			}
			if _, ok := stage.Lookup("$sort").DocumentOK(); ok {
				stats.Sorts++
			}
		}
		if plan.Execution == nil && len(plan.Stages) == 0 {
			t.Fatal("executionStats absent")
		}
	}
	if stats.Commands == 0 {
		t.Fatal("no measured reads")
	}
	slices.Sort(stats.Indexes)
	stats.Indexes = slices.Compact(stats.Indexes)
	t.Logf("read-plan %s rows=%d total=%d reads=%d getMore=%d docs=%d keys=%d lookupScans=%d pipelineSorts=%d elapsed_us=%d indexes=%v", label, len(result.Rows), result.Total, stats.Commands, stats.More, stats.Docs, stats.Keys, stats.ForeignScans, stats.Sorts, elapsed.Microseconds(), stats.Indexes)
	return Run{result, stats}
}

func collectIndexes(node bson.Raw, names *[]string) {
	if name, ok := node.Lookup("indexName").StringValueOK(); ok {
		*names = append(*names, name)
	}
	for _, k := range []string{"queryPlan", "inputStage", "outerStage", "innerStage"} {
		if child, ok := node.Lookup(k).DocumentOK(); ok {
			collectIndexes(child, names)
		}
	}
	if children, ok := node.Lookup("inputStages").ArrayOK(); ok {
		vals, _ := children.Values()
		for _, v := range vals {
			if child, ok := v.DocumentOK(); ok {
				collectIndexes(child, names)
			}
		}
	}
}

func (f Fixture) Compare(t *testing.T, old, current Run, reads int, docs, keys int64) {
	t.Helper()
	if !reflect.DeepEqual(old.Result, current.Result) {
		t.Fatal("changed row order, field value, missing/null/empty shape or count")
	}
	if old.Commands != reads || current.Commands != reads || current.Docs > docs || current.Keys > keys || current.Docs >= old.Docs || current.ForeignScans != 0 {
		t.Fatalf("read work regression: old=%+v current=%+v budget read=%d docs=%d keys=%d", old.Stats, current.Stats, reads, docs, keys)
	}
}

func (f Fixture) Cancel(t *testing.T, read Read) {
	t.Helper()
	ctx, cancel := context.WithCancel(f.Context)
	cancel()
	_, err := read(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatal("canceled read lost caller context")
	}
}

// CancelOnGetMore waits until the first server batch has been read. Canceling
// on the subsequent command must propagate an error through the repository.
func (f Fixture) CancelOnGetMore(t *testing.T, read Read) {
	t.Helper()
	ctx, cancel := context.WithCancel(f.Context)
	defer cancel()
	c := &capture{onMore: cancel}
	_, err := read(context.WithValue(ctx, captureKey{}, c))
	if c.more != 1 || !errors.Is(err, context.Canceled) {
		t.Fatal("full read ignored cancellation after its first batch")
	}
}

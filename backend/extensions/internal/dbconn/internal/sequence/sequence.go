package sequence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// Only the private native adapter and its owners know this physical plan. The
// executable action and the historical fingerprint are what the runner sees.
type Source = struct{ Collection, Value, Group string }
type SequencePlan = struct {
	ID, Namespace string
	Version       int
	Maximum       int64
	SeedEmpty     bool
	Sources       []Source
	Counter       func(context.Context, int64) string
}
type Database interface{ Database() *mongo.Database }
type SequenceBuilder struct{ Handle Database }

var nativeName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_-]*$")

func (b SequenceBuilder) SequenceRepair(r SequencePlan) (maintenance.Repair, error) {
	if b.Handle == nil || len(r.Sources) == 0 || r.Maximum < 1 || !nativeName.MatchString(r.Namespace) || r.Counter == nil {
		return maintenance.Repair{}, errDefinition
	}
	r.Sources = slices.Clone(r.Sources)
	grouped := r.Sources[0].Group != ""
	seen := map[string]bool{}
	for _, source := range r.Sources {
		if !nativeName.MatchString(source.Collection) || !nativeName.MatchString(source.Value) || seen[source.Collection] || grouped != (source.Group != "") || grouped && !nativeName.MatchString(source.Group) {
			return maintenance.Repair{}, errDefinition
		}
		seen[source.Collection] = true
	}
	check := func(p maintenance.Checkpoint) bool {
		if p.Phase > len(r.Sources)+1 || p.Cursor > maxGroup || p.Cursor != 0 && (!grouped || p.Phase <= len(r.Sources)) {
			return false
		}
		if len(p.Token) == 0 {
			return true
		}
		if p.Phase > len(r.Sources) {
			return false
		}
		raw := bson.Raw(p.Token)
		if raw.Validate() != nil {
			return false
		}
		elems, err := raw.Elements()
		return err == nil && len(elems) == 1 && elems[0].Key() == "_id"
	}
	page := func(ctx context.Context, p maintenance.Checkpoint, batch maintenance.Batch) (maintenance.Checkpoint, bool, error) {
		active := b.Handle.Database()
		if active == nil {
			return p, false, errRun
		}
		db := active.Client().Database(active.Name(), options.Database().SetReadPreference(readpref.Primary()))
		done, err := sequenceStep(ctx, db, r, batch, &p)
		return p, done, err
	}
	return maintenance.NewRepair(r.ID, r.Version, digest(r), check, page)
}
func digest(r SequencePlan) string {
	d, _ := json.Marshal(struct {
		ID, Namespace string
		Version       int
		Maximum       int64
		Seed          bool
		Sources       []Source
	}{r.ID, r.Namespace, r.Version, r.Maximum, r.SeedEmpty, r.Sources})
	sum := sha256.Sum256(d)
	return hex.EncodeToString(sum[:])
}

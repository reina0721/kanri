package factor

import (
	"errors"
	"reflect"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestOpaqueChallengeAndDeviceIDsOnlyResolveInNativeStore(t *testing.T) {
	id := bson.NewObjectID()
	now := int64(24)
	ch := store.EmailChallenge{ID: id, Code: "synthetic", Created: 10, LastAttempt: &now, Sends: 4, Attempts: 3, Used: true}
	converted, err := nativeChallenge(challengeFact(ch))
	if err != nil || !reflect.DeepEqual(ch, converted) {
		t.Fatal("challenge round trip lost fields", err)
	}
	d := store.TOTPDevice{ID: id, UUID: "owner", Enabled: true, Created: 37, Backups: []string{"used-by-claim"}, Recovery: "protected"}
	got, err := nativeDevice(device(d))
	if err != nil || !reflect.DeepEqual(got, d) {
		t.Fatal("device round trip lost fields", err)
	}
	var noDatabase Repository
	if err := noDatabase.ConsumeEmail(t.Context(), false, api.EmailChallenge{ID: "foreign-ID"}); err == nil {
		t.Fatal("malformed identity reached native challenge store")
	}
	if err := noDatabase.ResetTOTP(t.Context(), api.VerifiedTOTP{Device: api.TOTPDevice{ID: "bad"}}, 0); err == nil {
		t.Fatal("malformed identity reached native device store")
	}
	if e := OperationError(mongo.ErrNoDocuments); !errors.Is(e, mongo.ErrNoDocuments) {
		t.Fatal("native storage reason lost")
	}
}

package dbconn_test

import (
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"sync/atomic"
	"testing"
)

func TestConnectionHonorsPublicationAndRejectsForeignWrappers(t *testing.T) {
	var source atomic.Pointer[mongo.Database]
	conn := dbconn.New(source.Load)
	if dbconn.Database(conn) != nil || dbconn.Database(nil) != nil {
		t.Fatal("inactive publication returned a database")
	}
	db := new(mongo.Database)
	source.Store(db)
	if dbconn.Database(conn) != db {
		t.Fatal("publication changed identity")
	}
	type foreign struct{ dbconn.Connection }
	if dbconn.Database(foreign{conn}) != nil {
		t.Fatal("foreign wrapper acquired a database")
	}
	source.Store(nil)
	if dbconn.Database(conn) != nil {
		t.Fatal("release retained a database")
	}
}

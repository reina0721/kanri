package mongotest

import (
	"crypto/rand"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type AuditAccess struct {
	Writer, Reader                    *mongo.Client
	WriterURI, ReaderUser, ReaderRole string
}

// AuditAccess provisions only a replica set created in this test process.
// The application can operate its business DB and append facts on the same
// session. The independent reader can only find confirmed audit facts.
func (r AuthReplica) AuditAccess(t testing.TB, business, ledger string) AuditAccess {
	t.Helper()
	if r.ownedAdmin == nil || business == "" || ledger == "" || business == ledger {
		t.Fatal("audit fixture requires its own replica and distinct databases")
	}
	db := r.ownedAdmin.Database(ledger)
	if err := db.CreateCollection(r.Context, "audit-facts"); err != nil {
		t.Fatal("cannot pre-create the fixture ledger")
	}
	grant := func(coll string, actions ...string) bson.M {
		return bson.M{"resource": bson.M{"db": ledger, "collection": coll}, "actions": actions}
	}
	run(t, r.Context, db, bson.D{{Key: "createRole", Value: "auditReader"}, {Key: "privileges", Value: bson.A{grant("audit-facts", "find")}}, {Key: "roles", Value: bson.A{}}})
	run(t, r.Context, db, bson.D{{Key: "createRole", Value: "auditEmitter"}, {Key: "privileges", Value: bson.A{grant("audit-facts", "find", "insert", "createIndex"), grant("", "viewRole", "viewUser")}}, {Key: "roles", Value: bson.A{}}})
	writerKey, readerKey := rand.Text(), rand.Text()
	run(t, r.Context, db, bson.D{{Key: "createUser", Value: "writer"}, {Key: "pwd", Value: writerKey}, {Key: "roles", Value: bson.A{"auditEmitter", bson.M{"role": "readWrite", "db": business}}}})
	run(t, r.Context, db, bson.D{{Key: "createUser", Value: "reader"}, {Key: "pwd", Value: readerKey}, {Key: "roles", Value: bson.A{"auditReader"}}})
	return AuditAccess{Writer: r.Client(t, ledger, "writer", writerKey), Reader: r.Client(t, ledger, "reader", readerKey), WriterURI: r.CredentialURI(ledger, "writer", writerKey), ReaderUser: "reader", ReaderRole: "auditReader"}
}

package diagnostics

import "testing"

func TestIndexDeclarationAcceptsOnlyStaticCollectionAndFieldPaths(t *testing.T) {
	good := Index{ID: "history.filter", Collection: "browsing-histories", Keys: []Key{{Name: "uid"}, {Name: "nested.time", Sort: -1}}, Fields: []string{"id"}}
	if !good.Valid() {
		t.Fatal("valid owner declaration rejected")
	}
	for _, bad := range []Index{
		{ID: "sample.owner", Collection: "system.profile", Keys: Equal("uid")},
		{ID: "sample.owner", Collection: "examples", Keys: Equal("a", "a")},
		{ID: "sample.owner", Collection: "examples", Keys: Equal("$field")},
		{ID: "sample.owner", Collection: "examples", Keys: []Key{{Name: "at", Sort: 1}, {Name: "user"}}},
		{ID: "sample.owner", Collection: "examples", Keys: []Key{{Name: "at", Sort: 3}}},
		{ID: "sample.owner", Collection: "examples", Keys: Equal("uid"), Fields: []string{"uid"}},
	} {
		if bad.Valid() {
			t.Fatal("invalid owner declaration accepted")
		}
	}
}

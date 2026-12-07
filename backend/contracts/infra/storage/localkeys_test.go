package storage

import "testing"

func TestIsKeyLocked(t *testing.T) {
	cases := []struct {
		name      string
		localKeys []string
		key       string
		want      bool
	}{
		{"empty", nil, "stores.pg", false},
		{"exact", []string{"roles.config"}, "roles.config", true},
		{"wildcard", []string{"stores.*"}, "stores.pg-main", true},
		{"wildcard_miss", []string{"stores.*"}, "roles.data", false},
		{"exclude", []string{"stores.*", "!stores.temp-*"}, "stores.temp-1", false},
		{"exclude_other_stays_locked", []string{"stores.*", "!stores.temp-*"}, "stores.pg-main", true},
		{"re_lock_after_exclude", []string{"stores.*", "!stores.temp-*", "stores.temp-pinned"}, "stores.temp-pinned", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsKeyLocked(tc.localKeys, tc.key); got != tc.want {
				t.Fatalf("IsKeyLocked(%v, %q) = %v, want %v", tc.localKeys, tc.key, got, tc.want)
			}
		})
	}
}

func TestTopologyValidate(t *testing.T) {
	doc := TopologyDocument{
		Version: TopologyVersion,
		Stores: map[string]StoreSpec{
			"sqlite-config": {Kind: KindDatastore, Driver: "sqlite", Config: map[string]any{"path": "config.db"}},
			"sqlite-data":   {Kind: KindDatastore, Driver: "sqlite", Config: map[string]any{"path": "data.db"}},
			"sqlite-audit":  {Kind: KindDatastore, Driver: "sqlite", Config: map[string]any{"path": "audit.db"}},
			"mem-cache":     {Kind: KindCache, Driver: "memory"},
			"local-blobs":   {Kind: KindBlob, Driver: "local", Config: map[string]any{"root": "blobs"}},
			"mem-pubsub":    {Kind: KindPubSub, Driver: "memory"},
		},
		Roles: RoleBindings{
			Config: "sqlite-config",
			Data:   "sqlite-data",
			Audit:  "sqlite-audit",
			Cache:  "mem-cache",
			Blob:   "local-blobs",
			PubSub: "mem-pubsub",
		},
		Bindings: map[string]DomainBinding{
			"domains.spaces": {Datastore: "sqlite-data", Blob: "local-blobs"},
		},
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("expected valid topology, got %v", err)
	}

	// Kind mismatch must fail.
	bad := doc.Clone()
	bad.Roles.Config = "mem-cache"
	if err := bad.Validate(); err == nil {
		t.Fatalf("expected kind mismatch error")
	}
}

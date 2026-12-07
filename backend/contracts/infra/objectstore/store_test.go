package objectstore

import "testing"

func TestValidObjectKey(t *testing.T) {
	for _, good := range []string{
		"avatar/u1/abc.webp",
		"videos/v1/hls/master.m3u8",
		"simple-key.png",
	} {
		if !ValidObjectKey(good) {
			t.Errorf("expected valid key %q", good)
		}
	}
	for _, bad := range []string{
		"",
		"/leading/slash",
		"trailing/slash/",
		"a//b",
		"../secret",
		"a/../b",
		"a/./b",
		"a\\b",
		"a?x=1",
		"a#frag",
		"a\x00b",
	} {
		if ValidObjectKey(bad) {
			t.Errorf("expected invalid key %q", bad)
		}
	}
}

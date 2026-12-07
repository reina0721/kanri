package readcapacity

import "testing"

func TestEmptyPagesPreserveMissingCountAndNonNullList(t *testing.T) {
	for _, sample := range []struct {
		name, body string
		valid      bool
	}{
		{"empty-comments", `{"success":true,"videoCommentList":[]}`, true},
		{"empty-comments", `{"success":true,"videoCommentList":[],"videoCommentCount":0}`, false},
		{"empty-comments", `{"success":true,"videoCommentList":null}`, false},
		{"empty-history", `{"success":true,"result":[]}`, true},
		{"empty-history", `{"success":true}`, false},
	} {
		if ((Scenario{Name: sample.name}).Check([]byte(sample.body)) == nil) != sample.valid {
			t.Errorf("%s shape classification for %s", sample.name, sample.body)
		}
	}
}

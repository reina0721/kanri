package identityreplacement_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type observation struct {
	Counts        [3]int32
	Checked, Same [3]bool
}

func TestLiveIdentityReplacements(t *testing.T) {
	_, db := mongotest.MongoDatabase(t, 0)
	server := fixtures.Start(t, "dev", db)
	observed := func() observation {
		t.Helper()
		response, err := server.Client().Get(server.URL + "/identity-replacement/observed")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatal("missing observer", response.Status)
		}
		var state observation
		if err = json.NewDecoder(response.Body).Decode(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := observed()
	if before.Counts != [3]int32{} || before.Checked != [3]bool{} || before.Same != [3]bool{true, true, true} {
		t.Fatalf("providers consumed during assembly or not shared: %+v", before)
	}
	for range 2 {
		for _, endpoint := range []struct {
			path    string
			success bool
		}{
			{"/user/avatar/preUpload", false},
			{"/user/checkUsername?username=sample", true},
			{"/user/checkUserHave2FAByEmail?email=user@example.test", true},
		} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+endpoint.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: "uid", Value: "7"})
			req.AddCookie(&http.Cookie{Name: "token", Value: "session"})
			res, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var body struct{ Success bool }
			err = json.NewDecoder(res.Body).Decode(&body)
			res.Body.Close()
			if err != nil || res.StatusCode != http.StatusOK || body.Success != endpoint.success {
				t.Fatalf("%s HTTP %d success %v error %v", endpoint.path, res.StatusCode, body.Success, err)
			}
		}
		after := observed()
		if after.Counts != [3]int32{1, 1, 1} || after.Checked != [3]bool{true, true, true} || after.Same != [3]bool{true, true, true} {
			t.Fatalf("consumers do not share the expected replacements: %+v", after)
		}
	}
}

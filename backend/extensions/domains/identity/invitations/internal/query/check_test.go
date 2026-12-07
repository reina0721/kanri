package query

import "testing"

func TestMalformedCodeCannotReachMongoOrRevealUser(t *testing.T) {
	s := Accounts{}
	for _, code := range []string{"", "lower-A001-B002", "A001-B002-C003 ", "KIRA-A001-B002-EXTRA"} {
		checked, err := s.CheckInvitation(t.Context(), code)
		if checked != InvalidCode || err != nil {
			t.Fatal(checked)
		}
		found := s.InvitationUser(t.Context(), code)
		if found.State != InvalidInvitation || found.AccountID != "" || found.UID != 0 {
			t.Fatal(found)
		}
	}
}

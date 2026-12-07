package admission_test

import (
	"crypto/sha256"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
)

func TestVerifiedSubjectUsesStableSeparatedPrivateQuotaKeys(t *testing.T) {
	for _, c := range []struct {
		subject   admission.Subject
		canonical string
	}{
		{admission.VerifiedUUID("42"), "uuid\x0042"}, {admission.VerifiedUID(42), "uid\x0042"}, {admission.VerifiedUID(0), "uid\x000"},
	} {
		key, ok := c.subject.Key()
		if !ok || key != sha256.Sum256([]byte(c.canonical)) {
			t.Fatal("quota namespace or digest changed")
		}
	}
	for _, subject := range []admission.Subject{{}, admission.VerifiedUUID(""), admission.VerifiedUID(-1)} {
		if _, ok := subject.Key(); ok {
			t.Fatal("anonymous subject obtained a quota key")
		}
	}
}

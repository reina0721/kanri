package credentialtest

import (
	"errors"
	"testing"
)

func TestIndependentRotationWindowsDoNotShareRevocation(t *testing.T) {
	a, b := New(), New()
	call := func(key string) func() error {
		return func() error {
			if b.Accept(key) || !b.Accept(b.Old) || b.Accept(b.New) {
				t.Fatal("isolated fixture accepted another deployment credential or phase")
			}
			if !a.Accept(key) {
				return errors.New("revoked")
			}
			return nil
		}
	}
	a.Exercise(t, call(a.Old), call(a.New))
}

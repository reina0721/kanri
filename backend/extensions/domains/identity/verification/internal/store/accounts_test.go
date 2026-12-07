package store

import (
	"errors"
	"testing"
)

func TestCASRequiresSingleAffectedAccount(t *testing.T) {
	if Matched(1, nil) != nil || Matched(0, nil) == nil {
		t.Fatal("incorrect single-document condition")
	}
	expected := errors.New("database failure")
	if err := Matched(0, expected); err != expected {
		t.Fatal(err)
	}
}

package store

import (
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestCASRequiresSingleAffectedAccount(t *testing.T) {
	if Matched(&mongo.UpdateResult{MatchedCount: 1}, nil) != nil || Matched(&mongo.UpdateResult{}, nil) == nil {
		t.Fatal("incorrect single-document condition")
	}
	expected := errors.New("database failure")
	if err := Matched(nil, expected); err != expected {
		t.Fatal(err)
	}
}

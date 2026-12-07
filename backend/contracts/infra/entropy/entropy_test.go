package entropy_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
)

func TestUUIDv4UsesExactlyTheOriginalBytes(t *testing.T) {
	source := bytes.NewReader([]byte{0, 1, 2, 3, 4, 5, 246, 7, 200, 9, 10, 11, 12, 13, 14, 15, 16})
	id, err := entropy.UUIDv4(source)
	if err != nil || id != "00010203-0405-4607-8809-0a0b0c0d0e0f" || source.Len() != 1 {
		t.Fatalf("UUID %q, remaining %d, error %v", id, source.Len(), err)
	}
	if id, err := entropy.UUIDv4(source); id != "" || err != io.ErrUnexpectedEOF {
		t.Fatalf("short read: %q, %v", id, err)
	}
	marker := errors.New("source unavailable")
	failure := &failedReader{err: marker}
	if id, err := entropy.UUIDv4(failure); id != "" || err != marker || failure.calls != 1 {
		t.Fatalf("failed read: %q, %v, calls %d", id, err, failure.calls)
	}
}

type failedReader struct {
	err   error
	calls int
}

func (f *failedReader) Read([]byte) (int, error) {
	f.calls++
	return 0, f.err
}

func TestExplicitRandomnessFailureCannotFallBackToDifferentBytes(t *testing.T) {
	if entropy.Reader(nil) != rand.Reader {
		t.Fatal("missing binding must use crypto/rand.Reader")
	}
	marker := errors.New("source unavailable")
	source := &failedReader{err: marker}
	dst := []byte{1, 2, 3}
	n, err := io.ReadFull(entropy.Reader(source), dst)
	if n != 0 || err != marker || source.calls != 1 || dst[0] != 1 {
		t.Fatal("bound source failure was replaced")
	}
	var calls int
	gen := entropy.GenerateFunc(func(alphabet string, length int) (string, error) {
		calls++
		if alphabet != "010" || length != 6 {
			t.Fatal("caller alphabet or length rewritten")
		}
		return "", marker
	})
	if out, err := gen.Generate("010", 6); out != "" || err != marker || calls != 1 {
		t.Fatal("generator did not preserve original result")
	}
}

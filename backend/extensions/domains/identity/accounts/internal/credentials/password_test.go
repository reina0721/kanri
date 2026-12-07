package credentials

import (
	"strings"
	"testing"
)

func TestArgon2idRejectsOversizeAndIssuesOpaqueTokens(t *testing.T) {
	p, err := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Hash(t.Context(), ""); err != ErrPasswordEmpty {
		t.Fatalf("expected ErrPasswordEmpty, got %v", err)
	}
	long := strings.Repeat("a", MaxPasswordBytes+1)
	if _, err := p.Hash(t.Context(), long); err != ErrPasswordTooLong {
		t.Fatalf("expected ErrPasswordTooLong, got %v", err)
	}
	// Passwords > 72 bytes must NOT silently truncate!
	base := strings.Repeat("x", 72)
	hash, err := p.Hash(t.Context(), base+"-suffix-A")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if err := p.Compare(t.Context(), hash, base+"-suffix-A"); err != nil {
		t.Fatalf("expected match, got %v", err)
	}
	if err := p.Compare(t.Context(), hash, base+"-suffix-B"); err != ErrPasswordMismatch {
		t.Fatalf("expected mismatch beyond 72 bytes, got %v", err)
	}
	t1, err := NewOpaqueToken()
	if err != nil || len(t1) < 40 {
		t.Fatalf("unexpected opaque token %q err=%v", t1, err)
	}
	t2, err := NewOpaqueToken()
	if err != nil || t1 == t2 {
		t.Fatalf("opaque tokens collided")
	}
	if HashSessionToken(t1) == HashSessionToken(t2) || len(HashSessionToken(t1)) != 64 {
		t.Fatalf("unexpected session token digest")
	}
}

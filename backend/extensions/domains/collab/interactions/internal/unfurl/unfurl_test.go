package unfurl

import (
	"context"
	"errors"
	"testing"
)

func TestFetchBlocksSSRFTargets(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8080/secret",
		"http://localhost/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.1/",
		"http://[::1]/",
		"file:///etc/passwd",
	}
	for _, u := range blocked {
		_, err := Fetch(context.Background(), u)
		if err == nil {
			t.Fatalf("expected SSRF target %q to be blocked", u)
		}
		if !errors.Is(err, ErrBlockedIP) && !errors.Is(err, ErrInvalidURL) {
			t.Fatalf("expected ErrBlockedIP or ErrInvalidURL for %q, got %v", u, err)
		}
	}
}

package source

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestWindowsEmptyOverrideAndCase(t *testing.T) {
	values := merge(map[string]string{"PORT": "9999", "SITE_NAME": "file"}, []string{"port=", "site_name=export"}, true)
	if port, present := values["PORT"]; !present || port != "" || values["SITE_NAME"] != "export" {
		t.Fatal("Windows exported empty or case-insensitive precedence changed")
	}
	values = merge(map[string]string{"UPPER": "file"}, []string{"upper=export"}, false)
	if values["UPPER"] != "file" || values["upper"] != "export" {
		t.Fatal("case-sensitive environment keys were merged")
	}
}
func TestUnreadableDotenvRedactsContents(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("UNFINISHED='private material"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(context.Background()); err == nil || err.Error() != "unable to read .env" {
		t.Fatalf("dotenv error %v", err)
	}
}

func TestCanceledReadTakesPrecedenceOverMalformedDotenv(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("BROKEN='unclosed"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled input snapshot: %v", err)
	}
}

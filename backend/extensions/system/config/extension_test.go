package config

import (
	"context"
	"os"
	"testing"
)

func TestDotenvPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_NAME", "exported")
	t.Setenv("SERVER_PORT", "")
	if err := os.WriteFile(".env", []byte("DATABASE_NAME = 'from-file'\nSERVER_HOST = '127.0.0.1'\nSERVER_PORT=9999\n"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Source(t.Context(), []string{"DATABASE_NAME", "SERVER_HOST", "SERVER_PORT"})
	port, explicit := v["SERVER_PORT"]
	if err != nil || !explicit || port != "" || v["DATABASE_NAME"] != "exported" || v["SERVER_HOST"] != "127.0.0.1" {
		t.Fatal("quoted dotenv or exported precedence changed", err)
	}
}

func TestSourceReturnsOneOwnerSnapshot(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SAMPLE", "exported")
	if err := os.WriteFile(".env", []byte("SAMPLE=file\nPRIVATE=hidden\n"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Source(t.Context(), []string{"SAMPLE"})
	if err != nil || len(v) != 1 || v["SAMPLE"] != "exported" {
		t.Fatal("source selection or precedence changed", err)
	}
	t.Setenv("SAMPLE", "new")
	if v["SAMPLE"] != "exported" {
		t.Fatal("snapshot changed after sampling")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Source(ctx, []string{"SAMPLE"}); err != context.Canceled {
		t.Fatal(err)
	}
	if err := Register(); err != nil {
		t.Fatal(err)
	}
}

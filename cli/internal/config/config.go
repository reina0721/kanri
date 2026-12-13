package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Server       string `json:"server"`
	Token        string `json:"token,omitempty"`
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	AuthMode     string `json:"authMode,omitempty"` // "pat" | "oauth2"
}

func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".kanri-cli", "config.json"), nil
}

func Load(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		p, err := DefaultPath()
		if err != nil {
			return Config{}, err
		}
		path = p
	}
	var cfg Config
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return Config{}, err
		}
	}
	if envServer := strings.TrimSpace(os.Getenv("KANRI_SERVER")); envServer != "" {
		cfg.Server = envServer
	}
	if envToken := strings.TrimSpace(os.Getenv("KANRI_TOKEN")); envToken != "" {
		cfg.Token = envToken
	}
	if envCID := strings.TrimSpace(os.Getenv("KANRI_CLIENT_ID")); envCID != "" {
		cfg.ClientID = envCID
	}
	if envCSec := strings.TrimSpace(os.Getenv("KANRI_CLIENT_SECRET")); envCSec != "" {
		cfg.ClientSecret = envCSec
	}
	cfg.Server = strings.TrimRight(strings.TrimSpace(cfg.Server), "/")
	return cfg, nil
}

func Save(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		p, err := DefaultPath()
		if err != nil {
			return err
		}
		path = p
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func Clear(path string) error {
	if strings.TrimSpace(path) == "" {
		p, err := DefaultPath()
		if err != nil {
			return err
		}
		path = p
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

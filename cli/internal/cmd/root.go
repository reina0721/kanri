package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/reina0721/kanri/cli/internal/client"
	"github.com/reina0721/kanri/cli/internal/config"
	"github.com/spf13/cobra"
)

var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"

	flagServer     string
	flagToken      string
	flagConfigPath string
	flagJSON       bool
	flagTimeoutSec int
)

var rootCmd = &cobra.Command{
	Use:   "kanri-cli",
	Short: "Kanri enterprise knowledge base CLI for CI/CD publishing, imports, and maintenance",
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagServer, "server", "", "Kanri server base URL (or KANRI_SERVER)")
	rootCmd.PersistentFlags().StringVar(&flagToken, "token", "", "PAT or OAuth 2.0 bearer token (or KANRI_TOKEN)")
	rootCmd.PersistentFlags().StringVar(&flagConfigPath, "config", "", "Path to kanri-cli config JSON")
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Emit machine-readable JSON output")
	rootCmd.PersistentFlags().IntVar(&flagTimeoutSec, "timeout", 60, "HTTP timeout in seconds")

	rootCmd.AddCommand(authCmd, spacesCmd, publishCmd, importCmd, maintenanceCmd, versionCmd)
}

func resolveClient(ctx context.Context) (*client.Client, config.Config, error) {
	cfg, err := config.Load(flagConfigPath)
	if err != nil {
		return nil, cfg, err
	}
	if flagServer != "" {
		cfg.Server = flagServer
	}
	if flagToken != "" {
		cfg.Token = flagToken
	}
	if cfg.Server == "" {
		return nil, cfg, errors.New("server URL is required (--server, KANRI_SERVER, or `kanri-cli auth login`)")
	}
	timeout := time.Duration(flagTimeoutSec) * time.Second
	tok := cfg.Token
	if tok == "" && cfg.ClientID != "" && cfg.ClientSecret != "" {
		exTok, _, err := client.ExchangeClientCredentials(ctx, cfg.Server, cfg.ClientID, cfg.ClientSecret, "", timeout)
		if err != nil {
			return nil, cfg, err
		}
		tok = exTok
	}
	return client.New(cfg.Server, tok, timeout), cfg, nil
}

func printOutput(v any, human string) {
	if flagJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
		return
	}
	fmt.Println(human)
}

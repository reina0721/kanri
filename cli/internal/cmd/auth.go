package cmd

import (
	"errors"
	"fmt"
	"time"

	"github.com/reina0721/kanri/cli/internal/client"
	"github.com/reina0721/kanri/cli/internal/config"
	"github.com/spf13/cobra"
)

var (
	authClientID     string
	authClientSecret string
	authScope        string
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Manage PAT and OAuth 2.0 Service Account credentials",
}

var authLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Save server URL and PAT or OAuth 2.0 client credentials",
	RunE: func(cmd *cobra.Command, _ []string) error {
		server := flagServer
		if server == "" {
			return errors.New("--server is required")
		}
		cfg := config.Config{Server: server}
		if authClientID != "" && authClientSecret != "" {
			tok, expiresIn, err := client.ExchangeClientCredentials(cmd.Context(), server, authClientID, authClientSecret, authScope, time.Duration(flagTimeoutSec)*time.Second)
			if err != nil {
				return err
			}
			cfg.AuthMode = "oauth2"
			cfg.ClientID = authClientID
			cfg.ClientSecret = authClientSecret
			cfg.Token = tok
			if err := config.Save(flagConfigPath, cfg); err != nil {
				return err
			}
			printOutput(map[string]any{"server": server, "authMode": "oauth2", "expiresIn": expiresIn},
				fmt.Sprintf("Authenticated against %s using OAuth 2.0 service account (%s)", server, authClientID))
			return nil
		}
		if flagToken == "" {
			return errors.New("provide either --token <PAT> or --client-id + --client-secret")
		}
		cfg.AuthMode = "pat"
		cfg.Token = flagToken
		if err := config.Save(flagConfigPath, cfg); err != nil {
			return err
		}
		printOutput(map[string]any{"server": server, "authMode": "pat"},
			fmt.Sprintf("Saved PAT credentials for %s", server))
		return nil
	},
}

var authStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show active server and credential status",
	RunE: func(_ *cobra.Command, _ []string) error {
		cfg, err := config.Load(flagConfigPath)
		if err != nil {
			return err
		}
		hasCreds := cfg.Token != "" || (cfg.ClientID != "" && cfg.ClientSecret != "")
		printOutput(map[string]any{
			"server":        cfg.Server,
			"authMode":      cfg.AuthMode,
			"authenticated": hasCreds,
			"clientId":      cfg.ClientID,
		}, fmt.Sprintf("Server: %s | Mode: %s | Authenticated: %v", cfg.Server, cfg.AuthMode, hasCreds))
		return nil
	},
}

var authLogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Remove saved CLI credentials",
	RunE: func(_ *cobra.Command, _ []string) error {
		if err := config.Clear(flagConfigPath); err != nil {
			return err
		}
		printOutput(map[string]any{"cleared": true}, "Cleared saved kanri-cli credentials.")
		return nil
	},
}

func init() {
	authLoginCmd.Flags().StringVar(&authClientID, "client-id", "", "OAuth 2.0 service account client_id")
	authLoginCmd.Flags().StringVar(&authClientSecret, "client-secret", "", "OAuth 2.0 service account client_secret")
	authLoginCmd.Flags().StringVar(&authScope, "scope", "", "Optional OAuth 2.0 space-separated scopes")
	authCmd.AddCommand(authLoginCmd, authStatusCmd, authLogoutCmd)
}

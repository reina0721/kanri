package cmd

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
)

var reindexSpace string

var maintenanceCmd = &cobra.Command{
	Use:   "maintenance",
	Short: "Run health probes and operational maintenance triggers",
}

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Check server /healthz and /readyz endpoints",
	RunE: func(cmd *cobra.Command, _ []string) error {
		c, cfg, err := resolveClient(cmd.Context())
		if err != nil {
			return err
		}
		var out map[string]any
		if err := c.DoJSON(cmd.Context(), http.MethodGet, "/healthz", nil, &out); err != nil {
			return err
		}
		printOutput(map[string]any{"server": cfg.Server, "healthz": out}, fmt.Sprintf("Server %s is healthy.", cfg.Server))
		return nil
	},
}

var aiReindexCmd = &cobra.Command{
	Use:   "ai-reindex",
	Short: "Trigger AI knowledge base vector reindexing (requires admin.ai.write)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		c, _, err := resolveClient(cmd.Context())
		if err != nil {
			return err
		}
		var out map[string]any
		if err := c.DoJSON(cmd.Context(), http.MethodPost, "/api/v1/admin/ai/reindex", map[string]any{"spaceId": reindexSpace}, &out); err != nil {
			return err
		}
		printOutput(out, "AI vector reindex triggered.")
		return nil
	},
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print kanri-cli build version",
	Run: func(_ *cobra.Command, _ []string) {
		printOutput(map[string]string{"version": Version, "commit": Commit, "buildDate": BuildDate},
			fmt.Sprintf("kanri-cli %s (commit %s, built %s)", Version, Commit, BuildDate))
	},
}

func init() {
	aiReindexCmd.Flags().StringVar(&reindexSpace, "space", "", "Optional single space ID to reindex")
	maintenanceCmd.AddCommand(healthCmd, aiReindexCmd)
}

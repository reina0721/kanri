package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

var spacesCmd = &cobra.Command{
	Use:   "spaces",
	Short: "Inspect accessible knowledge spaces",
}

var spacesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List spaces accessible to the current token",
	RunE: func(cmd *cobra.Command, _ []string) error {
		c, _, err := resolveClient(cmd.Context())
		if err != nil {
			return err
		}
		spaces, err := c.ListSpaces(cmd.Context())
		if err != nil {
			return err
		}
		var lines []string
		for _, s := range spaces {
			lines = append(lines, fmt.Sprintf("%-36s  %-16s  %s", s.SpaceID, s.Key, s.Name))
		}
		if len(lines) == 0 {
			lines = append(lines, "No accessible spaces found.")
		}
		printOutput(map[string]any{"items": spaces}, strings.Join(lines, "\n"))
		return nil
	},
}

func init() {
	spacesCmd.AddCommand(spacesListCmd)
}

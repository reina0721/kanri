package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/reina0721/kanri/cli/internal/client"
	"github.com/spf13/cobra"
)

var (
	importSpace  string
	importFormat string
	importFile   string
	importParent string
)

var importCmd = &cobra.Command{
	Use:   "import",
	Short: "Upload and trigger an asynchronous external KB archive import (Notion/Confluence/Yuque/Obsidian/Markdown ZIP)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if strings.TrimSpace(importSpace) == "" || strings.TrimSpace(importFile) == "" {
			return errors.New("--space and --file are required")
		}
		c, _, err := resolveClient(cmd.Context())
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(importFile)
		if err != nil {
			return err
		}
		lf := client.HashLocalFile(filepath.Base(importFile), raw)
		if err := c.UploadBlob(cmd.Context(), lf); err != nil {
			return err
		}
		var resp map[string]any
		if err := c.DoJSON(cmd.Context(), http.MethodPost, "/api/v1/spaces/"+url.PathEscape(importSpace)+"/imports", map[string]any{
			"source":         importFormat,
			"archiveSha256":  lf.SHA256,
			"archiveName":    filepath.Base(importFile),
			"targetParentId": importParent,
		}, &resp); err != nil {
			return err
		}
		printOutput(resp, fmt.Sprintf("Import job submitted for %s (source=%s, sha256=%s)", filepath.Base(importFile), importFormat, lf.SHA256[:12]))
		return nil
	},
}

func init() {
	importCmd.Flags().StringVar(&importSpace, "space", "", "Target space ID")
	importCmd.Flags().StringVar(&importFormat, "format", "markdown_zip", "Source format (notion|confluence|yuque|obsidian|markdown_zip)")
	importCmd.Flags().StringVar(&importFile, "file", "", "Path to local archive file (.zip)")
	importCmd.Flags().StringVar(&importParent, "parent", "", "Optional target folder node ID")
}

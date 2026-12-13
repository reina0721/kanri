package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/reina0721/kanri/cli/internal/client"
	"github.com/spf13/cobra"
)

var (
	publishSpace  string
	publishDir    string
	publishPrefix string
	publishDryRun bool
)

var publishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Publish a local directory to a Kanri space using CAS deduplication and atomic sync commit",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if strings.TrimSpace(publishSpace) == "" || strings.TrimSpace(publishDir) == "" {
			return errors.New("--space and --dir are required")
		}
		c, _, err := resolveClient(cmd.Context())
		if err != nil {
			return err
		}
		var files []client.LocalFile
		err = filepath.WalkDir(publishDir, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			name := d.Name()
			if d.IsDir() {
				if name == ".git" || name == "node_modules" || strings.HasPrefix(name, ".") {
					if path != publishDir {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if strings.HasPrefix(name, ".") {
				return nil
			}
			rel, rErr := filepath.Rel(publishDir, path)
			if rErr != nil {
				return rErr
			}
			data, rErr := os.ReadFile(path)
			if rErr != nil {
				return rErr
			}
			files = append(files, client.HashLocalFile(rel, data))
			return nil
		})
		if err != nil {
			return err
		}
		summary, err := c.PublishFiles(cmd.Context(), publishSpace, publishPrefix, files, publishDryRun)
		if err != nil {
			return err
		}
		printOutput(summary, fmt.Sprintf("Published %d files to space %s (uploaded=%d, deduped=%d, batchId=%s, dryRun=%v)",
			summary.FilesScanned, summary.SpaceID, summary.BlobsUploaded, summary.BlobsDeduped, summary.BatchID, summary.DryRun))
		return nil
	},
}

func init() {
	publishCmd.Flags().StringVar(&publishSpace, "space", "", "Target space ID")
	publishCmd.Flags().StringVar(&publishDir, "dir", "", "Local directory to publish")
	publishCmd.Flags().StringVar(&publishPrefix, "prefix", "", "Optional target folder prefix inside space")
	publishCmd.Flags().BoolVar(&publishDryRun, "dry-run", false, "Plan without uploading blobs or committing")
}

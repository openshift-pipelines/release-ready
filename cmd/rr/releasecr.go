package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/openshift-pipelines/release-ready/internal/releasecr"
	"github.com/openshift-pipelines/release-ready/internal/state"
	"github.com/spf13/cobra"
)

func newReleaseCRCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "release-cr", Short: "Render reviewable Konflux Release CR artifacts"}
	cmd.AddCommand(newReleaseCRRenderCommand())
	return cmd
}

func newReleaseCRRenderCommand() *cobra.Command {
	var opts struct {
		phase             string
		namespace         string
		releasePlan       string
		releaseVersion    string
		snapshotStatePath string
		author            string
		cvesPath          string
		fixedIssuesPath   string
		notesPath         string
		dataFilePath      string
		outPath           string
		gracePeriodDays   int
	}
	cmd := &cobra.Command{
		Use:   "render",
		Short: "Render a Konflux Release CR YAML without applying it",
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := state.LoadSnapshotState(opts.snapshotStatePath)
			if err != nil {
				return fmt.Errorf("load snapshot state: %w", err)
			}
			cves, err := releasecr.LoadListFile(opts.cvesPath)
			if err != nil {
				return fmt.Errorf("load CVEs: %w", err)
			}
			fixedIssues, err := releasecr.LoadListFile(opts.fixedIssuesPath)
			if err != nil {
				return fmt.Errorf("load fixed issues: %w", err)
			}
			notes, err := releasecr.LoadNotesFile(opts.notesPath)
			if err != nil {
				return fmt.Errorf("load notes: %w", err)
			}
			data, err := releasecr.LoadDataFile(opts.dataFilePath)
			if err != nil {
				return fmt.Errorf("load data file: %w", err)
			}
			var grace *int
			if opts.gracePeriodDays >= 0 {
				grace = &opts.gracePeriodDays
			}
			b, err := releasecr.Render(releasecr.Input{
				Namespace:       opts.namespace,
				ReleasePlan:     firstNonEmptyString(opts.releasePlan, st.ReleasePlan),
				Phase:           opts.phase,
				ReleaseVersion:  opts.releaseVersion,
				Author:          opts.author,
				SnapshotState:   st,
				CVEs:            cves,
				FixedIssues:     fixedIssues,
				ReleaseNotes:    notes,
				AdditionalData:  data,
				GracePeriodDays: grace,
			})
			if err != nil {
				return err
			}
			if opts.outPath != "" {
				if dir := filepath.Dir(opts.outPath); dir != "." {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						return err
					}
				}
				if err := os.WriteFile(opts.outPath, b, 0o644); err != nil {
					return err
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "rendered release CR to %s\n", opts.outPath)
				return nil
			}
			fmt.Fprint(cmd.OutOrStdout(), string(b))
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.phase, "phase", "stage", "Release phase metadata (stage or prod)")
	cmd.Flags().StringVar(&opts.namespace, "namespace", envOr("RR_NAMESPACE", defaultNamespace), "Konflux tenant namespace for the Release CR")
	cmd.Flags().StringVar(&opts.releasePlan, "release-plan", "", "ReleasePlan name; defaults to snapshot state releasePlan")
	cmd.Flags().StringVar(&opts.releaseVersion, "release", "", "Release version to record in spec.data.releaseVersion")
	cmd.Flags().StringVar(&opts.snapshotStatePath, "snapshot-state", "", "Snapshot state from rr snapshots resolve")
	cmd.Flags().StringVar(&opts.author, "author", envOr("USER", "release-captain"), "Release author label")
	cmd.Flags().StringVar(&opts.cvesPath, "cves", "", "YAML/list file with CVE IDs")
	cmd.Flags().StringVar(&opts.fixedIssuesPath, "fixed-issues", "", "YAML/list file with fixed issue IDs")
	cmd.Flags().StringVar(&opts.notesPath, "notes", "", "Markdown/text release notes file")
	cmd.Flags().StringVar(&opts.dataFilePath, "data-file", "", "YAML/JSON data to merge into spec.data before generated release fields")
	cmd.Flags().StringVar(&opts.outPath, "out", "", "Write rendered YAML to this file instead of stdout")
	cmd.Flags().IntVar(&opts.gracePeriodDays, "grace-period-days", -1, "Optional Release spec.gracePeriodDays; -1 omits the field")
	return cmd
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

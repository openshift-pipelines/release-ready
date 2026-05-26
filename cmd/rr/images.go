package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/config"
	imgpolicy "github.com/openshift-pipelines/release-ready/internal/images"
	"github.com/openshift-pipelines/release-ready/internal/state"
	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"
)

func newImagesCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "images", Short: "Validate release image inputs"}
	cmd.AddCommand(newImagesValidateCommand())
	return cmd
}

func newImagesValidateCommand() *cobra.Command {
	var opts struct {
		projectPath          string
		snapshotStatePath    string
		output               string
		allowImages          []string
		requireSnapshotMatch bool
		maxAge               time.Duration
		unknownPolicy        string
	}
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate digest pinning, snapshot matching, and freshness inputs",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, err := config.LoadProject(opts.projectPath)
			if err != nil {
				return fmt.Errorf("load project: %w", err)
			}
			allow := imgpolicy.DefaultAllowlist()
			for _, entry := range opts.allowImages {
				parts := strings.SplitN(entry, "=", 2)
				reason := "operator-provided allowlist"
				name := entry
				if len(parts) == 2 {
					name = parts[0]
					reason = parts[1]
				}
				allow[name] = reason
			}
			var st *state.SnapshotState
			if opts.snapshotStatePath != "" {
				st, err = state.LoadSnapshotState(opts.snapshotStatePath)
				if err != nil {
					return fmt.Errorf("load snapshot state: %w", err)
				}
			}
			results := imgpolicy.ValidateProjectImages(project, imgpolicy.ValidationOptions{
				AllowImageNames:      allow,
				SnapshotState:        st,
				RequireSnapshotMatch: opts.requireSnapshotMatch,
				MaxSnapshotAge:       opts.maxAge,
			})
			if err := writeImageValidationOutput(cmd, opts.output, results); err != nil {
				return err
			}
			if imgpolicy.HasBlockingResults(results, opts.unknownPolicy) {
				return fmt.Errorf("image validation blocked release inputs")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.projectPath, "project", "project.yaml", "Project file containing release image inventory")
	cmd.Flags().StringVar(&opts.snapshotStatePath, "snapshot-state", "", "Snapshot state from rr snapshots resolve for digest/freshness comparison")
	cmd.Flags().StringVarP(&opts.output, "output", "o", "table", "Output format: table, json, yaml")
	cmd.Flags().StringArrayVar(&opts.allowImages, "allow-image", nil, "Allow an image name to bypass digest-pinning failure, optionally name=reason; repeatable")
	cmd.Flags().BoolVar(&opts.requireSnapshotMatch, "require-snapshot-match", false, "Fail project images whose digest is absent from the selected snapshot")
	cmd.Flags().DurationVar(&opts.maxAge, "max-age", 72*time.Hour, "Maximum selected snapshot age when --snapshot-state is provided; 0 disables age check")
	cmd.Flags().StringVar(&opts.unknownPolicy, "unknown-policy", "fail", "How UNKNOWN results affect exit status: warn or fail")
	return cmd
}

func writeImageValidationOutput(cmd *cobra.Command, format string, results []imgpolicy.ValidationResult) error {
	switch strings.ToLower(format) {
	case "json":
		b, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(b))
	case "yaml", "yml":
		b, err := yaml.Marshal(results)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.OutOrStdout(), string(b))
	case "table", "text", "":
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "RESULT\tIMAGE\tCHECKS")
		for _, res := range results {
			fmt.Fprintf(w, "%s\t%s\t%s\n", res.Severity, res.Name, strings.Join(res.Checks, "; "))
		}
		return w.Flush()
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
	return nil
}

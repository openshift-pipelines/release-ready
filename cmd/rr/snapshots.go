package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/openshift-pipelines/release-ready/internal/konflux"
	"github.com/openshift-pipelines/release-ready/internal/state"
	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"
)

func newSnapshotsCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "snapshots", Short: "Resolve Konflux Snapshot candidates for release flows"}
	cmd.AddCommand(newSnapshotsResolveCommand())
	return cmd
}

func newSnapshotsResolveCommand() *cobra.Command {
	var opts struct {
		namespace             string
		phase                 string
		application           string
		releasePlan           string
		projectPath           string
		output                string
		statePath             string
		requiredConditionType string
		requireSourceRevision bool
		limit                 int
		matchLabels           []string
	}
	cmd := &cobra.Command{
		Use:   "resolve",
		Short: "List and select the newest Konflux Snapshot for an application",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(opts.application) == "" {
				return fmt.Errorf("--application is required")
			}
			matchLabels, err := parseKeyValueFlags(opts.matchLabels)
			if err != nil {
				return err
			}
			dyn, err := dynamicKubeClient()
			if err != nil {
				return fmt.Errorf("create Kubernetes client: %w", err)
			}
			candidates, err := konflux.ResolveSnapshots(cmd.Context(), dyn, konflux.ResolveOptions{
				Namespace:             opts.namespace,
				Application:           opts.application,
				RequiredConditionType: opts.requiredConditionType,
				RequireSourceRevision: opts.requireSourceRevision,
				MatchLabels:           matchLabels,
				Limit:                 opts.limit,
			})
			if err != nil {
				return fmt.Errorf("resolve snapshots: %w", err)
			}
			if len(candidates) == 0 {
				return fmt.Errorf("no snapshots found for application %q in namespace %q", opts.application, opts.namespace)
			}
			selected := candidates[0]
			if opts.projectPath != "" {
				selected.Validation = append(selected.Validation, state.ValidationRecord{Level: "warn", Subject: opts.projectPath, Message: "project image-to-component coverage mapping is not configured; coverage was not validated"})
			}
			if err := writeSnapshotResolveOutput(cmd, opts.output, opts.phase, opts.releasePlan, opts.application, selected, candidates); err != nil {
				return err
			}
			if !selected.Valid() {
				return fmt.Errorf("selected snapshot %s is invalid; refusing to save state", selected.Summary.Name)
			}
			if opts.statePath != "" {
				if err := os.MkdirAll(filepath.Dir(opts.statePath), 0o755); err != nil && filepath.Dir(opts.statePath) != "." {
					return err
				}
				st := state.NewSnapshotState(opts.phase, opts.releasePlan, opts.application, selected.Summary, selected.Validation)
				if err := state.SaveSnapshotState(opts.statePath, st); err != nil {
					return fmt.Errorf("save snapshot state: %w", err)
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "saved snapshot state to %s\n", opts.statePath)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.namespace, "namespace", envOr("RR_NAMESPACE", defaultNamespace), "Konflux tenant namespace")
	cmd.Flags().StringVar(&opts.phase, "phase", "stage", "Release phase metadata (stage or prod)")
	cmd.Flags().StringVar(&opts.application, "application", "", "Konflux application name")
	cmd.Flags().StringVar(&opts.releasePlan, "release-plan", "", "ReleasePlan name to record in resolved state")
	cmd.Flags().StringVar(&opts.projectPath, "project", "project.yaml", "Project file used for release context")
	cmd.Flags().StringVarP(&opts.output, "output", "o", "table", "Output format: table, json, yaml")
	cmd.Flags().StringVar(&opts.statePath, "state", "", "Write selected snapshot metadata to this JSON state file")
	cmd.Flags().StringVar(&opts.requiredConditionType, "require-condition", "", "Require a Snapshot status condition type to be True")
	cmd.Flags().BoolVar(&opts.requireSourceRevision, "require-source-revision", false, "Require every component to include source.git.revision")
	cmd.Flags().IntVar(&opts.limit, "limit", 10, "Maximum candidates to list after sorting newest first")
	cmd.Flags().StringArrayVar(&opts.matchLabels, "match-label", nil, "Additional metadata label filter as key=value; repeatable")
	return cmd
}

func writeSnapshotResolveOutput(cmd *cobra.Command, format, phase, releasePlan, application string, selected konflux.SnapshotCandidate, candidates []konflux.SnapshotCandidate) error {
	payload := struct {
		Phase       string                      `json:"phase" yaml:"phase"`
		ReleasePlan string                      `json:"releasePlan,omitempty" yaml:"releasePlan,omitempty"`
		Application string                      `json:"application" yaml:"application"`
		Selected    konflux.SnapshotCandidate   `json:"selected" yaml:"selected"`
		Candidates  []konflux.SnapshotCandidate `json:"candidates" yaml:"candidates"`
	}{phase, releasePlan, application, selected, candidates}
	switch strings.ToLower(format) {
	case "json":
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(b))
	case "yaml", "yml":
		b, err := yaml.Marshal(payload)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.OutOrStdout(), string(b))
	case "table", "text", "":
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
		fmt.Fprintf(w, "SELECTED\t%s\t%s\t%s\tcomponents=%d\n", selected.Summary.Namespace, selected.Summary.Name, selected.Summary.CreatedAt.Format("2006-01-02T15:04:05Z"), len(selected.Summary.Components))
		fmt.Fprintln(w, "VALIDATION\tLEVEL\tSUBJECT\tMESSAGE")
		for _, v := range selected.Validation {
			fmt.Fprintf(w, "VALIDATION\t%s\t%s\t%s\n", strings.ToUpper(v.Level), v.Subject, v.Message)
		}
		fmt.Fprintln(w, "CANDIDATE\tNAMESPACE\tNAME\tCREATED\tVALID\tCOMPONENTS")
		for _, c := range candidates {
			fmt.Fprintf(w, "CANDIDATE\t%s\t%s\t%s\t%t\t%d\n", c.Summary.Namespace, c.Summary.Name, c.Summary.CreatedAt.Format("2006-01-02T15:04:05Z"), c.Valid(), len(c.Summary.Components))
		}
		return w.Flush()
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
	return nil
}

func parseKeyValueFlags(values []string) (map[string]string, error) {
	out := map[string]string{}
	for _, value := range values {
		parts := strings.SplitN(value, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return nil, fmt.Errorf("expected key=value, got %q", value)
		}
		out[parts[0]] = parts[1]
	}
	return out, nil
}

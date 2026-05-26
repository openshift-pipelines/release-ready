package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/openshift-pipelines/release-ready/internal/qe"
	"github.com/spf13/cobra"
)

func newQECommand() *cobra.Command {
	cmd := &cobra.Command{Use: "qe", Short: "QE gate checks for stage-to-prod progression"}
	cmd.AddCommand(newQEGateCheckCommand("gate"))
	return cmd
}

func newQEGateCommand() *cobra.Command {
	return newQEGateCheckCommand("qe-gate")
}

func newQEGateCheckCommand(use string) *cobra.Command {
	var opts struct {
		release     string
		environment string
		signalFile  string
		signalURL   string
		output      string
		maxAge      time.Duration
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: "Check a machine-readable QE gate signal and fail closed unless it clears the release",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(opts.release) == "" {
				return fmt.Errorf("--release is required")
			}
			if strings.TrimSpace(opts.environment) == "" {
				return fmt.Errorf("--env is required")
			}
			if (opts.signalFile == "") == (opts.signalURL == "") {
				return fmt.Errorf("provide exactly one of --signal-file or --signal-url")
			}
			var signal *qe.Signal
			var source string
			var err error
			if opts.signalFile != "" {
				source = "file:" + opts.signalFile
				signal, err = qe.LoadSignalFile(opts.signalFile)
			} else {
				source = "url:" + opts.signalURL
				signal, err = qe.LoadSignalURL(cmd.Context(), opts.signalURL, nil)
			}
			if err != nil {
				return fmt.Errorf("read QE signal: %w", err)
			}
			result := qe.Evaluate(*signal, qe.EvaluateOptions{Release: opts.release, Environment: opts.environment, Source: source, MaxAge: opts.maxAge})
			if err := writeQEGateOutput(cmd, opts.output, result); err != nil {
				return err
			}
			if !result.Cleared {
				return fmt.Errorf("QE gate blocked production release: %s", result.Reason)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.release, "release", "", "Release version being promoted")
	cmd.Flags().StringVar(&opts.environment, "env", "stage", "Environment that QE validated")
	cmd.Flags().StringVar(&opts.signalFile, "signal-file", "", "Path to QE gate JSON signal")
	cmd.Flags().StringVar(&opts.signalURL, "signal-url", "", "URL returning QE gate JSON signal")
	cmd.Flags().StringVarP(&opts.output, "output", "o", "text", "Output format: text or json")
	cmd.Flags().DurationVar(&opts.maxAge, "max-age", 7*24*time.Hour, "Maximum age of a passing QE signal; 0 disables staleness check")
	return cmd
}

func writeQEGateOutput(cmd *cobra.Command, format string, result qe.Result) error {
	switch strings.ToLower(format) {
	case "json":
		b, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(b))
	case "text", "table", "":
		status := "BLOCKED"
		if result.Cleared {
			status = "CLEARED"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "QE gate %s: release=%s env=%s status=%s source=%s checkedAt=%s\n", status, result.Release, result.Environment, result.Status, result.Source, result.CheckedAt.Format(time.RFC3339))
		fmt.Fprintf(cmd.OutOrStdout(), "Reason: %s\n", result.Reason)
		if result.ApprovedBy != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "Approved by: %s\n", result.ApprovedBy)
		}
		if len(result.Evidence) > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "Evidence:\n")
			for _, item := range result.Evidence {
				fmt.Fprintf(cmd.OutOrStdout(), "- %s\n", item)
			}
		}
		if len(result.MissingPrerequisites) > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "Missing prerequisites:\n")
			for _, item := range result.MissingPrerequisites {
				fmt.Fprintf(cmd.OutOrStdout(), "- %s\n", item)
			}
		}
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
	return nil
}
